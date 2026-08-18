# PocketSmith At A Glance — Staged Implementation Plan

This is the build plan for `SPEC.md`. Read `SPEC.md` first; it is the authority. Where
this plan and the spec disagree, the spec wins — except that this plan pins down exact
file names, function signatures, and checkpoints, and those are binding.

Work **one stage at a time, in order**. Do not start stage N+1 until stage N's checkpoint
passes. Each checkpoint is a command the human runs and an expected output.

---

## Global rules — these apply to every stage

1. **Do not add code comments.** No `//` explanation lines, no doc comments, no
   `/* */` blocks, no commented-out code. The code must read on its own. The only text
   allowed outside of code is in `.sql` migration files (where a short `--` note about
   archive-vs-cache tables is permitted, because those already exist in the spec) and in
   `.md` files. If you feel the urge to explain a line, rename the variable instead.
2. **Do not add dependencies.** The entire allowed set is `modernc.org/sqlite` and
   `gopkg.in/yaml.v3`. No testify, no chi, no zerolog, no migration library, no
   `github.com/...` anything. Use `testing`, `net/http`, `log/slog`, `database/sql`.
3. **SQL lives only in `internal/store`.** If a query string appears in any other
   package, the stage fails.
4. **The PocketSmith client exposes exactly one method:**
   `get(ctx, path string, query url.Values) ([]byte, error)`. Lowercase `get`, plus
   whatever exported typed wrappers call it. No `http.MethodPost` / `MethodPut` /
   `MethodDelete` anywhere in the repo.
5. **The developer key never appears** in a log line, an error string, a `polls.error`
   value, a template, or `/healthz`.
6. **No float money crosses the store boundary.** Floats become integer minor units in
   `internal/poller/transform.go` and nowhere else.
7. Every file you create must be listed in the stage's file list. Do not invent extra
   packages or "helpers" files.
8. Run `gofmt -l .` and `go vet ./...` before declaring a stage done. Both must be silent.
9. Tests are `_test.go` files in the same package. Table-driven where there is more than
   one case.

### Final file layout (build toward this, nothing more)

```
go.mod
config.example.yaml
cmd/psdash/main.go
internal/config/config.go
internal/config/config_test.go
internal/money/money.go
internal/money/money_test.go
internal/pocketsmith/client.go
internal/pocketsmith/types.go
internal/store/store.go
internal/store/migrate.go
internal/store/write.go
internal/store/read.go
internal/store/prune.go
internal/store/prefs.go
internal/store/store_test.go
internal/store/migrations/0001_init.sql
internal/store/migrations/0002_account_prefs.sql
internal/poller/poller.go
internal/poller/transform.go
internal/poller/transform_test.go
internal/poller/testdata/*.json
internal/view/view.go
internal/view/view_test.go
internal/server/server.go
internal/server/assets.go
internal/server/server_test.go
internal/server/templates/index.html
internal/server/static/style.css
internal/server/static/app.js
```

---

## Stage 0 — Scaffold

**Goal:** an empty module that builds.

### Tasks

```bash
cd /Users/notbaab/Dropbox/Programming/pocket-smith-at-a-glance
go mod init github.com/notbaab/psdash
go get modernc.org/sqlite
go get gopkg.in/yaml.v3
mkdir -p data secrets
```

Create `.gitignore`:

```
/data/
/secrets/
/config.yaml
/psdash
```

Create `cmd/psdash/main.go` with a `main` that prints nothing and exits 0 for now.

Create `config.example.yaml` — a literal copy of the YAML block in `SPEC.md`
§Configuration, with the two savings accounts left as placeholder IDs.

### Checkpoint 0

```bash
go build ./... && echo SCAFFOLD-OK
```

Expected: prints `SCAFFOLD-OK`. `git status` shows `data/` and `secrets/`
untracked-and-ignored.

---

## Stage 1 — `internal/money`

**Goal:** integer minor-unit money with correct formatting. No dependencies, fully tested
in isolation.

### `internal/money/money.go`

```go
package money

import (
	"fmt"
	"math"
	"strings"
)

type Money struct {
	Minor    int64
	Currency string
}

var zeroDecimal = map[string]bool{
	"BIF": true, "CLP": true, "DJF": true, "GNF": true, "ISK": true,
	"JPY": true, "KMF": true, "KRW": true, "PYG": true, "RWF": true,
	"UGX": true, "UYI": true, "VND": true, "VUV": true, "XAF": true,
	"XOF": true, "XPF": true,
}

func Exponent(code string) int {
	if zeroDecimal[strings.ToUpper(code)] {
		return 0
	}
	return 2
}

func FromFloat(v float64, code string) Money {
	scale := math.Pow(10, float64(Exponent(code)))
	return Money{Minor: int64(math.Round(v * scale)), Currency: strings.ToUpper(code)}
}

func New(minor int64, code string) Money {
	return Money{Minor: minor, Currency: strings.ToUpper(code)}
}

func (m Money) Abs() Money {
	if m.Minor < 0 {
		return Money{Minor: -m.Minor, Currency: m.Currency}
	}
	return m
}

func (m Money) Sub(o Money) Money {
	return Money{Minor: m.Minor - o.Minor, Currency: m.Currency}
}

func (m Money) Add(o Money) Money {
	return Money{Minor: m.Minor + o.Minor, Currency: m.Currency}
}

func (m Money) IsZero() bool { return m.Minor == 0 }

func (m Money) Float() float64 {
	return float64(m.Minor) / math.Pow(10, float64(Exponent(m.Currency)))
}

func (m Money) String() string {
	exp := Exponent(m.Currency)
	neg := m.Minor < 0
	n := m.Minor
	if neg {
		n = -n
	}
	var body string
	if exp == 0 {
		body = group(fmt.Sprintf("%d", n))
	} else {
		div := int64(math.Pow(10, float64(exp)))
		body = fmt.Sprintf("%s.%0*d", group(fmt.Sprintf("%d", n/div)), exp, n%div)
	}
	sign := ""
	if neg {
		sign = "-"
	}
	if m.Currency == "" {
		return sign + body
	}
	return sign + body + " " + m.Currency
}

func group(s string) string {
	if len(s) <= 3 {
		return s
	}
	var b strings.Builder
	lead := len(s) % 3
	if lead > 0 {
		b.WriteString(s[:lead])
	}
	for i := lead; i < len(s); i += 3 {
		if b.Len() > 0 {
			b.WriteByte(',')
		}
		b.WriteString(s[i : i+3])
	}
	return b.String()
}
```

### `internal/money/money_test.go`

Table tests covering at minimum:

| Input | Expected |
|---|---|
| `FromFloat(1234.56, "NZD").Minor` | `123456` |
| `FromFloat(-1234.565, "NZD").Minor` | `-123457` (round half away from zero) |
| `FromFloat(1234, "JPY").Minor` | `1234` |
| `FromFloat(0.1+0.2, "NZD").Minor` | `30` (float noise does not leak) |
| `New(123456, "NZD").String()` | `"1,234.56 NZD"` |
| `New(-50, "NZD").String()` | `"-0.50 NZD"` |
| `New(1234567, "JPY").String()` | `"1,234,567 JPY"` |
| `New(0, "NZD").String()` | `"0.00 NZD"` |
| `New(1000000000, "NZD").String()` | `"10,000,000.00 NZD"` |

