package poller

import (
	"context"
	"log/slog"
	"strconv"
	"sync"
	"time"

	"github.com/notbaab/psdash/internal/config"
	"github.com/notbaab/psdash/internal/pocketsmith"
	"github.com/notbaab/psdash/internal/store"
)

const (
	// pollTimeout bounds a whole poll. A healthy poll takes 20-25s, and the
	// client retries slow requests, so this leaves room for a few of those
	// without letting a wedged poll run into the next tick.
	pollTimeout             = 5 * time.Minute
	failedPollRetryInterval = time.Hour
	// deltaSourceBalances marks accounts whose MTD/YTD deltas are derived from
	// month-end balance samples, so their transactions are never fetched.
	deltaSourceBalances       = "balances"
	transactionLookbackMonths = 6
)

type Poller struct {
	cfg           *config.Config
	client        *pocketsmith.Client
	store         *store.Store
	trigger       chan string
	mu            sync.Mutex
	lastManual    time.Time
	retryInterval time.Duration
	now           func() time.Time
}

func New(cfg *config.Config, c *pocketsmith.Client, s *store.Store) *Poller {
	return &Poller{
		cfg:           cfg,
		client:        c,
		store:         s,
		trigger:       make(chan string, 1),
		retryInterval: failedPollRetryInterval,
		now:           time.Now,
	}
}

func (p *Poller) Run(ctx context.Context) {
	ok := p.pollOnce(ctx, "startup")
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(p.nextPollDelay(ok)):
			ok = p.pollOnce(ctx, "ticker")
		case reason := <-p.trigger:
			ok = p.pollOnce(ctx, reason)
		}
	}
}

func (p *Poller) nextPollDelay(lastPollOK bool) time.Duration {
	if lastPollOK {
		return p.cfg.RefreshInterval
	}
	return min(p.retryInterval, p.cfg.RefreshInterval)
}

func (p *Poller) Trigger() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if time.Since(p.lastManual) < 60*time.Second {
		return false
	}
	p.lastManual = time.Now()
	select {
	case p.trigger <- "manual":
	default:
	}
	return true
}

func (p *Poller) pollOnce(ctx context.Context, reason string) bool {
	started := time.Now()
	slog.Info("poll started", "trigger", reason)
	cctx, cancel := context.WithTimeout(ctx, pollTimeout)
	defer cancel()

	result, err := p.fetch(cctx)
	result.StartedAt = started
	result.FinishedAt = time.Now()
	result.Trigger = reason
	result.Err = err

	if _, werr := p.store.RecordPoll(ctx, result); werr != nil {
		slog.Error("record poll", "err", werr)
		return false
	}
	if err != nil {
		slog.Warn("poll failed", "trigger", reason, "retry_in", p.nextPollDelay(false), "err", err)
		return false
	}
	slog.Info("poll ok", "trigger", reason, "accounts", len(result.Balances), "dur", time.Since(started))
	if p.cfg.Retention.BudgetCacheDays > 0 {
		if _, err := p.store.Prune(ctx, p.cfg.Retention.BudgetCacheDays); err != nil {
			slog.Error("prune", "err", err)
		}
	}
	if err := p.maybeRecordMonthEnd(ctx); err != nil {
		slog.Error("month end", "err", err)
	}
	return true
}

func (p *Poller) maybeRecordMonthEnd(ctx context.Context) error {
	now := p.now().In(p.cfg.Location)
	return p.store.RecordMonthEnd(ctx, prevMonth(now, p.cfg.Location))
}

func prevMonth(now time.Time, loc *time.Location) string {
	return time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, loc).AddDate(0, -1, 0).Format("2006-01")
}

func transactionWindowStart(now time.Time) string {
	yearStart := time.Date(now.Year(), 1, 1, 0, 0, 0, 0, now.Location())
	lookback := time.Date(now.Year(), now.Month()-transactionLookbackMonths, 1, 0, 0, 0, 0, now.Location())
	if lookback.Before(yearStart) {
		return lookback.Format("2006-01-02")
	}
	return yearStart.Format("2006-01-02")
}

func (p *Poller) fetch(ctx context.Context) (store.PollResult, error) {
	var result store.PollResult

	userID, baseCurrency, err := p.resolveUser(ctx)
	if err != nil {
		return store.PollResult{}, err
	}
	result.UserID = userID
	result.BaseCurrency = baseCurrency

	accounts, err := p.client.Accounts(ctx, userID)
	if err != nil {
		return store.PollResult{}, err
	}
	slog.Info("fetched accounts", "accounts", len(accounts))

	now := p.now().In(p.cfg.Location)
	windowStart := transactionWindowStart(now)
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, p.cfg.Location).Format("2006-01-02")
	yearStart := time.Date(now.Year(), 1, 1, 0, 0, 0, 0, p.cfg.Location).Format("2006-01-02")
	end := now.Format("2006-01-02")

	result.PrevMonth = prevMonth(now, p.cfg.Location)
	result.YearStartMonth = time.Date(now.Year()-1, 12, 1, 0, 0, 0, 0, p.cfg.Location).Format("2006-01")

	if p.cfg.Budgets.Hide {
		slog.Info("budget hidden, skipping fetch")
	} else if err := p.fetchBudget(ctx, userID, monthStart, end, &result); err != nil {
		return store.PollResult{}, err
	}

	slog.Info("syncing transactions")
	mtd, ytd, err := p.syncDeltas(ctx, accounts, windowStart, yearStart, monthStart, end)
	if err != nil {
		return store.PollResult{}, err
	}

	accountRows, balanceRows := transformAccounts(accounts, baseCurrency, mtd, ytd)

	result.Accounts = accountRows
	result.Balances = balanceRows
	result.TransactionAccounts = transformTransactionAccounts(accounts)

	return result, nil
}

