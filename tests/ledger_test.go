package tests

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/codercollo/taipan/internal/domain"
	"github.com/codercollo/taipan/internal/service"
)

func TestValidatePosting(t *testing.T) {
	valid := []domain.Entry{{AccountID: 1, Direction: domain.Debit, Amount: 1000, Currency: "KES"}, {AccountID: 2, Direction: domain.Credit, Amount: 1000, Currency: "KES"}}
	if err := domain.ValidatePosting(valid); err != nil {
		t.Fatalf("valid posting rejected: %v", err)
	}
	if err := domain.ValidatePosting([]domain.Entry{{AccountID: 1, Direction: domain.Debit, Amount: 999, Currency: "KES"}, valid[1]}); err == nil {
		t.Fatal("unbalanced posting accepted")
	}
}

func TestLedgerPostIsIdempotentAtRepositoryBoundary(t *testing.T) {
	repo := newMemoryLedger()
	svc := service.NewLedgerService(repo, func() time.Time { return time.Unix(10, 0) })
	txn := domain.Transaction{TenantID: "tenant", Kind: "payment", IdempotencyKey: "mpesa:abc", Entries: []domain.Entry{{1, domain.Debit, 1000, "KES"}, {2, domain.Credit, 1000, "KES"}}}
	first, err := svc.Post(context.Background(), txn)
	if err != nil {
		t.Fatal(err)
	}
	second, err := svc.Post(context.Background(), txn)
	if err != nil {
		t.Fatal(err)
	}
	if first.ID != second.ID || repo.posts != 1 {
		t.Fatalf("duplicate post was not collapsed: first=%s second=%s posts=%d", first.ID, second.ID, repo.posts)
	}
}

func TestStornoMirrorsEntriesAndRequiresReason(t *testing.T) {
	repo := newMemoryLedger()
	svc := service.NewLedgerService(repo, time.Now)
	original, err := svc.Post(context.Background(), domain.Transaction{ID: "original", TenantID: "tenant", Kind: "payment", IdempotencyKey: "p1", Entries: []domain.Entry{{1, domain.Debit, 1000, "KES"}, {2, domain.Credit, 1000, "KES"}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Storno(context.Background(), original.ID, "s1", ""); !errors.Is(err, domain.ErrMissingReason) {
		t.Fatalf("expected required reason, got %v", err)
	}
	storno, err := svc.Storno(context.Background(), original.ID, "s1", "chargeback")
	if err != nil {
		t.Fatal(err)
	}
	if storno.ReversesTxnID != original.ID || storno.Entries[0].Direction != domain.Credit || storno.Entries[1].Direction != domain.Debit {
		t.Fatalf("storno did not mirror original: %+v", storno)
	}
}

type memoryLedger struct {
	byID  map[string]domain.Transaction
	byKey map[string]domain.Transaction
	posts int
}

func newMemoryLedger() *memoryLedger {
	return &memoryLedger{byID: map[string]domain.Transaction{}, byKey: map[string]domain.Transaction{}}
}
func (m *memoryLedger) Post(_ context.Context, txn domain.Transaction) (domain.Transaction, error) {
	if existing, ok := m.byKey[txn.IdempotencyKey]; ok {
		return existing, nil
	}
	if txn.ID == "" {
		txn.ID = txn.IdempotencyKey
	}
	if txn.ReversesTxnID != "" {
		for _, existing := range m.byID {
			if existing.ReversesTxnID == txn.ReversesTxnID {
				return domain.Transaction{}, errors.New("already reversed")
			}
		}
	}
	m.byKey[txn.IdempotencyKey], m.byID[txn.ID], m.posts = txn, txn, m.posts+1
	return txn, nil
}
func (m *memoryLedger) ByID(_ context.Context, id string) (domain.Transaction, error) {
	txn, ok := m.byID[id]
	if !ok {
		return domain.Transaction{}, errors.New("not found")
	}
	return txn, nil
}
