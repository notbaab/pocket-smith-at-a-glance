# PocketSmith At A Glance — Implementation Spec

## Purpose

A read-only web dashboard showing a snapshot of savings and budget progress from a
shared PocketSmith account. Two viewers, both trusted, one of whom is non-technical.
Primarily viewed on a desktop browser on the home LAN.

**This starts small. It does not have to stay small.** v1 is a single page over a
single poller, but the storage layer is built as an append-only history from day one
so that trends, charts, and comparisons are additive later rather than a rewrite.

What *is* permanent: the read-only constraint against PocketSmith, and the rule that
a page render never touches the network.

---

## Stack

- **Go 1.26**, single static binary, `net/http` + `html/template` from stdlib.
- **SQLite** via `modernc.org/sqlite` — pure Go, no cgo, so the binary stays static
  and cross-compilable. Database access is plain `database/sql`. No ORM, no query
  builder.
- **Assets embedded** with the stdlib `embed` package: templates, CSS, JS, and SQL
  migrations all compile into the binary. No external asset directory at runtime, no
  third-party embedding tool.
- **No JS framework.** `app.js` is a few dozen lines of vanilla JS.
- **Deployment:** run the binary directly; `README.md` covers a Linux server, with the
  systemd units and backup script in `deploy/`. Containerisation is a follow-on, not a v1
  requirement — but don't do anything that would make it awkward (no absolute path
  assumptions outside config, no reliance on the working directory).

Dependency budget: `modernc.org/sqlite` and `gopkg.in/yaml.v3`. Anything else needs
justification in the PR that adds it.

---

## PocketSmith API

Base URL: `https://api.pocketsmith.com/v2`

Auth: send the developer key in the `X-Developer-Key` header on every request.
The key grants **full read/write access to the entire account** — see Guardrails.

Docs: https://developers.pocketsmith.com/docs/introduction
OpenAPI: https://github.com/pocketsmith/api

### Endpoints used

| Call | Purpose | Frequency |
|---|---|---|
| `GET /me` | Resolve `user_id`, base currency | Startup only |
| `GET /users/{uid}/accounts` | Account list + balances | Every poll |
| `GET /users/{uid}/budget?roll_up=1` | Per-category budget analysis | Every poll, unless `budgets.hide` |
| `GET /users/{uid}/budget_summary` | Overall income vs expense header | Every poll, unless `budgets.hide` |
| `GET /accounts/{aid}/transactions?start_date=&end_date=&updated_since=` | Month-to-date and year-to-date delta, per account. `updated_since` on a normal poll; the full window on the first sync; a 10-row page for its `Total` header as a count check | Every poll, transaction-delta accounts only |
| `GET /users/{uid}/trend_analysis` | Historical budget actuals vs forecast | Not in v1 — see Storage |

There is no `/me/accounts` alias — every collection endpoint is path-scoped to a
user ID, which is why `GET /me` is needed. The ID does no authorization work; the key
already pins us to one account.

### User ID resolution

1. On startup, read `user_id` from the `meta` table. If present, use it and proceed.
2. Otherwise call `GET /me`, read `id`, and write it to `meta` in the same transaction
   as the first successful poll.
3. If `GET /me` fails and no cached ID exists, log clearly and retry with backoff.
   **Do not exit** — the service should come up and serve a "not yet initialised"
   page so a transient PocketSmith outage doesn't wedge the process.

The ID never changes. Refresh it only if a request 401s.

### Known gotchas

- **Amounts are signed.** Expense `actual_amount` and `forecast_amount` are both
  negative. Normalise to positive magnitudes exactly once, in the transform layer
  between API response and the database. Nothing downstream of the store ever sees a
  negative expense.
- **Budget periods vary per category.** PocketSmith attempts event-period analysis and
  silently falls back to a time-period alternative when the category's budget events
  don't form a clean sequence. Do not assume monthly. Store and render each row's own
  `start_date`–`end_date`.
- **Current period selection.** Within a package's `expense.periods[]`, select the
  entry where `current == true`. Handle the case where no period is current (skip the
  row — do not fall back to the last period).
- **Income vs expense.** A budget analysis package may have `income`, `expense`, or
  both non-null. Handle nulls; don't assume `expense` exists. This is why
  `budget_samples` has a `kind` column rather than assuming one row per category.
- **Currency.** Sum `current_balance_in_base_currency` for totals. Never sum raw
  `current_balance` across accounts — they may differ in currency. Store both; display
  the raw balance with its own currency code on per-account rows.
- **Pagination.** List endpoints paginate via `Link` headers. Savings accounts have few
  monthly transactions, but a busy card has over a thousand a year. Follow
  `Link: rel="next"`, and request transactions at the API's maximum `per_page` (1000;
  the default is 30). A page cap (20) stops a runaway listing from hanging the poller;
  reaching it with pages left **fails the poll**, because a truncated list would
  silently produce wrong deltas.
- **Rate limits.** Not documented as strict, but the poller is the only caller and runs
  at most a few times a day. Manual refresh must be throttled.
- **`current_balance_exchange_rate` is returned by the account object.** Store it. It is
  the rate at fetch time and the API exposes no historical rates, so it is the only way
  to price a past balance correctly later.