func (p *Poller) fetchBudget(ctx context.Context, userID int64, monthStart, end string, result *store.PollResult) error {
	pkgs, err := p.client.Budget(ctx, userID)
	if err != nil {
		return err
	}
	summary, err := p.client.BudgetSummary(ctx, userID, "months", 1, monthStart, end)
	if err != nil {
		return err
	}
	slog.Info("fetched budget", "categories", len(pkgs))

	result.Categories, result.Budgets = transformBudget(pkgs, result.BaseCurrency)
	result.Summary = transformSummary(summary, result.BaseCurrency)
	return nil
}

// syncDeltas brings the local transaction cache up to date and sums the
// month-to-date and year-to-date deltas from it. Accounts whose delta comes from
// balance samples are skipped entirely — their transactions are never displayed.
func (p *Poller) syncDeltas(ctx context.Context, accounts []pocketsmith.Account, windowStart, yearStart, monthStart, end string) (map[int64]int64, map[int64]int64, error) {
	sources, err := p.store.AccountDeltaSources(ctx)
	if err != nil {
		return nil, nil, err
	}

	mtd := make(map[int64]int64, len(accounts))
	ytd := make(map[int64]int64, len(accounts))
	for _, a := range accounts {
		if sources[a.ID] == deltaSourceBalances {
			continue
		}
		if err := p.syncAccount(ctx, a, windowStart, end); err != nil {
			return nil, nil, err
		}
		y, err := p.store.SumTransactions(ctx, a.ID, yearStart, end)
		if err != nil {
			return nil, nil, err
		}
		m, err := p.store.SumTransactions(ctx, a.ID, monthStart, end)
		if err != nil {
			return nil, nil, err
		}
		ytd[a.ID] = y
		mtd[a.ID] = m
	}
	return mtd, ytd, nil
}

func (p *Poller) syncAccount(ctx context.Context, a pocketsmith.Account, windowStart, end string) error {
	state, err := p.store.TransactionSyncState(ctx, a.ID)
	if err != nil {
		return err
	}
	if state.NeedsFullSync(windowStart) {
		return p.fullSyncAccount(ctx, a, windowStart, end)
	}

	txs, err := p.client.Transactions(ctx, a.ID, windowStart, end, state.Watermark)
	if err != nil {
		return err
	}
	if err := p.store.ApplyTransactionUpdates(ctx, a.ID, end, transactionRows(txs, a.CurrencyCode)); err != nil {
		return err
	}

	upstream, err := p.client.TransactionCount(ctx, a.ID, windowStart, end)
	if err != nil {
		slog.Warn("transaction count check skipped", "account", a.ID, "err", err)
		return nil
	}
	cached, err := p.store.CountTransactions(ctx, a.ID, windowStart, end)
	if err != nil {
		return err
	}
	if cached == upstream {
		return nil
	}
	slog.Warn("transaction count mismatch, refetching", "account", a.ID, "cached", cached, "pocketsmith", upstream)
	return p.fullSyncAccount(ctx, a, windowStart, end)
}

func (p *Poller) fullSyncAccount(ctx context.Context, a pocketsmith.Account, windowStart, end string) error {
	txs, err := p.client.Transactions(ctx, a.ID, windowStart, end, "")
	if err != nil {
		return err
	}
	if len(txs) > 0 {
		slog.Info("transaction full sync", "account", a.ID, "transactions", len(txs))
	}
	return p.store.ReplaceTransactionWindow(ctx, a.ID, windowStart, end, transactionRows(txs, a.CurrencyCode), p.now())
}

func (p *Poller) resolveUser(ctx context.Context) (int64, string, error) {
	idStr, ok, err := p.store.GetMeta(ctx, "user_id")
	if err != nil {
		return 0, "", err
	}
	if ok {
		id, err := strconv.ParseInt(idStr, 10, 64)
		if err != nil {
			return 0, "", err
		}
		base, baseOK, err := p.store.GetMeta(ctx, "base_currency")
		if err != nil {
			return 0, "", err
		}
		if baseOK {
			return id, base, nil
		}
	}
	me, err := p.client.Me(ctx)
	if err != nil {
		return 0, "", err
	}
	return me.ID, me.BaseCurrency, nil
}