### Checkpoint 1

```bash
go test ./internal/money/ -v 2>&1 | tail -20
```

Expected: `PASS`, at least 9 subtests, `ok github.com/notbaab/psdash/internal/money`.

Also run: `grep -rn "//" internal/money/*.go | grep -v "_test" ; echo "comment-check done"` —
expected to print only `comment-check done`.

---

## Stage 2 — `internal/config`

**Goal:** parse, validate, and path-resolve the config. Fail fast with clear messages.

### `internal/config/config.go`

```go
package config

type Budgets struct {
	HideCategories   []int64 `yaml:"hide_categories"`
	HideZeroForecast bool    `yaml:"hide_zero_forecast"`
	HideTransfers    bool    `yaml:"hide_transfers"`
}

type Retention struct {
	BudgetCacheDays int `yaml:"budget_cache_days"`
}

type Config struct {
	Listen    string    `yaml:"listen"`
	KeyFile   string    `yaml:"key_file"`
	DBPath    string    `yaml:"db_path"`
	Refresh   string    `yaml:"refresh"`
	Timezone  string    `yaml:"timezone"`
	Budgets   Budgets   `yaml:"budgets"`
	Retention Retention `yaml:"retention"`

	RefreshInterval time.Duration `yaml:"-"`
	Location        *time.Location `yaml:"-"`
	Key             string         `yaml:"-"`
}

func Load(path string, allowAnyInterface bool) (*Config, error)
```

> **Revised after Stage 8.** The account list is no longer configured — every
> PocketSmith account is discovered on each poll, and which ones show (plus their
> savings goals) is UI state stored in the `account_prefs` table (`internal/store`),
> not config. `SavingsAccount`, `Config.SavingsAccounts`, and `Config.Savings(id)` were
> removed accordingly; see `internal/store/prefs.go` and `internal/view/view.go`.

`Load` must, in this order:

1. `os.ReadFile(path)`; wrap errors as `read config %s: %w`.
2. `yaml.Unmarshal` with `dec.KnownFields(true)` via `yaml.NewDecoder` so an unknown key
   is an error, not a silent typo.
3. Resolve `KeyFile` and `DBPath` against `filepath.Dir(absolutePathOfConfig)` when they
   are relative. Use `filepath.Abs` on the config path first.
4. `os.MkdirAll(filepath.Dir(c.DBPath), 0o755)`.
5. Read the key file, `strings.TrimSpace` it, error if empty. Store in `c.Key`.
   **Never** put `c.Key` in an error message.
6. `time.ParseDuration(c.Refresh)`; error if `<= 0`.
7. `time.LoadLocation(c.Timezone)`.
8. Error if the host part of `Listen` is `0.0.0.0` or empty and `!allowAnyInterface`,
   with message `listen %q binds all interfaces; pass --allow-any-interface to override`.
   Use `net.SplitHostPort`.

### `internal/config/config_test.go`

Use `t.TempDir()`. Write a config file and a key file, then assert:

- A valid config loads; `RefreshInterval == 30 * time.Minute`; `DBPath` is absolute and
  under the temp dir; `Key == "secret-key"`.
- `listen: "0.0.0.0:8080"` errors unless `allowAnyInterface` is true.
- `timezone: "Not/AZone"` errors.
- `refresh: "banana"` errors.
- A config with an unknown top-level key errors.
- **No error message from any failing case contains the key file's contents.** Write the
  key as the literal `SUPERSECRET` and assert `!strings.Contains(err.Error(), "SUPERSECRET")`.

### Checkpoint 2

```bash
go test ./internal/config/ -v 2>&1 | tail -25
```

Expected: `PASS` with at least 7 subtests including the key-leak test.

---

## Stage 3 — `internal/store`: open + migrate

**Goal:** a database file that exists, has the schema from the spec, and has correct
pragmas.

### `internal/store/migrations/0001_init.sql`

Copy the entire schema block from `SPEC.md` §Schema **verbatim**, including the
`-- ARCHIVE` / `-- RENDER CACHE` comments and every index. Do not reorder, do not rename,
do not add columns. `trigger` is a reserved-ish word in some dialects — SQLite accepts it,
but always quote it as `"trigger"` in Go query strings.

### `internal/store/store.go`

```go
package store

type Store struct {
	db *sql.DB
}

func Open(path string) (*Store, error)
func (s *Store) Close() error
func (s *Store) DB() *sql.DB
```

`Open` must:

```go
dsn := path + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(ON)&_pragma=synchronous(NORMAL)"
db, err := sql.Open("sqlite", dsn)
db.SetMaxOpenConns(4)
db.SetMaxIdleConns(4)
```

Then `db.PingContext`, then `Migrate(db)`. Import `_ "modernc.org/sqlite"`.

After opening, verify the pragmas actually took by querying `PRAGMA journal_mode` and
erroring if the result is not `wal`. Query-string pragmas silently no-op if misspelled;
this check is the difference between "we set WAL" and "we think we set WAL".

### `internal/store/migrate.go`

Roughly 40 lines. Embed and apply in order.