### What the API can and cannot reconstruct

This determines what has to be stored versus what can be re-fetched on demand.

**Reconstructible, so do not treat stored copies as the source of truth:**

- *Budget actuals over time.* `GET /users/{uid}/trend_analysis` takes `start_date`,
  `end_date`, `period` (`weeks|months|years|event`), `interval`, and `categories`, and
  returns per-period actual vs forecast across the range. Strictly better than
  reassembling stored samples — arbitrary ranges and granularity, computed server-side.
- *Balance history for transaction-backed accounts.* Transaction accounts expose
  `starting_balance` and `starting_balance_date`, and transactions are date-queryable,
  so balance at date T is derivable.

**Not reconstructible at any price, so it must be captured at poll time:**

- *Base-currency history.* `current_balance_in_base_currency` uses the rate at fetch
  time and there are no historical FX rates in the API. Without a stored per-sample
  rate, every past point reprices at today's rate and genuine saving becomes
  indistinguishable from currency drift.
- *What the numbers were.* Transactions get recategorised, merged, and edited;
  budgets get adjusted. `trend_analysis` recomputes forecasts from *current* config, so
  a past period queried later is not what was actually displayed then.
- *Accounts not driven by transactions.* A manually maintained balance has no derivable
  history whatsoever.

---

## Configuration

YAML file, path via `-config` flag (default `./config.yaml`).

```yaml
listen: "127.0.0.1:8080"           # or an explicit LAN IP; never 0.0.0.0
key_file: "./secrets/pocketsmith_key"
db_path: "./data/psdash.db"
refresh: "12h"
timezone: "Pacific/Auckland"       # for month boundaries; validated at startup

budgets:
  hide: false                      # true omits the budget sections and stops fetching them
  hide_categories: []              # optional category IDs to omit from display
  hide_zero_forecast: true         # skip categories with no budget set
  hide_transfers: true

cards:                             # credit cards to estimate statements for
  - name: "Everyday Card"          # exactly as the individual account is named in PocketSmith
    closing_day: 3                 # last day covered by each statement
    due_day: 1                     # day the payment is taken
    from_expenses: true            # paid from the account under expenses:
  - name: "Card Not In PocketSmith"
    due_day: 31
    manual: true                   # you type each statement on the dashboard

expenses:                          # shows whether this account covers what's coming
  account: "Expenses"              # exactly as the individual account is named in PocketSmith
  bills:
    - {name: "Daycare", amount: 2000.00, day: 27}

retention:
  budget_cache_days: 90            # render-cache tables only; 0 disables pruning.
                                   # balance_samples is never pruned.
```

- The key is read from `key_file` at startup, not from an env var, so it never appears
  in the process environment or a `ps` listing.
- Relative paths resolve against the config file's directory, not the working
  directory. Create `db_path`'s parent directory if missing.
- Fail fast with a clear message on: unreadable key file, unparseable config, invalid
  timezone, invalid `refresh` duration, invalid `cards` or `expenses` entries, `listen`
  of `0.0.0.0` without the override flag.
- Config is read once at startup. Changing it requires a restart. No hot reload.
- **The account list is not configured.** Every account PocketSmith returns is
  discovered automatically on each poll. Which ones show on the dashboard, their
  savings goals, their MTD/YTD delta source, and their display order are all
  UI-editable and stored in `account_prefs` (see Schema) — visible by default, ordered
  by account id until dragged into a different order, changes take effect immediately
  with no restart.

---

## Storage

SQLite, opened with:

```
PRAGMA journal_mode = WAL;
PRAGMA busy_timeout = 5000;
PRAGMA foreign_keys = ON;
PRAGMA synchronous = NORMAL;
```

WAL matters here: readers (HTTP handlers) never block on the writer (the poller), so
there is no application-level mutex around the snapshot at all. Set
`db.SetMaxOpenConns` to a small number and use a single writer path.

### Conventions

- **Money is stored as `INTEGER` in the currency's minor unit** (cents). Floats are
  converted exactly once, at the API-response boundary, and never again. A small
  `currencyExponent(code) int` helper returns 2 by default and 0 for the zero-decimal
  currencies (JPY, KRW, VND, CLP, ISK, …). Rendering converts back at the template
  edge.
- **Timestamps are `TEXT`, RFC3339, always UTC** (`2026-08-16T04:12:00Z`). Calendar
  dates that have no meaningful time — budget period bounds, balance dates — are
  `TEXT` as `YYYY-MM-DD`. Never mix the two in one column. Convert to the configured
  timezone only when rendering.
- **Booleans are `INTEGER` 0/1.**
- Every write for one poll cycle happens inside **one transaction**. A poll is
  atomically all-there or absent.

### Two classes of table

The sample tables are not the same kind of thing and must not be treated alike:

- **`balance_samples` is the archive.** It records something the API cannot give back.
  Retained indefinitely. Losing a row loses information permanently.
- **`budget_samples` and `summary_samples` are a render cache.** They exist so a page
  load never touches the network, not to be authoritative history. `trend_analysis` is
  the source of truth for budget history. Pruned at the retention window; losing a row
  costs nothing.
