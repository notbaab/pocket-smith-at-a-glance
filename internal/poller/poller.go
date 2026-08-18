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

type Poller struct {
	cfg        *config.Config
	client     *pocketsmith.Client
	store      *store.Store
	trigger    chan string
	mu         sync.Mutex
	lastManual time.Time
}

func New(cfg *config.Config, c *pocketsmith.Client, s *store.Store) *Poller {
	return &Poller{
		cfg:     cfg,
		client:  c,
		store:   s,
		trigger: make(chan string, 1),
	}
}

func (p *Poller) Run(ctx context.Context) {
	p.pollOnce(ctx, "startup")
	t := time.NewTicker(p.cfg.RefreshInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			p.pollOnce(ctx, "ticker")
		case reason := <-p.trigger:
			p.pollOnce(ctx, reason)
		}
	}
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

func (p *Poller) pollOnce(ctx context.Context, reason string) {
	started := time.Now()
	cctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()

	result, err := p.fetch(cctx)
	result.StartedAt = started
	result.FinishedAt = time.Now()
	result.Trigger = reason
	result.Err = err

	if _, werr := p.store.RecordPoll(ctx, result); werr != nil {
		slog.Error("record poll", "err", werr)
		return
	}
	if err != nil {
		slog.Warn("poll failed", "trigger", reason, "err", err)
		return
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
}

func (p *Poller) maybeRecordMonthEnd(ctx context.Context) error {
	now := time.Now().In(p.cfg.Location)
	return p.store.RecordMonthEnd(ctx, prevMonth(now, p.cfg.Location))
}

func prevMonth(now time.Time, loc *time.Location) string {
	return time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, loc).AddDate(0, -1, 0).Format("2006-01")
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

	budgetPkgs, err := p.client.Budget(ctx, userID)
	if err != nil {
		return store.PollResult{}, err
	}

	now := time.Now().In(p.cfg.Location)
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, p.cfg.Location).Format("2006-01-02")
	yearStart := time.Date(now.Year(), 1, 1, 0, 0, 0, 0, p.cfg.Location).Format("2006-01-02")
	end := now.Format("2006-01-02")

	result.PrevMonth = prevMonth(now, p.cfg.Location)
	result.YearStartMonth = time.Date(now.Year()-1, 12, 1, 0, 0, 0, 0, p.cfg.Location).Format("2006-01")

	summary, err := p.client.BudgetSummary(ctx, userID, "months", 1, monthStart, end)
	if err != nil {
		return store.PollResult{}, err
	}

	mtd := make(map[int64]int64, len(accounts))
	ytd := make(map[int64]int64, len(accounts))
	for _, a := range accounts {
		txs, err := p.client.Transactions(ctx, a.ID, yearStart, end)
		if err != nil {
			return store.PollResult{}, err
		}
		ytd[a.ID] = sumTransactions(txs, a.CurrencyCode)
		mtd[a.ID] = sumTransactionsSince(txs, a.CurrencyCode, monthStart)
	}

	accountRows, balanceRows := transformAccounts(accounts, baseCurrency, mtd, ytd)
	categoryRows, budgetRows := transformBudget(budgetPkgs, baseCurrency)

	result.Accounts = accountRows
	result.Balances = balanceRows
	result.Categories = categoryRows
	result.Budgets = budgetRows
	result.Summary = transformSummary(summary, baseCurrency)

	return result, nil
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