```go
//go:embed migrations/*.sql
var migrationFS embed.FS

func Migrate(db *sql.DB) error {
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (
		version INTEGER PRIMARY KEY, applied_at TEXT NOT NULL)`); err != nil {
		return err
	}
	entries, err := fs.ReadDir(migrationFS, "migrations")
	if err != nil {
		return err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	for _, name := range names {
		v, err := strconv.Atoi(strings.SplitN(name, "_", 2)[0])
		if err != nil {
			return fmt.Errorf("migration %s: bad version prefix", name)
		}
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE version = ?`, v).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			continue
		}
		body, err := migrationFS.ReadFile("migrations/" + name)
		if err != nil {
			return err
		}
		tx, err := db.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(string(body)); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %s: %w", name, err)
		}
		if _, err := tx.Exec(`INSERT INTO schema_migrations (version, applied_at) VALUES (?, ?)`,
			v, time.Now().UTC().Format(time.RFC3339)); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}
```

### Checkpoint 3

Write a throwaway `TestOpenMigrates` in `store_test.go` that opens `t.TempDir()+"/t.db"`
twice in a row (proving migrations are idempotent), then:

```bash
go test ./internal/store/ -run TestOpenMigrates -v
```

Expected: `PASS`, no error on the second open.

Then, manually:

```bash
cat > /tmp/mig.go <<'EOF'
package main
import ("fmt";"github.com/notbaab/psdash/internal/store")
func main(){ s,err:=store.Open("./data/check.db"); if err!=nil{panic(err)}; s.Close(); fmt.Println("OK") }
EOF
go run /tmp/mig.go
sqlite3 ./data/check.db "SELECT name FROM sqlite_master WHERE type='table' ORDER BY name;"
sqlite3 ./data/check.db "PRAGMA journal_mode;"
rm -f ./data/check.db*
```

Expected table list, exactly:
`accounts, balance_samples, budget_samples, categories, meta, month_end_balances, polls, schema_migrations, sqlite_sequence, summary_samples`
and `PRAGMA journal_mode` → `wal`.

---

## Stage 4 — `internal/store`: write + read

**Goal:** one poll cycle in, one page's worth of rows out, all inside transactions. This
is the stage that makes the append-only guarantee real.

### Row types — put these in `store.go`

```go
type PollResult struct {
	StartedAt time.Time
	FinishedAt time.Time
	Trigger   string
	Err       error
	UserID    int64
	BaseCurrency string
	Accounts  []AccountRow
	Balances  []BalanceRow
	Categories []CategoryRow
	Budgets   []BudgetRow
	Summary   *SummaryRow
}

type AccountRow struct {
	ID       int64
	Title    string
	Type     string
	Currency string
}

type BalanceRow struct {
	AccountID     int64
	Balance       int64
	BalanceInBase int64
	ExchangeRate  float64
	BalanceDate   string
	MTDDelta      sql.NullInt64
}

type CategoryRow struct {
	ID         int64
	Title      string
	IsTransfer bool
}

type BudgetRow struct {
	CategoryID  int64
	Kind        string
	Actual      int64
	Forecast    int64
	PeriodStart string
	PeriodEnd   string
}

type SummaryRow struct {
	IncomeActual    int64
	IncomeForecast  int64
	ExpenseActual   int64
	ExpenseForecast int64
	PeriodStart     string
	PeriodEnd       string
}
```

### `internal/store/write.go`

```go
func (s *Store) RecordPoll(ctx context.Context, r PollResult) (int64, error)
```

Contract, and this is the part that must be exactly right:

- Opens **one** `tx`. Everything below is inside it. `defer tx.Rollback()`.
- Inserts the `polls` row first (to get `poll_id`), with `ok = 0` and `error = r.Err.Error()`
  when `r.Err != nil`, else `ok = 1` and `error = NULL`.
- **If `r.Err != nil`, commit immediately and return.** No accounts, no balances, no
  budgets, no summary, no meta. A failed cycle writes exactly one row.
- Otherwise: upsert `meta` (`user_id`, `base_currency`), upsert `accounts` and
  `categories` (`first_seen` set on insert, `last_seen` always updated), then insert
  `balance_samples`, `budget_samples`, and `summary_samples` against `poll_id`.
- Timestamps written as `t.UTC().Format(time.RFC3339)`.

Upsert shape to use:

```sql
INSERT INTO accounts (id, title, type, currency, first_seen, last_seen)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
  title = excluded.title,
  type = excluded.type,
  currency = excluded.currency,
  last_seen = excluded.last_seen
```

Also in `write.go`:

```go
func (s *Store) SetMeta(ctx context.Context, tx *sql.Tx, key, value string) error
func (s *Store) RecordMonthEnd(ctx context.Context, month string) error
```

Leave `RecordMonthEnd` as a stub returning `nil` until Stage 9.

### `internal/store/read.go`

```go
type Snapshot struct {
	PollID       int64
	FetchedAt    time.Time
	BaseCurrency string
	Accounts     []AccountBalance
	Budgets      []BudgetSample
	Summary      *SummaryRow
	HasData      bool
}

type AccountBalance struct {
	AccountID     int64
	Title         string
	Currency      string
	Balance       int64
	BalanceInBase int64
	ExchangeRate  float64
	BalanceDate   string
	MTDDelta      sql.NullInt64
}

type BudgetSample struct {
	CategoryID  int64
	Category    string
	IsTransfer  bool
	Kind        string
	Actual      int64
	Forecast    int64
	PeriodStart string
	PeriodEnd   string
}

type Health struct {
	LastPollAt          time.Time
	LastOK              bool
	LastSuccessAt       time.Time
	ConsecutiveFailures int
	LastError           string
	HasPolls            bool
}

func (s *Store) LatestSnapshot(ctx context.Context) (*Snapshot, error)
func (s *Store) Health(ctx context.Context) (Health, error)
func (s *Store) GetMeta(ctx context.Context, key string) (string, bool, error)
```

`LatestSnapshot` **must** run inside a single read transaction:

```go
tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
if err != nil { return nil, err }
defer tx.Rollback()
```

and resolve the poll once:

```go
var pollID int64
err = tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(id), 0) FROM polls WHERE ok = 1`).Scan(&pollID)
if pollID == 0 { return &Snapshot{HasData: false}, nil }
```

`ConsecutiveFailures` is derived, not stored:

```sql
SELECT COUNT(*) FROM polls
WHERE id > COALESCE((SELECT MAX(id) FROM polls WHERE ok = 1), 0)
```

### `internal/store/store_test.go`

- `TestRecordPollRoundTrip`: write a synthetic successful poll with 2 accounts (one NZD,
  one USD), 3 budget rows, 1 summary. Read `LatestSnapshot`. Assert every field survives,
  including `ExchangeRate` and `MTDDelta` null-ness.
- `TestFailedPollWritesOnlyPollRow`: count rows in every table, record a failed poll,
  count again. Only `polls` increments. Assert `LatestSnapshot` still returns the
  *previous* successful poll.
- `TestTwoPollsBothRetained`: record two successful polls, assert
  `SELECT COUNT(*) FROM balance_samples` is `2 * len(accounts)` and `LatestSnapshot`
  returns the second.
- `TestHealthConsecutiveFailures`: success, fail, fail → `ConsecutiveFailures == 2`,
  `LastOK == false`, `LastError` non-empty.
- `TestPollErrorNeverContainsKey`: record a failed poll whose error string is
  `fmt.Errorf("request failed: %w", errors.New("boom"))` and assert the stored `error`
  column equals that string — this test is the anchor for the guardrail; the poller side
  is tested in Stage 7.

### Checkpoint 4

```bash
go test ./internal/store/ -v 2>&1 | tail -30
```

Expected: `PASS` on all five tests.

---

## Stage 5 — `internal/pocketsmith`: read-only client + fixture capture

**Goal:** a client that physically cannot write, and real captured JSON to build the
transform against.

### `internal/pocketsmith/client.go`

```go
package pocketsmith

type Client struct {
	base string
	key  string
	hc   *http.Client
}

func New(key string) *Client {
	return &Client{
		base: "https://api.pocketsmith.com/v2",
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
```

Note what is absent: no `Method` parameter, no `body` parameter, no exported `Do`. The
error strings carry `path` (which never contains the key) and never `req.Header`.

`getPaged` follows `Link: rel="next"` with a hard cap of 20 pages, returning
`[][]byte`. Parse the `Link` header by splitting on `,` then `;`, taking the `<...>`
between angle brackets for the segment whose params contain `rel="next"`. Follow the
absolute URL from the header directly; do not re-prepend `c.base`.

Typed wrappers, all of which call `get`/`getPaged`:

```go
func (c *Client) Me(ctx context.Context) (*User, error)
func (c *Client) Accounts(ctx context.Context, userID int64) ([]Account, error)
func (c *Client) Budget(ctx context.Context, userID int64) ([]BudgetPackage, error)
func (c *Client) BudgetSummary(ctx context.Context, userID int64) (*BudgetSummary, error)
func (c *Client) Transactions(ctx context.Context, accountID int64, start, end string) ([]Transaction, error)
```

`Budget` passes `roll_up=1`. `Transactions` passes `start_date` and `end_date` and pages.

### `internal/pocketsmith/types.go`

Start from these shapes; **Stage 5's checkpoint is what corrects them.**

```go
type User struct {
	ID           int64  `json:"id"`
	BaseCurrency string `json:"base_currency_code"`
}

type Account struct {
	ID                          int64   `json:"id"`
	Title                       string  `json:"title"`
	Type                        string  `json:"type"`
	CurrencyCode                string  `json:"currency_code"`
	CurrentBalance              float64 `json:"current_balance"`
	CurrentBalanceInBaseCurrency float64 `json:"current_balance_in_base_currency"`
	CurrentBalanceExchangeRate  *float64 `json:"current_balance_exchange_rate"`
	CurrentBalanceDate          string  `json:"current_balance_date"`
}

type BudgetPeriod struct {
	StartDate      string  `json:"start_date"`
	EndDate        string  `json:"end_date"`
	Current        bool    `json:"current"`
	ActualAmount   float64 `json:"actual_amount"`
	ForecastAmount float64 `json:"forecast_amount"`
	CurrencyCode   string  `json:"currency_code"`
}

type BudgetSide struct {
	Periods []BudgetPeriod `json:"periods"`
}

type BudgetPackage struct {
	Category *Category   `json:"category"`
	Income   *BudgetSide `json:"income"`
	Expense  *BudgetSide `json:"expense"`
}

type Category struct {
	ID         int64 `json:"id"`
	Title      string `json:"title"`
	IsTransfer bool  `json:"is_transfer"`
}

type Transaction struct {
	ID     int64   `json:"id"`
	Date   string  `json:"date"`
	Amount float64 `json:"amount"`
}
```

`BudgetSummary` is the one shape you must not guess at. Define it only after seeing real
JSON in the checkpoint below.

### Capture harness — `cmd/psdash/main.go` gets a `-probe` flag

```
psdash -config ./config.yaml -probe me
psdash -config ./config.yaml -probe accounts
psdash -config ./config.yaml -probe budget
psdash -config ./config.yaml -probe budget_summary
psdash -config ./config.yaml -probe transactions -account 12345
```

Each prints the raw response body to stdout, indented via `json.Indent`, and exits. This
is a development affordance and stays in the final binary.

### Checkpoint 5

The human puts a real developer key in `./secrets/pocketsmith_key` and a real
`config.yaml`, then:

```bash
go build -o psdash ./cmd/psdash
./psdash -config ./config.yaml -probe me
./psdash -config ./config.yaml -probe budget_summary | head -40
```

Expected: real JSON for both. Save every probe's output into
`internal/poller/testdata/` as `me.json`, `accounts.json`, `budget.json`,
`budget_summary.json`, `transactions.json` — **with account titles and balances edited to
fake values by hand**, keeping the structure and signs intact.

Then correct `types.go` against what actually came back, especially `BudgetSummary` and
the `current` flag inside `periods[]`.

Also run:

```bash
grep -rn "MethodPost\|MethodPut\|MethodDelete\|MethodPatch" ./internal ./cmd; echo "EXIT=$?"
```

Expected: no matches, `EXIT=1`.

---

## Stage 6 — `internal/poller/transform.go`

**Goal:** the single place where floats become integers and signs become magnitudes.
Pure functions, no network, no database. This is the most test-heavy stage.

### Signatures

```go
package poller

func transformAccounts(accts []pocketsmith.Account, base string, mtd map[int64]int64) ([]store.AccountRow, []store.BalanceRow)

func transformBudget(pkgs []pocketsmith.BudgetPackage, base string) ([]store.CategoryRow, []store.BudgetRow)

func transformSummary(s *pocketsmith.BudgetSummary, base string) *store.SummaryRow

func sumTransactions(txs []pocketsmith.Transaction, currency string) int64
```

> **Revised after Stage 8.** `transformAccounts` no longer takes `cfg`. With the account
> list moved out of config, the poller fetches transactions and computes `mtd` for every
> account returned by `client.Accounts`, not a configured subset — see
> `internal/poller/poller.go`.
>
> **Revised again, post-Stage-8.** `transformAccounts` gained a fifth parameter, `ytd
> map[int64]int64`, and `store.BalanceRow`/`AccountBalance` gained `YTDDelta
> sql.NullInt64` (migration `0003_ytd_delta.sql`). The poller fetches each account's
> transactions once, from the first of the *year* through today, and derives both
> deltas from that single result: `sumTransactions` for the full range (`ytd`), and a
> new `sumTransactionsSince(txs, currency, since string) int64` filtered to the current
> month (`mtd`) — one API call per account instead of two. Accounts PocketSmith doesn't
> drive by transactions (e.g. a manually-valued investment account) legitimately end up
> with `Valid: false` on both — there's nothing to sum.

### Rules, each of which needs a test

1. `money.FromFloat(a.CurrentBalance, a.CurrencyCode)` for `balance`;
   `money.FromFloat(a.CurrentBalanceInBaseCurrency, base)` for `balance_in_base`.
2. `exchange_rate`: if `a.CurrentBalanceExchangeRate == nil` **or** `a.CurrencyCode == base`,
   store `1.0`. Otherwise store the pointer's value. Never store `0`.
3. `mtd_delta` is set for every account ID present in the `mtd` map (built by the poller
   from a transactions fetch per account — see revision note below); everything else
   gets `sql.NullInt64{Valid: false}`. `ytd_delta` works the same way from a `ytd` map
   (added after Stage 8 — see below).
4. For each `BudgetPackage`, handle `Income` and `Expense` independently. A nil side is
   skipped, not defaulted.
5. Within a side, select the period where `Current == true`. **If no period is current,
   skip that side entirely.** Do not fall back to the last element.
6. `actual` and `forecast` are stored as **positive magnitudes**: take
   `money.FromFloat(p.ActualAmount, base).Abs().Minor`. This applies to income and expense
   alike.
7. A category with a nil `Category` pointer is skipped.
8. `sumTransactions` sums `amount` at the account's currency exponent and keeps the sign —
   an MTD delta may legitimately be negative.
9. Period dates pass through as `YYYY-MM-DD` strings, unmodified. If a period's
   `StartDate` or `EndDate` is empty, skip the row.

### `internal/poller/transform_test.go`

Load the fixtures with `os.ReadFile("testdata/budget.json")`, unmarshal, transform, and
assert. Required cases:

- `TestTransformBudgetSignsArePositive`: after transform, **every** `Actual` and
  `Forecast` in the result is `>= 0`. Iterate all of them; this is the guardrail test.
- `TestTransformBudgetSkipsNonCurrentPeriods`: a hand-built package whose periods are all
  `current: false` produces zero rows.
- `TestTransformBudgetHandlesNilSides`: a package with `income: null` produces exactly one
  row, of kind `expense`.
- `TestTransformAccountsExchangeRate`: a base-currency account with a null rate gets
  `1.0`; a foreign account with rate `0.61` keeps `0.61`.
- `TestTransformAccountsMTDOnlyForConfigured`: two accounts, one configured, one not →
  exactly one row with `MTDDelta.Valid == true`.
- `TestSumTransactions`: `[{amount: -12.34}, {amount: 100.00}]` in NZD → `8766`.
- `TestTransformNonBaseCurrency`: a USD account in an NZD base keeps `Currency: "USD"` on
  `AccountRow` while `BalanceInBase` uses the NZD exponent.

### Checkpoint 6

```bash
go test ./internal/poller/ -v 2>&1 | tail -30
```

Expected: `PASS` on all seven. Then:

```bash
go test ./internal/poller/ -run TestTransformBudgetSignsArePositive -v
```

Expected: `PASS` — and it must be reading the real captured `testdata/budget.json`, not a
synthetic literal. If the fixture has no expense rows, the checkpoint has not been met;
recapture it.

---

## Stage 7 — `internal/poller/poller.go`

**Goal:** the loop. Fetch everything into memory, then one atomic write.

### Signatures

```go
type Poller struct {
	cfg     *config.Config
	client  *pocketsmith.Client
	store   *store.Store
	trigger chan string
	mu      sync.Mutex
	lastManual time.Time
}

func New(cfg *config.Config, c *pocketsmith.Client, s *store.Store) *Poller

func (p *Poller) Run(ctx context.Context)

func (p *Poller) Trigger() bool

func (p *Poller) pollOnce(ctx context.Context, reason string)
```

### `Run`

```go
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
```

`trigger` is `make(chan string, 1)`. `Trigger()` takes the mutex, returns `false` if
`time.Since(p.lastManual) < 60*time.Second`, otherwise sets `lastManual`, does a
non-blocking send, and returns `true`. The throttle lives here, server-side, never in the
browser.

### `pollOnce`

```go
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
		if err := p.store.Prune(ctx, p.cfg.Retention.BudgetCacheDays); err != nil {
			slog.Error("prune", "err", err)
		}
	}
	if err := p.maybeRecordMonthEnd(ctx); err != nil {
		slog.Error("month end", "err", err)
	}
}
```

`Prune` and `maybeRecordMonthEnd` are Stage 9; stub them to `nil` now and wire them then.

### `fetch`

1. `userID`: `store.GetMeta(ctx, "user_id")`. If absent, `client.Me(ctx)` and carry the
   ID and `base_currency` into the `PollResult` so `RecordPoll` writes them. If `Me` fails
   and there is no cached ID, return the error — the cycle fails, the process lives.
2. `client.Accounts`.
3. `client.Budget`, `client.BudgetSummary`.
4. For each configured savings account, `client.Transactions` from the first of the
   current month in `cfg.Location` through today, summed via `sumTransactions`.
5. **Any error at any step returns `(PollResult{}, err)` immediately.** No partial result.

Month start:

```go
now := time.Now().In(p.cfg.Location)
start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, p.cfg.Location).Format("2006-01-02")
end := now.Format("2006-01-02")
```

### Test — `internal/poller/poller_test.go`

Point the client at an `httptest.Server` by adding an unexported `base` override
constructor `newForTest(base, key string) *Client` in the `pocketsmith` package plus a
tiny exported test seam — or simpler, make `New(key string)` read an optional base from a
second variadic arg: `func New(key string, base ...string) *Client`. Use the second form;
it needs no test-only exports.

- `TestPollOnceFailureWritesOnlyPollRow`: server returns 500 for `/accounts`. Count rows
  in `balance_samples` before and after: unchanged. `polls` gains exactly one row with
  `ok = 0`.
- `TestPollOnceSuccessWritesEverything`: server serves the Stage 5 fixtures. After one
  poll, `LatestSnapshot().HasData == true` and account count matches the fixture.
- `TestTriggerThrottle`: two `Trigger()` calls in a row → `true`, then `false`.
- `TestErrorNeverContainsKey`: server returns 401. Read the `polls.error` column and
  assert it does not contain the key string used to construct the client.

### Checkpoint 7

```bash
go test ./internal/poller/ -v 2>&1 | tail -40
```

Expected: `PASS`, including `TestErrorNeverContainsKey`.

---

## Stage 8 — `internal/view` + `internal/server`

**Goal:** a page. This stage ends with something the human looks at in a browser.

### 8a — `internal/view/view.go`

Types exactly as declared in `SPEC.md` §View layer. `Money` there is
`money.Money` — do not define a second one.

```go
func Build(snap *store.Snapshot, h store.Health, cfg *config.Config) Page
```

Rules:

- `FetchedAt` = `snap.FetchedAt.In(cfg.Location)`.
- `Stale` = `time.Since(snap.FetchedAt) > 2*cfg.RefreshInterval`.
- Every account in `snap.Accounts` is split into `Savings` (visible) or `Hidden`, based
  on `AccountBalance.Hidden` (sourced from `account_prefs`, not config). `Label` is
  always `snap` title — there is no config override anymore.
- `SavingsTotal` sums `BalanceInBase` in the base currency **over visible accounts
  only**. `SavingsDelta` sums `MTDDelta` the same way, and `SavingsYearDelta` sums
  `YTDDelta` the same way — both only where `Valid`, and **only for accounts already in
  the base currency**; for a foreign account, convert with the stored `ExchangeRate`:
  `int64(math.Round(float64(minor) * rate))`. Do not sum raw balances across currencies,
  and do not include hidden accounts in any sum.
- `GoalTarget` comes from `AccountBalance.Goal` (`account_prefs.goal`, minor units,
  account currency) — zero value means no goal set.
- `GoalPct = float64(Balance.Minor) / float64(GoalTarget.Minor) * 100` when the goal is
  non-zero, else `0`. `GoalBarPct` is that value clamped to `[0, 100]`.
- Budget filtering, applied here and never in SQL, in this order:
  `hide_categories` → `hide_transfers` (when `IsTransfer`) → `hide_zero_forecast` (when
  `Forecast == 0`).
- `PctUsed = Actual/Forecast*100`, `0` when `Forecast == 0`. `BarPct` clamped.
- `Status`: `< 80` → `"ok"`, `< 100` → `"warn"`, `>= 100` → `"over"`.
- Sort: `Status == "over"` first, then `PctUsed` descending, then `Category` ascending as
  a stable tiebreak. Use `sort.SliceStable`.
- `LastError` is `h.LastError` when `!h.LastOK`, else `""`.

Tests: `TestBuildSortsOverBudgetFirst`, `TestBuildClampsBars`, `TestBuildHidesFiltered`,
`TestBuildConvertsForeignDelta`, `TestBuildSplitsHiddenAccounts`, `TestBuildStaleFlag`.

> **Revised after Stage 8.** Account curation moved from config to a UI-editable
> `account_prefs` table (hide/show/goal), with three new routes:
> `POST /accounts/{id}/hide`, `/show`, `/goal`. See `internal/store/prefs.go`,
> `internal/store/migrations/0002_account_prefs.sql`, and the handlers in
> `internal/server/server.go`. `SPEC.md` §Configuration, §Schema, §HTTP surface, and
> §View layer reflect the new design; treat those sections, not the code blocks
> originally pinned here, as authoritative for this area going forward.

### 8b — `internal/server/assets.go`

```go
//go:embed templates/*.html
var templateFS embed.FS