- **`transactions` is a sync cache.** It mirrors upstream state so a poll fetches only
  what changed. Not pruned at the retention window, but safe to lose: dropping it (or
  `transaction_sync`) just makes the next poll rebuild the window from the API. Unlike
  the other two it is written during the fetch phase, in its own transaction, so a poll
  that fails later does not throw away the sync work it already did.

When budget charts arrive, they call `trend_analysis` on a slow cycle and cache the
result. They must not be built by stitching `budget_samples` together.

### Schema

```sql
CREATE TABLE meta (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);
-- keys: user_id, base_currency

CREATE TABLE polls (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    started_at  TEXT NOT NULL,
    finished_at TEXT NOT NULL,
    ok          INTEGER NOT NULL,
    error       TEXT,               -- NULL when ok = 1; never contains the API key
    trigger     TEXT NOT NULL       -- 'startup' | 'ticker' | 'manual'
);
CREATE INDEX polls_ok_id ON polls (ok, id DESC);

CREATE TABLE accounts (
    id         INTEGER PRIMARY KEY,   -- PocketSmith account ID
    title      TEXT NOT NULL,         -- API title; config label overrides at render
    type       TEXT,
    currency   TEXT NOT NULL,
    first_seen TEXT NOT NULL,
    last_seen  TEXT NOT NULL
);

-- ARCHIVE. Never pruned. Records what the API cannot reproduce.
CREATE TABLE balance_samples (
    poll_id          INTEGER NOT NULL REFERENCES polls(id),
    account_id       INTEGER NOT NULL REFERENCES accounts(id),
    balance          INTEGER NOT NULL,  -- minor units, account currency
    balance_in_base  INTEGER NOT NULL,  -- minor units, base currency
    exchange_rate    REAL NOT NULL,     -- current_balance_exchange_rate at fetch time; 1.0 for base-currency accounts
    balance_date     TEXT NOT NULL,     -- YYYY-MM-DD, from current_balance_date
    mtd_delta        INTEGER,           -- minor units, account currency; NULL if no transaction data
    ytd_delta        INTEGER,           -- minor units, account currency; NULL if no transaction data
    mtd_delta_balance INTEGER,          -- minor units, account currency; diff against month_end_balances; NULL until available
    ytd_delta_balance INTEGER,          -- minor units, account currency; diff against month_end_balances; NULL until available
    PRIMARY KEY (poll_id, account_id)
);
CREATE INDEX balance_samples_account ON balance_samples (account_id, poll_id DESC);

CREATE TABLE categories (
    id          INTEGER PRIMARY KEY,   -- PocketSmith category ID
    title       TEXT NOT NULL,
    is_transfer INTEGER NOT NULL DEFAULT 0,
    first_seen  TEXT NOT NULL,
    last_seen   TEXT NOT NULL
);

-- RENDER CACHE. Pruned at the retention window. trend_analysis is the real history.
CREATE TABLE budget_samples (
    poll_id      INTEGER NOT NULL REFERENCES polls(id) ON DELETE CASCADE,
    category_id  INTEGER NOT NULL REFERENCES categories(id),
    kind         TEXT NOT NULL,        -- 'income' | 'expense'
    actual       INTEGER NOT NULL,     -- minor units, base currency, POSITIVE magnitude
    forecast     INTEGER NOT NULL,     -- minor units, base currency, POSITIVE magnitude
    period_start TEXT NOT NULL,        -- YYYY-MM-DD
    period_end   TEXT NOT NULL,
    PRIMARY KEY (poll_id, category_id, kind)
);
CREATE INDEX budget_samples_category ON budget_samples (category_id, poll_id DESC);

-- RENDER CACHE. Pruned at the retention window.
CREATE TABLE summary_samples (
    poll_id          INTEGER PRIMARY KEY REFERENCES polls(id) ON DELETE CASCADE,
    income_actual    INTEGER NOT NULL,
    income_forecast  INTEGER NOT NULL,
    expense_actual   INTEGER NOT NULL,  -- positive magnitude
    expense_forecast INTEGER NOT NULL,  -- positive magnitude
    period_start     TEXT NOT NULL,
    period_end       TEXT NOT NULL
);

-- PocketSmith groups several real accounts (each credit card, each checking account)
-- under one account. These are the members.
CREATE TABLE transaction_accounts (
    id         INTEGER PRIMARY KEY,   -- PocketSmith transaction account ID
    account_id INTEGER NOT NULL REFERENCES accounts(id),
    name       TEXT NOT NULL,
    type       TEXT,
    currency   TEXT NOT NULL,
    first_seen TEXT NOT NULL,
    last_seen  TEXT NOT NULL
);

-- ARCHIVE. Never pruned.
CREATE TABLE transaction_account_balances (
    poll_id                INTEGER NOT NULL REFERENCES polls(id),
    transaction_account_id INTEGER NOT NULL REFERENCES transaction_accounts(id),
    balance                INTEGER NOT NULL,  -- minor units, transaction account currency
    balance_date           TEXT NOT NULL,     -- YYYY-MM-DD
    PRIMARY KEY (poll_id, transaction_account_id)
);

-- User input. Statement amounts typed on the dashboard.
CREATE TABLE statement_amounts (
    card       TEXT NOT NULL,         -- card name from the config
    due_on     TEXT NOT NULL,         -- YYYY-MM-DD
    amount     INTEGER NOT NULL,      -- minor units, positive magnitude
    updated_at TEXT NOT NULL,
    PRIMARY KEY (card, due_on)
);

-- UI state, not observed data. hidden/goal/sort_order are user intent set from the dashboard.
CREATE TABLE account_prefs (
    account_id   INTEGER PRIMARY KEY REFERENCES accounts(id),
    hidden       INTEGER NOT NULL DEFAULT 0,
    goal         INTEGER,                              -- minor units, account currency; NULL = no goal
    delta_source TEXT NOT NULL DEFAULT 'transactions',  -- 'transactions' | 'balances'
    sort_order   INTEGER,                              -- display position among visible accounts; NULL = never reordered, sorts after explicit values by account id
    updated_at   TEXT NOT NULL
);

-- ARCHIVE. Never pruned.
CREATE TABLE month_end_balances (
    month      TEXT NOT NULL,          -- 'YYYY-MM', in the configured timezone
    account_id INTEGER NOT NULL REFERENCES accounts(id),
    balance         INTEGER NOT NULL,
    balance_in_base INTEGER NOT NULL,
    exchange_rate   REAL NOT NULL,
    recorded_at     TEXT NOT NULL,
    PRIMARY KEY (month, account_id)
);

-- SYNC CACHE. Mirrors upstream so a poll fetches only what changed.
-- No FK to accounts(id): written during the fetch phase, before the cycle write
-- upserts accounts.
CREATE TABLE transactions (
    id         INTEGER PRIMARY KEY,  -- PocketSmith transaction ID; upsert key
    account_id INTEGER NOT NULL,
    date       TEXT NOT NULL,        -- YYYY-MM-DD
    amount     INTEGER NOT NULL,     -- minor units, account currency
    updated_at TEXT NOT NULL,        -- ISO 8601 from the API; source of the watermark
    transaction_account_id INTEGER   -- the card or bank account within account_id
);
CREATE INDEX transactions_account_date ON transactions (account_id, date);
CREATE INDEX transactions_transaction_account_date ON transactions (transaction_account_id, date);

CREATE TABLE transaction_sync (
    account_id   INTEGER PRIMARY KEY,
    window_start TEXT NOT NULL,  -- start_date of the cached window
    window_end   TEXT NOT NULL,
    watermark    TEXT NOT NULL,  -- max updated_at seen; sent as updated_since
    full_sync_at TEXT NOT NULL   -- RFC3339; last full rebuild of the window
);
```

