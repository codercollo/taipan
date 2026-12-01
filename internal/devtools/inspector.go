//go:build devtools

package devtools

type Inspection struct {
	LedgerEntries int
	OutboxEvents  int
	Entitlements  int
	Messages      int
}

func NewInspection() Inspection {
	return Inspection{}
}