//go:embed static/*
var staticFS embed.FS

type Assets struct {
	fsys    fs.FS
	names   map[string]string
	dev     bool
	devDir  string
}

func NewAssets(dev bool) (*Assets, error)
func (a *Assets) Path(name string) string
func (a *Assets) Handler() http.Handler
```

At startup, for each file in `static/`, compute `sha256`, take the first 8 hex chars, and
record `style.css → /assets/style.a1b2c3d4.css`. `Handler` strips the fingerprint back to
the real name, serves from the FS, and sets
`Cache-Control: public, max-age=31536000, immutable`.

With `-dev`: `fsys = os.DirFS("internal/server/static")`, fingerprints recomputed per
request, `Cache-Control: no-store`, and templates re-parsed per request. `-dev` changes
nothing else.

### 8c — `internal/server/server.go`

```go
type Server struct {
	cfg    *config.Config
	store  *store.Store
	poller *poller.Poller
	assets *Assets
	tmpl   *template.Template
	dev    bool
}

func New(...) (*Server, error)
func (s *Server) Routes() http.Handler
```

Routes, using `http.ServeMux` patterns:

| Pattern | Handler |
|---|---|
| `GET /{$}` | `handleIndex` |
| `POST /refresh` | `handleRefresh` |
| `GET /healthz` | `handleHealth` |
| `GET /assets/` | `s.assets.Handler()` |

- `handleIndex`: `LatestSnapshot` + `Health` → if `!HasData`, render the `waiting` block
  with HTTP 200 and `h.LastError`; else `view.Build` and render. **No network call, ever.**
- `handleRefresh`: `s.poller.Trigger()`, then `http.Redirect(w, r, "/", http.StatusSeeOther)`
  regardless of whether the throttle allowed it. It does not wait for the poll.
- `handleHealth`: always HTTP 200, `application/json`:

```json
{
  "last_poll_at": "2026-08-16T04:12:00Z",
  "age_seconds": 312,
  "ok": true,
  "consecutive_failures": 0,
  "last_error": ""
}
```

Template funcs: `{{asset "style.css"}}`, plus `pct` (rounds a float to a whole-number
string) and `shortDate` (formats a `time.Time` as `2 Jan 2006`). Templates do no
arithmetic beyond calling these.

### 8d — templates and static

`index.html`: header (savings total, MTD delta with a `↑`/`↓` and the sign, "as of"
`<time datetime="{{RFC3339}}">`, refresh form, stale banner), savings section, budget
summary, budget table. Over-budget rows carry a literal text marker (`OVER`) next to the
bar, never colour alone.

The refresh control is a real form; JS only enhances it:

```html
<form method="post" action="/refresh" id="refresh-form">
  <button type="submit">Refresh</button>