### Reading the current state

There is no "current" table. The current state is:

```sql
SELECT MAX(id) FROM polls WHERE ok = 1
```

…and then everything joined against that `poll_id`. Wrap this in one `latestPollID()`
helper used by every read query, and take the reads for a single page render inside a
**single read transaction** so they can't straddle a poll boundary.

If `latestPollID()` returns no row, the app has never successfully polled — render the
"waiting for first sync" page.

### Month-end history

`month_end_balances` is derived, not a separate fetch. On the first successful poll of
a new month (in the configured timezone), write a row per account capturing the last
observed balance of the *previous* month. Upsert on `(month, account_id)` so a
re-derivation is idempotent. This table is **never pruned**.

### Retention

Retention applies **only to the render-cache tables**. If
`retention.budget_cache_days > 0`, a prune runs after each successful poll — usually a
no-op, so it's cheap:

```sql
DELETE FROM budget_samples  WHERE poll_id < :cutoff_poll_id;
DELETE FROM summary_samples WHERE poll_id < :cutoff_poll_id;
```

where `:cutoff_poll_id` is the oldest successful poll within the window. Never delete
rows belonging to the most recent successful poll, regardless of age — that's the one
being rendered.

Exempt from pruning, permanently:

- `balance_samples` — the archive. Deleting a row destroys information the API cannot
  return. At 12-hour polling this is a few KB a day at most; there is no size
  argument for pruning it.
- `polls` — never deleted, because `balance_samples` joins to it for timestamps. One
  row per poll is under a thousand rows a year, which is nothing. This is also why
  `balance_samples` does **not** declare `ON DELETE CASCADE` while the cache tables do:
  a cascade reaching the archive would be a silent data-loss bug.
- `month_end_balances`, `transaction_account_balances`, `accounts`,
  `transaction_accounts`, `categories`.

A `-prune` subcommand should exist for running this manually; do not add a background
timer for it.

### Migrations

Plain numbered SQL files, embedded and applied in order at startup:

```
internal/store/migrations/0001_init.sql
internal/store/migrations/0002_....sql
```

Track applied versions in a `schema_migrations(version INTEGER PRIMARY KEY, applied_at TEXT)`
table. Each file runs in its own transaction. Migrations are forward-only; there are no
down migrations. Roughly 40 lines of Go — do not add a migration library.

---

## Poller

- Runs once on startup, then `refresh` after each successful poll, or one hour after a
  failed one (`failedPollRetryInterval`; never longer than `refresh`).
