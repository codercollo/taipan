package platform

import "fmt"

// Money is always represented in the currency's minor unit (for example cents).
// Floats are deliberately not used anywhere in the money path.
type Money struct {
	Amount   int64
	Currency string
}

func NewMoney(amount int64, currency string) (Money, error) {
	if amount < 0 {
		return Money{}, fmt.Errorf("amount must not be negative")
	}
	if len(currency) != 3 {
		return Money{}, fmt.Errorf("currency must be an ISO-4217 code")
	}
	return Money{Amount: amount, Currency: currency}, nil
}