</form>
```

`style.css`: system font stack, CSS custom properties for colour, a
`@media (prefers-color-scheme: dark)` block redefining them, and one
`@media (max-width: 800px)` rule collapsing the grid to a single column. Nothing else
about mobile.

`app.js`: the two behaviours in `SPEC.md` §app.js and nothing more. Guard everything with
`document.getElementById(...)` null checks so a missing element can't throw.

### 8e — `cmd/psdash/main.go`

Flags: `-config` (default `./config.yaml`), `-dev`, `-allow-any-interface`, `-prune`,
`-probe`, `-account`. Startup order: parse flags → load config → open store → build client
→ if `-probe`, run it and exit → if `-prune`, run it and exit → start poller in a
goroutine → `http.ListenAndServe(cfg.Listen, srv.Routes())`. Handle `SIGINT`/`SIGTERM`
with `signal.NotifyContext` and a graceful `srv.Shutdown`.

### Checkpoint 8

```bash
go build -o psdash ./cmd/psdash && ./psdash -config ./config.yaml
```

In another terminal:

```bash
curl -s localhost:8080/healthz | python3 -m json.tool
curl -s localhost:8080/ | head -40
```

Then in a browser at `http://127.0.0.1:8080/`, the human confirms:

1. Savings total, per-account rows, goal bars, budget summary, and the budget table all
   render with real numbers.