- Fetches everything for one cycle into memory first, then writes the whole cycle in a
  single transaction. A partial failure (e.g. the transactions fetch fails for one
  account) **discards the entire cycle** — write a `polls` row with `ok = 0` and the
  error, and write nothing else. Readers keep seeing the last good poll. There is
  never a state where the total and the per-account rows disagree.
- Per-attempt timeout 30s; whole-cycle timeout 5m, via `context`. Each request is
  retried up to 3 times with exponential backoff (1s, 2s) on network errors,
  per-attempt timeouts, `429`, and `5xx`; a `Retry-After` header of 30s or less is
  honoured in place of the backoff. Other `4xx` responses fail immediately, and a
  cancelled or expired cycle context stops the retries.
- On failure: log, record the failed poll row, continue. Never exit.
- Consecutive failure count is derived from the `polls` table, not held in memory.

### Month-to-date and year-to-date delta

Transactions are cached locally in the `transactions` table and both deltas are summed
from it in SQL: `ytd_delta` over the window from the first of the current year (in the
configured timezone) through today, `mtd_delta` over the same window narrowed to the
first of the current month. This is correct from the first run, unlike diffing stored
balances — and it stays correct if the service is down for a week.

**The cached window** is wider than the deltas need. It starts on January 1st or on the
first of the month six months back (`transactionLookbackMonths`), whichever is earlier,
so that late-posting or edited transactions from recent months are still picked up after
a new year starts. The deltas are always summed from their own start dates, never from
the window's.

**Syncing the cache.** Refetching the year on every poll is what made polls slow enough
to time out, so a poll normally fetches only the delta:

- The first sync for an account (and every rebuild) fetches the whole window and calls
  `ReplaceTransactionWindow`, which deletes the cached rows in `[start, end]` and
  reinserts what the API returned.
- Later polls send `updated_since=<watermark>`, where the watermark is the highest
  `updated_at` cached for that account. This is the only filter that catches *backdated*
  transactions — a bank feed importing a transaction dated last week — because it keys
  on when the record changed, not on the transaction date.
- Returned rows are upserted **by transaction ID**. This is what makes an edit (a pending
  transaction posting at a different amount) replace the old amount rather than add to
  it. A cached running total could not do this, which is why the cache stores rows and
  not a sum.
- There is no scheduled rebuild. One happens only when an account has no watermark (its
  first sync, or no transactions at all), when the window has to start earlier than the
  cached one, or when the count check below fails. The window start only moves later as
  time passes, so none of these happen to an account with transactions in normal running.
- `updated_since` never reports deletions, so after each incremental sync the cached row
  count for the window is compared with the API's `Total` header for the same dates. A
  mismatch logs a warning and rebuilds that account only. If the count is unavailable,
  the check is skipped for that poll rather than failing it.

`transaction_sync` holds one row per account: the cached window, the watermark, and when
the window was last rebuilt.

Accounts whose `delta_source` is `'balances'` are skipped entirely — their transactions
are never fetched, and their `mtd_delta`/`ytd_delta` stay NULL, because the dashboard
shows the balance-diff columns for them. Switching an account back to `'transactions'`
triggers a poll so the cache fills without waiting for the next tick.

Accounts PocketSmith doesn't drive by transactions (a manually-valued investment or
retirement account, for example) will legitimately show `0`/`NULL` here — there's
nothing to sum, and no PocketSmith endpoint exposes historical balances for such
accounts. `balance_samples` is the only place that history can come from, and only for
periods the service was actually running and polling.

**Balance-diff as a second, per-account source.** Every account's `balance_samples` also
carries `mtd_delta_balance`/`ytd_delta_balance` — the same MTD/YTD change, computed
instead by diffing the current balance against `month_end_balances` (the closing balance
of the prior month, and of December of the prior year). This works for *any* account,
including ones with no transactions, but only once `month_end_balances` has a row for it
— i.e. after the service has polled across a month boundary. `account_prefs.delta_source`
(`'transactions'` | `'balances'`) picks which one a given account's dashboard row (and
its share of the header total) is computed from; it defaults to `'transactions'`. The two
numbers can legitimately differ even for a transaction-backed account — transaction
summing isolates cashflow, balance-diff captures everything that moved the number,
market swings included — which is why this is a per-account choice, not an automatic
fallback used only when transactions are empty.

---

## HTTP surface

| Route | Behaviour |
|---|---|
| `GET /` | The dashboard, server-rendered from the latest successful poll |
| `POST /refresh` | Triggers a poll cycle; throttled to once per 60s; 303 back to `/` |
| `GET /healthz` | JSON: last poll time, age in seconds, ok/failed, consecutive failures, last error |
| `GET /assets/*` | Embedded CSS and JS |
| `GET /accounts/{id}/history` | HTML fragment: the full-size card with the account's whole balance history; 404 if there is no graph |
| `POST /accounts/{id}/hide` | Marks an account hidden; 303 back to `/` |
| `POST /accounts/{id}/show` | Restores a hidden account; 303 back to `/` |
| `POST /accounts/{id}/goal` | Sets (or clears, if `goal` is blank) an account's savings goal; 303 back to `/` |
| `POST /accounts/{id}/delta-source` | Sets whether an account's MTD/YTD comes from transactions or from a balance diff; 303 back to `/` |
| `POST /accounts/reorder` | Sets the display order of visible accounts from a comma-separated `order` list of account IDs (drag-and-drop, JS-driven); 204, no redirect |
| `POST /cards/statement` | Sets (or clears, if `amount` is blank) a card's statement for one due date; 303 back to `/` |

