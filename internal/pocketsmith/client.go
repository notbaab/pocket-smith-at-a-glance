package pocketsmith

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type Client struct {
	base string
	key  string
	hc   *http.Client
}

func New(key string, base ...string) *Client {
	b := "https://api.pocketsmith.com/v2"
	if len(base) > 0 && base[0] != "" {
		b = base[0]
	}
	return &Client{
		base: b,
		key:  key,
		hc:   &http.Client{Timeout: 15 * time.Second},
	}
}

func (c *Client) get(ctx context.Context, path string, query url.Values) ([]byte, error) {
	u := c.base + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, fmt.Errorf("build request %s: %w", path, err)
	}
	req.Header.Set("X-Developer-Key", c.key)
	req.Header.Set("Accept", "application/json")
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("get %s: %w", path, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("get %s: status %d", path, resp.StatusCode)
	}
	return body, nil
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
	for page := 0; page < 20; page++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, fmt.Errorf("build request %s: %w", path, err)
		}
		req.Header.Set("X-Developer-Key", c.key)
		req.Header.Set("Accept", "application/json")
		resp, err := c.hc.Do(req)
		if err != nil {
			return nil, fmt.Errorf("get %s: %w", path, err)
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		resp.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", path, err)
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("get %s: status %d", path, resp.StatusCode)
		}
		pages = append(pages, body)

		next := nextLink(resp.Header.Get("Link"))
		if next == "" {
			break
		}
		u = next
	}
	return pages, nil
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

func (c *Client) Transactions(ctx context.Context, accountID int64, start, end string) ([]Transaction, error) {
	q := url.Values{"start_date": {start}, "end_date": {end}}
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
