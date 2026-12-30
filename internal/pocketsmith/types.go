package pocketsmith

type User struct {
	ID           int64  `json:"id"`
	BaseCurrency string `json:"base_currency_code"`
}

type Account struct {
	ID                           int64                `json:"id"`
	Title                        string               `json:"title"`
	Type                         string               `json:"type"`
	CurrencyCode                 string               `json:"currency_code"`
	CurrentBalance               float64              `json:"current_balance"`
	CurrentBalanceInBaseCurrency float64              `json:"current_balance_in_base_currency"`
	CurrentBalanceExchangeRate   *float64             `json:"current_balance_exchange_rate"`
	CurrentBalanceDate           string               `json:"current_balance_date"`
	TransactionAccounts          []TransactionAccount `json:"transaction_accounts"`
}

type TransactionAccount struct {
	ID                 int64   `json:"id"`
	Name               string  `json:"name"`
	Type               string  `json:"type"`
	CurrencyCode       string  `json:"currency_code"`
	CurrentBalance     float64 `json:"current_balance"`
	CurrentBalanceDate string  `json:"current_balance_date"`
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
	CurrencyCode        string         `json:"currency_code"`
	TotalActualAmount   float64        `json:"total_actual_amount"`
	TotalForecastAmount float64        `json:"total_forecast_amount"`
	Periods             []BudgetPeriod `json:"periods"`
}

type BudgetPackage struct {
	Category   *Category   `json:"category"`
	IsTransfer bool        `json:"is_transfer"`
	Income     *BudgetSide `json:"income"`
	Expense    *BudgetSide `json:"expense"`
}

type Category struct {
	ID         int64  `json:"id"`
	Title      string `json:"title"`
	IsTransfer bool   `json:"is_transfer"`
}

type Transaction struct {
	ID                 int64              `json:"id"`
	Date               string             `json:"date"`
	Amount             float64            `json:"amount"`
	UpdatedAt          string             `json:"updated_at"`
	TransactionAccount TransactionAccount `json:"transaction_account"`
}

type BudgetSummary struct {
	Income  *BudgetSide `json:"income"`
	Expense *BudgetSide `json:"expense"`
}
