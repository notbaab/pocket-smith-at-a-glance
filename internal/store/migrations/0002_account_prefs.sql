CREATE TABLE account_prefs (
    account_id INTEGER PRIMARY KEY REFERENCES accounts(id),
    hidden     INTEGER NOT NULL DEFAULT 0,
    goal       INTEGER,
    updated_at TEXT NOT NULL
);
