package domain

import (
	"errors"
	"fmt"
	"time"
)

type Direction string

const (
	Debit  Direction = "D"
	Credit Direction = "C"
)

type AccountType string

const (
	AccountClearing          AccountType = "clearing"
	AccountCreatorLiability  AccountType = "liability_creator"
	AccountTaipanRevenue     AccountType = "revenue_taipan"
	AccountProviderExpense   AccountType = "expense_provider"
	AccountViewerRefund      AccountType = "liability_viewer_refund"
	AccountPayoutPending     AccountType = "liability_payout_pending"
	AccountCreatorReceivable AccountType = "receivable_creator"
)

type Account struct {
	ID       int64
	TenantID string
	Type     AccountType
	OwnerRef string
	Currency string
}

type Entry struct {
	AccountID int64
	Direction Direction
	Amount    int64
	Currency  string
}

type Transaction struct {
	ID             string
	TenantID       string
	Kind           string
	IdempotencyKey string
	ReversesTxnID  string
	Reason         string
	CreatedAt      time.Time
	Entries        []Entry
}

var (
	ErrInvalidPosting = errors.New("invalid ledger posting")
	ErrMissingReason  = errors.New("ledger reason is required")
)

func ValidatePosting(entries []Entry) error {
	if len(entries) < 2 {
		return fmt.Errorf("%w: at least two entries are required", ErrInvalidPosting)
	}
	debits := map[string]int64{}
	credits := map[string]int64{}
	for _, entry := range entries {
		if entry.AccountID <= 0 || entry.Amount <= 0 || len(entry.Currency) != 3 {
			return fmt.Errorf("%w: invalid entry", ErrInvalidPosting)
		}
		switch entry.Direction {
		case Debit:
			debits[entry.Currency] += entry.Amount
		case Credit:
			credits[entry.Currency] += entry.Amount
		default:
			return fmt.Errorf("%w: invalid direction %q", ErrInvalidPosting, entry.Direction)
		}
	}
	if len(debits) != len(credits) {
		return fmt.Errorf("%w: currencies do not balance", ErrInvalidPosting)
	}
	for currency, amount := range debits {
		if credits[currency] != amount {
			return fmt.Errorf("%w: %s debits=%d credits=%d", ErrInvalidPosting, currency, amount, credits[currency])
		}
	}
	return nil
}

func MirrorEntries(entries []Entry) []Entry {
	mirrored := make([]Entry, len(entries))
	for i, entry := range entries {
		mirrored[i] = entry
		if entry.Direction == Debit {
			mirrored[i].Direction = Credit
		} else {
			mirrored[i].Direction = Debit
		}
	}
	return mirrored
}
