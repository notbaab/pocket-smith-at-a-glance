ALTER TABLE account_prefs ADD COLUMN delta_source TEXT NOT NULL DEFAULT 'transactions';
ALTER TABLE balance_samples ADD COLUMN mtd_delta_balance INTEGER;
ALTER TABLE balance_samples ADD COLUMN ytd_delta_balance INTEGER;