2. The refresh button works **with JavaScript disabled** (it is a form POST).
3. Clicking refresh twice in a row does not produce two polls — check the log for one
   `poll ok` line.
4. Narrowing the window to phone width causes no horizontal scrollbar.
5. Toggling macOS dark mode changes the page colours.
6. `-dev`: edit a colour in `internal/server/static/style.css`, reload without rebuilding,
   see the change. Then rebuild without `-dev`, `mv internal/server/static /tmp/`, and
   confirm the page still styles correctly from the embedded copy. Move it back.

---

## Stage 9 — Retention, month-end, and `-prune`

**Goal:** the derived table and the prune path, with the archive provably untouched.

### `internal/store/prune.go`

```go
func (s *Store) Prune(ctx context.Context, budgetCacheDays int) (int64, error)
```

```sql
SELECT COALESCE(MIN(id), 0) FROM polls
WHERE ok = 1 AND started_at >= :cutoff_ts
```

Take that as `:cutoff_poll_id`. Then, guarded so the newest successful poll is never
touched:

```sql
DELETE FROM budget_samples  WHERE poll_id < :cutoff_poll_id
  AND poll_id <> (SELECT MAX(id) FROM polls WHERE ok = 1);
DELETE FROM summary_samples WHERE poll_id < :cutoff_poll_id
  AND poll_id <> (SELECT MAX(id) FROM polls WHERE ok = 1);
```

If `budgetCacheDays <= 0`, return `(0, nil)` without touching anything. There is **no**
`DELETE` statement anywhere in the repo naming `balance_samples`, `month_end_balances`,
`polls`, or `accounts`. Grep for it as part of the checkpoint.

### `RecordMonthEnd`

Called after each successful poll. Compute `prevMonth` as the `YYYY-MM` of the month
before "now in `cfg.Location`". If `month_end_balances` already has rows for `prevMonth`,
return. Otherwise, for each account, take the last `balance_samples` row whose poll
`started_at` falls inside that previous month, and upsert:

