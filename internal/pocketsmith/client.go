package pocketsmith

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	// requestTimeout bounds a single attempt. PocketSmith regularly takes ten
	// seconds or more to answer, so this is generous; the retry loop covers
	// the requests that blow past it anyway.
	requestTimeout = 30 * time.Second
	// maxRetryAfter caps how long a Retry-After header can park us.
	maxRetryAfter = 30 * time.Second
	// maxBodyBytes bounds a single response body.
	maxBodyBytes        = 8 << 20
	transactionsPerPage = 1000
	minPerPage          = 10
	// If you hit 20,000 transactions you ahve a shopping problem
	maxPages = 20
)

type Client struct {
	base        string
	key         string
	hc          *http.Client
	maxAttempts int
	retryBase   time.Duration
}

func New(key string, base ...string) *Client {
	b := "https://api.pocketsmith.com/v2"
	if len(base) > 0 && base[0] != "" {
		b = base[0]
	}
	return &Client{
		base: b,
		key:  key,
		// No client-level timeout: each attempt carries its own context
		// deadline so the retry loop can tell a slow response from a
		// cancelled poll.
		hc:          &http.Client{},
		maxAttempts: 3,
		retryBase:   time.Second,
	}
}

// SetRetryPolicy overrides the retry attempts and backoff base. Mainly for tests.
func (c *Client) SetRetryPolicy(attempts int, base time.Duration) {
	if attempts < 1 {
		attempts = 1
	}
	c.maxAttempts = attempts
	c.retryBase = base
}

// attempt performs one request and drains the body. Callers get the status and
// headers even when reading the body fails.
func (c *Client) attempt(ctx context.Context, u string) (int, http.Header, []byte, error) {
	actx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(actx, http.MethodGet, u, nil)
	if err != nil {
		return 0, nil, nil, err
	}
	req.Header.Set("X-Developer-Key", c.key)
	req.Header.Set("Accept", "application/json")

	resp, err := c.hc.Do(req)
	if err != nil {
		return 0, nil, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return resp.StatusCode, resp.Header, nil, err
	}
	return resp.StatusCode, resp.Header, body, nil
}

// fetch issues a GET at u, retrying transient failures (network errors,
// per-attempt timeouts, 429 and 5xx) with exponential backoff. path is used
// only for error messages.
func (c *Client) fetch(ctx context.Context, path, u string) ([]byte, http.Header, error) {
	var (
		lastErr error
		wait    time.Duration
	)
	for i := 0; i < c.maxAttempts; i++ {
		if i > 0 {
			if wait <= 0 {
				wait = c.retryBase << (i - 1)
			}
			slog.Warn("pocketsmith retry", "path", path, "attempt", i+1, "wait", wait, "err", lastErr)
			if err := sleep(ctx, wait); err != nil {
				return nil, nil, fmt.Errorf("get %s: %w", path, err)
			}
			wait = 0
		}

		status, header, body, err := c.attempt(ctx, u)
		switch {
		case err != nil:
			lastErr = fmt.Errorf("get %s: %w", path, err)
			// The parent context is the poll deadline; once it is gone,
			// retrying cannot succeed.
			if ctx.Err() != nil {
				return nil, nil, lastErr
			}
		case status == http.StatusOK:
			return body, header, nil
		case retryableStatus(status):
			lastErr = fmt.Errorf("get %s: status %d", path, status)
			wait = retryAfter(header.Get("Retry-After"))
		default:
			return nil, nil, fmt.Errorf("get %s: status %d", path, status)
		}
	}
	return nil, nil, lastErr
}

func retryableStatus(status int) bool {
	return status == http.StatusTooManyRequests || status >= 500
}

// retryAfter parses a Retry-After header expressed in seconds. Returns 0 when
// absent, unparseable, or longer than maxRetryAfter.
func retryAfter(header string) time.Duration {
	secs, err := strconv.Atoi(strings.TrimSpace(header))
	if err != nil || secs <= 0 {
		return 0
	}
	d := time.Duration(secs) * time.Second
	if d > maxRetryAfter {
		return 0
	}
	return d
}

func sleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (c *Client) get(ctx context.Context, path string, query url.Values) ([]byte, error) {
	u := c.base + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	body, _, err := c.fetch(ctx, path, u)
	return body, err
}

func Probe(ctx context.Context, c *Client, path string, query url.Values) ([]byte, error) {
	return c.get(ctx, path, query)
}

