CREATE TABLE statement_amounts (
    card       TEXT NOT NULL,
    due_on     TEXT NOT NULL,
    amount     INTEGER NOT NULL,
    updated_at TEXT NOT NULL,
    PRIMARY KEY (card, due_on)
);