```sql
INSERT INTO month_end_balances (month, account_id, balance, balance_in_base, exchange_rate, recorded_at)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(month, account_id) DO UPDATE SET
  balance = excluded.balance,
  balance_in_base = excluded.balance_in_base,
  exchange_rate = excluded.exchange_rate,
  recorded_at = excluded.recorded_at
```

If there are no samples from the previous month (the service wasn't running), write
nothing — a missing month is honest; a fabricated one is not.

### `-prune` subcommand

`./psdash -config ./config.yaml -prune` loads config, opens the store, runs `Prune` with
`cfg.Retention.BudgetCacheDays`, prints `pruned N rows`, exits 0. No background timer for
this, ever.

### Tests

`TestPruneLeavesArchiveIntact`: insert 5 successful polls with balance and budget rows,
backdate the first three via a direct `UPDATE polls SET started_at = ...` in the test,
prune with a 1-day window, then assert `COUNT(*) FROM balance_samples` is **unchanged**
and `COUNT(*) FROM budget_samples` has dropped.

`TestPruneNeverDeletesLatest`: prune with `budget_cache_days = 0` days' worth of history
where every poll is old → the newest poll's budget rows survive.

`TestRecordMonthEndIdempotent`: run it twice, row count identical.

### Checkpoint 9

```bash
go test ./internal/store/ -run 'TestPrune|TestRecordMonthEnd' -v
sqlite3 ./data/psdash.db "SELECT COUNT(*) FROM balance_samples;"
./psdash -config ./config.yaml -prune
sqlite3 ./data/psdash.db "SELECT COUNT(*) FROM balance_samples;"
grep -rn "DELETE FROM" internal/ | grep -v "budget_samples\|summary_samples"; echo "EXIT=$?"
```

Expected: tests pass; the two `balance_samples` counts are **identical**; the final grep
prints only `EXIT=1`.

---

## Stage 10 — Delta source: transactions vs. balance-diff

**Goal:** give every account a second way to compute MTD/YTD — a diff against our own
stored balance history — and let the user pick per account which one the dashboard
shows. This is what fixes accounts PocketSmith doesn't drive by transactions
(investment, retirement, manually-valued accounts), which otherwise always read
`0.00`/blank forever, no matter how long the service runs. It applies to every account,
not just the ones that need it — a checking account can be switched to balance-diff too,
the choice is purely a display preference.

**Depends on Stage 9.** The reference points for a diff are `month_end_balances` rows,
so this stage produces real balance-diff numbers only once `RecordMonthEnd` has actually
written a row for an account — i.e. after the service has been polling across at least
one month boundary for it. Before that, the balance-diff figures are honestly `NULL`
(same principle Stage 9 already established for month-end derivation: a missing month is
honest, a fabricated one is not). The transaction-counting numbers (`mtd_delta`/
`ytd_delta` from Stage 8's revision) are unaffected and remain available immediately —
that's still the better choice for accounts that *are* transaction-backed, since it
isolates cashflow (deposits/withdrawals/interest) from balance-diff's "everything that
changed the number," which for an investment account also includes market movement.

### `internal/store/migrations/0004_delta_source.sql`

```sql
ALTER TABLE account_prefs ADD COLUMN delta_source TEXT NOT NULL DEFAULT 'transactions';
ALTER TABLE balance_samples ADD COLUMN mtd_delta_balance INTEGER;
ALTER TABLE balance_samples ADD COLUMN ytd_delta_balance INTEGER;
```

`delta_source` is `'transactions'` or `'balances'`. `mtd_delta_balance`/
`ytd_delta_balance` live in `balance_samples` (the archive) right alongside `mtd_delta`/
`ytd_delta` — same table, same nullability rules, computed once per poll and frozen, not
recomputed at render time.

### `store.PollResult` (`internal/store/store.go`)

Two new fields, computed by the **poller** (which already knows `cfg.Location`), not by
the store — the store stays timezone-ignorant:

```go
PrevMonth      string // YYYY-MM, the calendar month before "now" in cfg.Location
YearStartMonth string // YYYY-MM, December of the previous year
```

`poller.fetch` sets these the same way it already derives `monthStart`/`yearStart` for
the transactions call — pure `time.Date` arithmetic, no new API call, no new endpoint.

### `store.BalanceRow` / `store.AccountBalance`

Both gain `MTDDeltaBalance sql.NullInt64` and `YTDDeltaBalance sql.NullInt64`, mirroring
`MTDDelta`/`YTDDelta` exactly.

### `internal/store/write.go`

Inside `RecordPoll`'s existing single transaction, for each balance row, before the
`INSERT INTO balance_samples`, look up the two reference closing balances:

```sql
SELECT balance FROM month_end_balances WHERE account_id = ? AND month = ?
```

— once for `r.PrevMonth`, once for `r.YearStartMonth`. If a row exists,
`mtd_delta_balance` / `ytd_delta_balance` = `b.Balance - reference`; if not, `NULL`. Add
both columns to the existing `INSERT INTO balance_samples (...)` list. This is a read
against our own DB from inside the write transaction — still confined to
`internal/store`, and it's exactly why this stage needs Stage 9's `month_end_balances`
to already be populated.

### `internal/store/read.go`

`readAccountBalances`'s query gains `bs.mtd_delta_balance, bs.ytd_delta_balance,
COALESCE(ap.delta_source, 'transactions')` (the `ap` join already exists from Stage 8).
`AccountBalance` gains the two `sql.NullInt64` fields plus `DeltaSource string`.

### `internal/store/prefs.go`

```go
func (s *Store) SetAccountDeltaSource(ctx context.Context, accountID int64, source string) error
```

Same upsert shape as `SetAccountHidden`/`SetAccountGoal`. The store does not validate
`source` — that's a boundary concern, enforced in the HTTP handler.

### `internal/view/view.go`

`AccountRow` gains `DeltaSource string` (so the template knows which mode is active and
can render the toggle correctly). In `Build()`, `MonthDelta`/`YearDelta` — and the header
`SavingsDelta`/`SavingsYearDelta` sums — read from `MTDDelta`/`YTDDelta` when
`ab.DeltaSource == "transactions"` (the default), or `MTDDeltaBalance`/`YTDDeltaBalance`
when `"balances"`. Whichever value backs a given account's row is also what feeds the
header sum for that account specifically — the header must never silently mix sources
across accounts.

Open question for whoever implements this: today, a `NULL`/invalid delta renders as
`0.00` (`Build` defaults to `money.New(0, ab.Currency)` before checking `.Valid`) — that
already slightly understates "we have no data" as "no change," and gets more visible
once balance-diff accounts routinely have `NULL` until their first month boundary.
Decide then whether `AccountRow` needs an explicit `HasMonthDelta`/`HasYearDelta` bool so
the template can render "—" instead of a misleading `0.00`.

### `internal/server/server.go`

New route: `POST /accounts/{id}/delta-source`, form field `source`. Validate it's
`"transactions"` or `"balances"` (400 otherwise), call `store.SetAccountDeltaSource`,
303 back to `/` — same plain-form-POST pattern as hide/show/goal.

### `internal/server/templates/index.html`

Each visible account card gets a small source toggle (match the existing goal-form
style — a tiny form, no JS required) posting to `/accounts/{id}/delta-source`.

### Tests

- `TestRecordPollComputesBalanceDiffDeltas`: seed `month_end_balances` for an account at
  both reference months, record a poll, assert `MTDDeltaBalance`/`YTDDeltaBalance` on the
  resulting `AccountBalance` equal `balance - reference`.
- `TestRecordPollBalanceDiffNullWithoutReference`: no `month_end_balances` rows exist for
  an account → both come back `Valid == false`, not `0`.
- `TestBuildUsesSelectedDeltaSource`: two accounts, one `delta_source = "transactions"`,
  one `"balances"`, with different values for each source → `AccountRow.MonthDelta`/
  `YearDelta` (and the header sums) reflect each account's own choice, not a global one.
- `TestHandleSetDeltaSource`: `POST /accounts/{id}/delta-source` with `source=balances`
  persists and is reflected on the next render; an invalid `source` value 400s.

### Checkpoint 10

```bash
go test ./internal/store/ -run TestRecordPollComputesBalanceDiff -v
go test ./internal/view/ -run TestBuildUsesSelectedDeltaSource -v
go test ./internal/server/ -run TestHandleSetDeltaSource -v
```

Expected: all `PASS`. Then, by hand, against the real account: switch an investment or
retirement account (one that's read `0.00` MTD/YTD since Stage 8) to `balances`. If
`month_end_balances` doesn't have a row for it yet, either wait for a real month
boundary or seed one by hand for a quick check:

```bash
sqlite3 ./data/psdash.db "INSERT INTO month_end_balances (month, account_id, balance, balance_in_base, exchange_rate, recorded_at) VALUES ('2026-07', <account_id>, <july-closing-balance-minor>, <same>, 1.0, datetime('now'));"
```

then trigger a refresh and confirm the account now shows a real, non-zero MTD instead of
`0.00`.

---

**Three UI changes added after Stage 10, before Acceptance** (all already implemented,
tested, and documented in `SPEC.md` — read those sections for the real design; this is
just a pointer):

1. **Account settings moved behind a flip card.** The upper-right "Hide" link is gone.
   Each visible account card now has a gear icon (`internal/server/templates/index.html`)
   that flips the card via a pure-CSS checkbox+label trick (`internal/server/static/
   style.css`'s `.flip-toggle`/`.account-card-inner` rules) — no JS involved, so it keeps
   working with JS disabled. The back face holds Hide, the goal form, and the
   delta-source toggle; the front face is glance-only (balance, MTD/YTD, goal bar).
2. **Income budget rows always render green.** `internal/view/view.go`'s `Build` now
   forces `BudgetRow.Status = "income"` for every `Kind == "income"` row regardless of
   `PctUsed`, since exceeding an income forecast is good news, not something to flag red
   like an over-budget expense. New `tr.status-income` CSS rule paints the bar
   `var(--positive)`.
3. **Drag-and-drop account reordering.** `account_prefs` gained a nullable `sort_order`
   column (migration `0005_sort_order.sql`; NULL = never manually reordered, sorts last
   by account id). `internal/store/read.go`'s
   `readAccountBalances` orders by it; `internal/store/prefs.go` gained
   `SetAccountOrder(ctx, orderedIDs []int64)`, a batch upsert in one transaction. New
   route `POST /accounts/reorder` (`internal/server/server.go`) takes a comma-separated
   `order` of account IDs and 204s. This is the one piece of UI in the whole app with no
   plain-HTML fallback — there's no non-JS way to drag-reorder — so it's the third
   documented behavior in `internal/server/static/app.js` (native HTML5 drag-and-drop,
   no library). Without JS, cards simply render in whatever order was last saved; every
   other control on the page is unaffected.

---

## Stage 11 — Acceptance pass

No new features. Walk `SPEC.md` §Acceptance checks in order and record the result of each.

```bash
gofmt -l .
go vet ./...
go test ./...
grep -rn "MethodPost\|MethodPut\|MethodDelete\|MethodPatch" internal/pocketsmith/
grep -rn "^\s*//" internal/ cmd/ --include="*.go" | grep -v "_test.go" | grep -v "go:embed"
```

Expected: first three silent/`PASS`; the two greps print nothing (the second is the
no-comments check — `//go:embed` directives are the only permitted exception, along with
the `-- ` notes inside `.sql` files).

Then, by hand:

1. **Cold start, no DB:** `rm -f data/psdash.db*`, start, hit `/` immediately → "waiting
   for first sync", HTTP 200. Within one poll, a full dashboard.
2. **Cold start, no network:** with an existing DB, turn off wifi, restart → last good
   data plus the stale banner; `/healthz` shows the failure.
3. **Bad key:** point `key_file` at a file containing `not-a-real-key`, start, then
   `sqlite3 data/psdash.db "SELECT ok, error FROM polls ORDER BY id DESC LIMIT 3;"` →
   `ok = 0`, a clear message, and the real key nowhere. Also
   `grep -r "$(cat secrets/pocketsmith_key)" data/ *.log 2>/dev/null` → no match.
4. **Two polls retained:** trigger a manual refresh after the startup poll, then
   `SELECT COUNT(DISTINCT poll_id) FROM balance_samples;` → `2`.
5. **Exchange rate:** `SELECT account_id, exchange_rate FROM balance_samples WHERE poll_id
   = (SELECT MAX(id) FROM polls WHERE ok=1);` → every row populated, `1.0` for
   base-currency accounts.
6. **Kill mid-poll:** `kill -9` the process during a poll, restart → the DB opens and the
   last complete poll renders.
7. **No source tree:** `cp psdash /tmp/ && cd /tmp && ./psdash -config <abs path>` → runs
   with no repo present.

Write the results into `ACCEPTANCE.md` as a checklist with the actual command output for
anything that failed.

---

## Stage summary

| Stage | Deliverable | Checkpoint is met when |
|---|---|---|
| 0 | Module scaffold | `go build ./...` prints `SCAFFOLD-OK` |
| 1 | `internal/money` | 9 table tests pass |
| 2 | `internal/config` | 7 tests pass incl. key-leak test |
| 3 | Store open + migrations | 10 tables exist, `journal_mode = wal` |
| 4 | Store write + read | 5 tests incl. failed-poll isolation |
| 5 | Read-only client + real fixtures | `-probe me` returns real JSON; no write methods |
| 6 | Transform | 7 tests; all magnitudes positive over the real fixture |
| 7 | Poller | 4 tests incl. no-key-in-error |
| 8 | View + server + templates | Dashboard renders; works with JS off |
| 9 | Prune + month-end | `balance_samples` count unchanged across `-prune` |
| 10 | Delta source (transactions vs. balance-diff) | Balance-diff test trio passes; a seeded investment account shows a real MTD |
| 11 | Acceptance | `ACCEPTANCE.md` complete |

**Reminder for every stage: do not add code comments.**