func (c *Client) getPaged(ctx context.Context, path string, query url.Values) ([][]byte, error) {
	var pages [][]byte
	u := c.base + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	for range maxPages {
		body, header, err := c.fetch(ctx, path, u)
		if err != nil {
			return nil, err
		}
		pages = append(pages, body)

		next := nextLink(header.Get("Link"))
		if next == "" {
			return pages, nil
		}
		u = next
	}
	return nil, fmt.Errorf("get %s: more than %d pages", path, maxPages)
}

func nextLink(header string) string {
	if header == "" {
		return ""
	}
	for _, part := range strings.Split(header, ",") {
		segments := strings.Split(part, ";")
		if len(segments) < 2 {
			continue
		}
		isNext := false
		for _, seg := range segments[1:] {
			if strings.TrimSpace(seg) == `rel="next"` {
				isNext = true
				break
			}
		}
		if !isNext {
			continue
		}
		return strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(segments[0]), "<"), ">")
	}
	return ""
}

func (c *Client) Me(ctx context.Context) (*User, error) {
	body, err := c.get(ctx, "/me", nil)
	if err != nil {
		return nil, err
	}
	var u User
	if err := json.Unmarshal(body, &u); err != nil {
		return nil, fmt.Errorf("decode /me: %w", err)
	}
	return &u, nil
}

func (c *Client) Accounts(ctx context.Context, userID int64) ([]Account, error) {
	pages, err := c.getPaged(ctx, fmt.Sprintf("/users/%d/accounts", userID), nil)
	if err != nil {
		return nil, err
	}
	var accounts []Account
	for _, page := range pages {
		var pageAccounts []Account
		if err := json.Unmarshal(page, &pageAccounts); err != nil {
			return nil, fmt.Errorf("decode accounts: %w", err)
		}
		accounts = append(accounts, pageAccounts...)
	}
	return accounts, nil
}

func (c *Client) Budget(ctx context.Context, userID int64) ([]BudgetPackage, error) {
	q := url.Values{"roll_up": {"1"}}
	pages, err := c.getPaged(ctx, fmt.Sprintf("/users/%d/budget", userID), q)
	if err != nil {
		return nil, err
	}
	var pkgs []BudgetPackage
	for _, page := range pages {
		var pagePkgs []BudgetPackage
		if err := json.Unmarshal(page, &pagePkgs); err != nil {
			return nil, fmt.Errorf("decode budget: %w", err)
		}
		pkgs = append(pkgs, pagePkgs...)
	}
	return pkgs, nil
}

func (c *Client) BudgetSummary(ctx context.Context, userID int64, period string, interval int, start, end string) (*BudgetSummary, error) {
	q := url.Values{
		"period":     {period},
		"interval":   {strconv.Itoa(interval)},
		"start_date": {start},
		"end_date":   {end},
	}
	body, err := c.get(ctx, fmt.Sprintf("/users/%d/budget_summary", userID), q)
	if err != nil {
		return nil, err
	}
	var s BudgetSummary
	if err := json.Unmarshal(body, &s); err != nil {
		return nil, fmt.Errorf("decode budget_summary: %w", err)
	}
	return &s, nil
}

// Transactions lists an account's transactions in [start, end]. When
// updatedSince is non-empty (an ISO 8601 timestamp) the result is narrowed to
// transactions changed since then, which is how an incremental sync picks up
// backdated inserts and edits alike.
func (c *Client) Transactions(ctx context.Context, accountID int64, start, end, updatedSince string) ([]Transaction, error) {
	q := url.Values{
		"start_date": {start},
		"end_date":   {end},
		"per_page":   {strconv.Itoa(transactionsPerPage)},
	}
	if updatedSince != "" {
		q.Set("updated_since", updatedSince)
	}
	pages, err := c.getPaged(ctx, fmt.Sprintf("/accounts/%d/transactions", accountID), q)
	if err != nil {
		return nil, err
	}
	var txs []Transaction
	for _, page := range pages {
		var pageTxs []Transaction
		if err := json.Unmarshal(page, &pageTxs); err != nil {
			return nil, fmt.Errorf("decode transactions: %w", err)
		}
		txs = append(txs, pageTxs...)
	}
	return txs, nil
}

func (c *Client) TransactionCount(ctx context.Context, accountID int64, start, end string) (int, error) {
	path := fmt.Sprintf("/accounts/%d/transactions", accountID)
	q := url.Values{
		"start_date": {start},
		"end_date":   {end},
		"per_page":   {strconv.Itoa(minPerPage)},
	}
	_, header, err := c.fetch(ctx, path, c.base+path+"?"+q.Encode())
	if err != nil {
		return 0, err
	}
	total, err := strconv.Atoi(header.Get("Total"))
	if err != nil {
		return 0, fmt.Errorf("get %s: invalid Total header %q", path, header.Get("Total"))
	}
	return total, nil
}
