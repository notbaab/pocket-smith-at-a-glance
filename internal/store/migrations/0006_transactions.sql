-- Local cache of PocketSmith transactions, so a poll syncs the delta instead of
-- refetching the year. MTD/YTD deltas are summed from here.
--
-- No FK to accounts(id): this is a cache of upstream state, synced during the
-- fetch phase, before the cycle write upserts the accounts table.
CREATE TABLE transactions (
    id         INTEGER PRIMARY KEY,  -- PocketSmith transaction ID
    account_id INTEGER NOT NULL,     -- PocketSmith account ID
    date       TEXT NOT NULL,        -- YYYY-MM-DD, the date the transaction took place
    amount     INTEGER NOT NULL,     -- minor units, account currency
    updated_at TEXT NOT NULL         -- ISO 8601 from the API; source of the sync watermark
);
CREATE INDEX transactions_account_date ON transactions (account_id, date);

-- One row per account we sync. Drives the incremental fetch.
CREATE TABLE transaction_sync (
    account_id   INTEGER PRIMARY KEY,
    window_start TEXT NOT NULL,  -- start_date of the cached window; a change forces a full sync
    window_end   TEXT NOT NULL,  -- end_date of the last full sync
    watermark    TEXT NOT NULL,  -- max updated_at seen; sent as updated_since. '' forces a full sync
    full_sync_at TEXT NOT NULL   -- RFC3339; when the window was last fully resynced
);