- Handlers query SQLite and render. They never call the PocketSmith API inline, under
  any condition, including the empty-database case. Page loads are always fast.
- `POST /refresh` enqueues to the poller and returns immediately — it does not wait for
  the cycle to finish. The throttle is server-side; do not rely on the button being
  disabled.
- If there is no successful poll yet, render a plain "waiting for first sync" page with
  HTTP 200 and the last error if there is one.
- Show a stale banner when the latest successful poll is older than `2 × refresh`.
  Still serve the data.
- `/healthz` returns 200 always; the JSON body carries the health. Nothing that scrapes
  it should page on a single failed poll.

### Assets and embedding

```go
//go:embed templates/*.html
var templateFS embed.FS

//go:embed static/*
var staticFS embed.FS
```

- Templates are parsed once at startup and stored on the server struct. A parse error
  is a startup failure, not a 500 at request time.
- Static files are served from the embedded FS at fingerprinted URLs computed at
  startup from a content hash: `/assets/style.a1b2c3d4.css`. Serve them with
  `Cache-Control: public, max-age=31536000, immutable`. A template func `{{asset
  "style.css"}}` emits the fingerprinted path.
- A `-dev` flag swaps both FSes for `os.DirFS` on the source directories and re-parses
  templates per request, so CSS and markup changes don't need a rebuild. `-dev` must
  not change any behaviour other than asset loading.

---

## Statement estimates

PocketSmith never sees card statements, so `internal/statement` works them out from the
cards listed in the config. `psdash -statements` prints them from the last poll without
touching the network, and the Expenses section on the dashboard uses them.

- **Estimate.** What was owed at the end of the closing day: the current balance with
  every transaction dated after it undone. This needs no balance from the day itself.
- **Closing day.** Statements close at the end of `closing_day`, clamped to the length of
  the month, so on the day itself the previous statement is still the current one.
- **Paid.** The largest credit within 5 days of the due date that covers at least half the
  estimate. Once found, it is the true statement amount and nothing is outstanding.
- **Correction.** A card's balance can disagree with its transactions by a fixed amount.
  If at least 3 of the current and last 6 statements missed the payment by the same
  amount, and that is the most common result, it is subtracted from every estimate.
- **Accuracy.** A charge dated on or before the closing day can be billed on the next
  statement, so estimates are sometimes off by whatever posted around that day.

---

## Expenses coverage

`internal/coverage` answers one question: can the account under `expenses:` pay for
everything coming up? It adds up the current statement of every `from_expenses` card and
the next occurrence of each bill, and subtracts that from the account's balance. Income
is not counted. Cards without `from_expenses` are listed but not counted.

- **Amounts.** A payment found on the card beats an amount typed on the dashboard, which
  beats the estimate. Typed amounts live in `statement_amounts`, keyed by card and due
  date, so each applies to one statement only. A `manual` card has no estimate, and the
  section says so when its amount is missing.
- **Withdrawals.** A card often shows a payment before it leaves the account. The amount
  stays counted until a matching withdrawal appears, or for 7 days after the due date,
  even if the next statement closes in between.
- **Bills.** A bill moves to its next month once a withdrawal within 10% of its amount
  appears from 5 days before to 7 days after its day.
- A problem such as a renamed account shows inside the section; the page still renders.

---

## View layer

`internal/view` converts store rows into render-ready structs. This is the only place
percentages, clamping, sort order, and currency formatting happen. Templates contain no
arithmetic.

```go
type Page struct {
    FetchedAt        time.Time      // in the configured timezone
    Stale            bool
    BaseCurrency     string
    SavingsTotal     Money           // sum over visible (non-hidden) accounts only
    SavingsDelta     Money           // month to date, base currency, visible accounts only
    SavingsYearDelta Money           // year to date, base currency, visible accounts only
    Savings          []AccountRow    // visible accounts
    Hidden           []AccountRow    // hidden accounts, for the "show hidden" disclosure
    Summary          SummaryRow
    ShowBudgets      bool            // false when budgets.hide is set
    Budgets          []BudgetRow
    LastError        string          // empty unless the most recent poll failed
}

type AccountRow struct {
    ID            int
    Label         string           // accounts.title; not configurable
    Balance       Money            // account currency
    MonthDelta    Money
    HasMonthDelta bool             // false when the selected delta source has no data yet; template renders "—"
    YearDelta     Money
    HasYearDelta  bool
    DeltaSource   string           // "transactions" | "balances"; account_prefs.delta_source
    BalanceDate   time.Time
    GoalTarget    Money            // zero value == no goal set (account_prefs.goal is NULL)
    GoalPct       float64          // raw, may exceed 100
    GoalBarPct    float64          // clamped 0..100 for the bar width
}

type BudgetRow struct {
    CategoryID  int
    Category    string
    Kind        string           // "income" | "expense"
    Actual      Money            // positive magnitude
    Forecast    Money
    Remaining   Money            // Forecast - Actual, may be negative
    PctUsed     float64
    BarPct      float64          // clamped
    Status      string           // "income" (always, for Kind == "income") | "ok" | "warn" | "over"
    PeriodStart time.Time
    PeriodEnd   time.Time
}
```

