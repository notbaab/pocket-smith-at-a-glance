CREATE TABLE transaction_accounts (
    id         INTEGER PRIMARY KEY,
    account_id INTEGER NOT NULL REFERENCES accounts(id),
    name       TEXT NOT NULL,
    type       TEXT,
    currency   TEXT NOT NULL,
    first_seen TEXT NOT NULL,
    last_seen  TEXT NOT NULL
);

CREATE TABLE transaction_account_balances (
    poll_id                INTEGER NOT NULL REFERENCES polls(id),
    transaction_account_id INTEGER NOT NULL REFERENCES transaction_accounts(id),
    balance                INTEGER NOT NULL,
    balance_date           TEXT NOT NULL,
    PRIMARY KEY (poll_id, transaction_account_id)
);
CREATE INDEX transaction_account_balances_account
    ON transaction_account_balances (transaction_account_id, poll_id DESC);

ALTER TABLE transactions ADD COLUMN transaction_account_id INTEGER;
CREATE INDEX transactions_transaction_account_date ON transactions (transaction_account_id, date);

UPDATE transaction_sync SET watermark = '';
