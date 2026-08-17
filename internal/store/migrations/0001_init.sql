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
    mtd_delta        INTEGER,           -- minor units, account currency; NULL if not a configured savings account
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