`Money` carries minor units plus a currency code and formats itself via a `String()`
method. Never pass a bare float to a template.

Budget sort order: over-budget rows first, then by `PctUsed` descending. Apply
`hide_categories`, `hide_zero_forecast`, and `hide_transfers` here, not in SQL — the
database keeps everything; display filters what's shown. Income rows never carry
`Status == "over"` — exceeding an income forecast is good news, not a problem, so income
bars always render in the positive color regardless of percent.

Account visibility works the same way: every polled account is split into `Savings` or
`Hidden` by `account_prefs.hidden` here in the view layer, not in SQL. Display order
within each group is not a view-layer concern — `internal/store`'s `readAccountBalances`
already returns rows ordered by `account_prefs.sort_order` (NULLs, meaning never
manually reordered, sort last by account id), and `Build` just preserves that order
while it splits and filters.

---

## Rendering

**Desktop-first.** Assume a wide browser window. Use the horizontal space: savings
accounts and budget summary side by side, budget categories in a wide table with room
for the period dates.

**Not optimised for mobile, but must be readable on it.** That means, concretely:
nothing overflows horizontally, text doesn't shrink below ~14px, and multi-column
regions collapse to a single column below roughly 800px via one `flex-wrap` or a
`grid-template-columns` media query. That is the entire mobile budget. No hamburger
menu, no touch-target tuning, no separate mobile layout, no testing matrix.

Page order:

1. **Header** — savings total in base currency, month-to-date and year-to-date delta
   with direction, "as of {time}", refresh button, stale banner when applicable.
2. **Savings accounts** — one row per visible account: label, balance, MTD and YTD
   delta, a "hide" action, and an editable goal. If a goal is set, a progress bar with
   `balance / goal` and the remaining amount. Then a balance history graph (below).
   Hidden accounts collapse into a "show
   hidden" disclosure with a "restore" action per account.
3. **Expenses coverage** — balance, needed, and left over, then each bill with its due
   date, amount, status, and a form to type the real statement. Hidden without an
   `expenses.account`.
4. **Budget summary** — income actual vs forecast, expense actual vs forecast, with the
   period dates.
5. **Budget categories** — name, spent vs budgeted, progress bar, period dates. Colour
   by status: normal under 80%, warning 80–100%, over above 100%. Never rely on colour
   alone — over-budget rows carry a text marker too.

Balance history graph, on each visible account card:
- Plots the last `balance_samples` row of each local day. The card shows at most the past
  year; its expand button flips it into a full-size card with the whole history. It
  is not rebuilt from transactions: market gains and losses never appear as transactions,
  so that would be wrong for investment accounts.
- Needs two days of balances; until then the card has no graph.
- Days more than 14 apart are joined by a dashed line, because nothing was recorded in
  between.
- The scale runs from the lowest to the highest balance shown, not from zero. Both are
  printed under the graph. Hovering, or the arrow keys, reads out a single day.
- The full-size card is fetched when opened, so the page does not grow with the archive.
  It closes with its button, Escape, or a click outside. With reduced motion set, it
  opens and closes without the flip.

Running version, in the lower right corner of every page: the short git hash Go stamps
into the build, marked when the build had uncommitted changes. The page itself is served
with `Cache-Control: no-cache`, so a reload always shows what is running.

Formatting:
- Currency shown with the account's own currency code, two decimals (or zero for
  zero-decimal currencies).
- Percentages rounded to whole numbers.
- Dates as short local dates, never raw ISO strings, in the page body. Machine-readable
  ISO belongs in a `datetime` attribute.

One embedded CSS file, system font stack, no webfonts. Respect
`prefers-color-scheme: dark`.

### app.js

Roughly this much, and no more in v1:

- Refresh button: `POST /refresh`, disable the button, show a spinner, reload after a
  short delay.
- Turn the "as of" timestamp into a live relative string ("4 minutes ago") from the
  `datetime` attribute, updating on an interval.
- Drag-and-drop reordering of visible account cards within `#savings-grid`, using the
  native HTML5 drag-and-drop API (no library). On `dragend`, POSTs the new
  `data-account-id` order to `POST /accounts/reorder` as
  `order=<comma-separated ids>`. This one has no plain-HTML fallback — there is no
  non-JS way to reorder — but its absence degrades gracefully: without JS the cards
  simply render in whatever order was last saved (or account ID order, if never
  reordered) and every other control on the page still works.

No build step, no bundler, no modules from a CDN. If `app.js` fails to load or JS is
off, the page still renders and the refresh button still works as a plain form POST —
build it as a real `<form method="post" action="/refresh">` and let JS enhance it.

---

## Guardrails

Structural constraints, not style preferences. A violation is a bug.

1. **Read-only by construction.** The PocketSmith client exposes exactly one method,
   `get(ctx, path, query) ([]byte, error)`. No HTTP method parameter exists anywhere in
   its surface. A write is unreachable, not merely unused.
2. **The key never leaks.** Not into a template, a log line, an error string, a
   `polls.error` value, a `/healthz` response, or a panic trace. Wrap client errors so
   the request URL is logged but headers never are.
3. **Sign normalisation happens once**, at the API-to-store transform. Everything
   downstream sees positive magnitudes and explicit booleans.
4. **Float-to-integer conversion happens once**, at the same boundary. No float money
   crosses the store.
5. **Handlers never block on the network.** SQLite read, render, done.
6. **SQL lives only in `internal/store`.** No query strings in handlers, the poller, or
   templates. The store returns typed rows.
7. **Bind to the configured address.** Reject `0.0.0.0` with a startup error unless
   `--allow-any-interface` is passed explicitly.
8. **No external exposure.** No reverse proxy entry, no public DNS record. LAN-only is
   the accepted trust boundary.
9. **Changes only come from the dashboard.** With no login, any website open in the
   user's browser could otherwise submit a form to the app. `http.CrossOriginProtection`
   wraps every route and answers those requests with 403.
10. **Nothing deletes from `balance_samples`, `transaction_account_balances`,
    `month_end_balances`, or `polls`.** They
    record what the API cannot return. Only the render-cache tables are prunable, and
    only they carry `ON DELETE CASCADE`.

---

## Non-goals for v1

These are deferred, not forbidden — the schema is shaped to allow them.

- Authentication.
- Transaction browsing, editing, categorising, or search.
- Multi-user support — this is one shared account.
- Budget charts. They come from `trend_analysis`, cached on a slow cycle; do not build
  them from `budget_samples`.
- HTTPS. Plain HTTP on the LAN is fine here.
- A JSON API. When one arrives it goes under `/api/v1/` and reads from the same store
  functions the templates use.

---

## Acceptance checks

- Cold start, no database file, working API: creates the DB, runs migrations, serves a
  full dashboard within one poll interval; before that, serves the "waiting for first
  sync" page with HTTP 200.
- Cold start with an existing database and PocketSmith unreachable: serves the last
  successful poll's data immediately with the stale banner, and `/healthz` reports the
  failure.
- Bad key: startup logs a clear auth error, `polls` records failed rows, `/healthz`
  reports it, the page shows a friendly error rather than a stack trace, and the key
  appears nowhere in the DB or the logs.
- A poll that fails partway writes exactly one row (`polls`, `ok = 0`) and no sample
  rows. Verify by row count before and after.
- A category with a non-monthly budget period renders its own correct date range.
- An account in a non-base currency displays its own currency and is converted
  correctly in the base-currency total.
- Two polls, then a query: `SELECT COUNT(*) FROM balance_samples` shows both cycles
  retained — history is genuinely append-only.
- Running `-prune` with a tiny `budget_cache_days` deletes cache rows and leaves
  `SELECT COUNT(*) FROM balance_samples` unchanged. This is the test that catches an
  accidental cascade into the archive.
- `exchange_rate` is populated on every balance sample, and equals 1.0 for accounts
  already in the base currency.
- Killing the process mid-poll leaves a valid database; the next start serves the last
  complete poll.
- `-dev` serves edited CSS without a rebuild; the default binary serves the embedded
  copy with no source directory present on disk.
- Grepping for `http.MethodPost`, `MethodPut`, `MethodDelete` against the PocketSmith
  client returns nothing.
- A `POST` with another site's `Origin` header gets 403 and changes nothing.
- `-statements` lists each card's past estimates next to what was paid; most match to the
  cent, and the rest are explained by charges made around the closing day.
- The Expenses section's "left over" equals the balance minus every counted amount, and a
  payment stays counted until it leaves the account.
- `go vet ./...` clean; the binary runs on a machine with no source tree and no cgo
  toolchain.

---

## Suggested layout

```
cmd/psdash/main.go
internal/config/config.go
internal/money/money.go               // minor units, currency exponents, formatting
internal/pocketsmith/client.go        // get() only
internal/pocketsmith/types.go         // API response shapes
internal/store/store.go               // open, pragmas, migrate
internal/store/migrate.go
internal/store/write.go               // RecordPoll (one transaction)
internal/store/read.go                // LatestPoll, Health, history queries
internal/store/migrations/0001_init.sql
internal/poller/poller.go             // ticker, manual trigger, throttle
internal/poller/transform.go          // API types -> store rows; sign + float normalisation
internal/statement/statement.go       // credit card statement estimates
internal/coverage/coverage.go         // does the expenses account cover what is due
internal/view/view.go                 // store rows -> render structs
internal/server/server.go
internal/server/assets.go             // embed, fingerprint, -dev switch
internal/server/templates/index.html
internal/server/static/style.css
internal/server/static/app.js
```

### Build order

1. `config` + `money` + `store` (migrations, open, round-trip a fake poll in a test).
2. `pocketsmith` client against the real API, printing JSON.
3. `poller/transform` — the sign and float normalisation, with table tests over
   captured API fixtures.
4. `poller` wiring it together.
5. `view` + `server` + templates.
6. Retention pruning and month-end derivation last; neither blocks a usable dashboard.
