package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"github.com/codercollo/taipan/internal/domain"
)

type PayoutRepo struct{ DB *sql.DB }

func (r PayoutRepo) Create(ctx context.Context, p domain.Payout) (domain.Payout, error) {
	err := r.DB.QueryRowContext(ctx, `INSERT INTO payouts(tenant_id,provider,status,amount_minor,currency,destination_id) VALUES($1,$2,$3,$4,$5,$6) RETURNING id::text`, p.TenantID, p.Provider, p.Status, p.AmountMinor, p.Currency, p.DestinationID).Scan(&p.ID)
	return p, err
}
func (r PayoutRepo) ByID(ctx context.Context, id string) (domain.Payout, error) {
	var p domain.Payout
	err := r.DB.QueryRowContext(ctx, `SELECT id::text,tenant_id::text,provider,COALESCE(provider_ref,''),status,amount_minor,currency,destination_id,COALESCE(ledger_txn_id::text,'') FROM payouts WHERE id=$1`, id).Scan(&p.ID, &p.TenantID, &p.Provider, &p.ProviderReference, &p.Status, &p.AmountMinor, &p.Currency, &p.DestinationID, &p.HoldTxnID)
	if err == sql.ErrNoRows {
		return p, fmt.Errorf("payout not found")
	}
	return p, err
}
func (r PayoutRepo) SetProviderReference(ctx context.Context, id string, ref domain.ProviderReference) (domain.Payout, error) {
	_, err := r.DB.ExecContext(ctx, `UPDATE payouts SET provider_ref=$1,status=$2 WHERE id=$3`, ref.Reference, domain.PayoutSubmitted, id)
	if err != nil {
		return domain.Payout{}, err
	}
	return r.ByID(ctx, id)
}
func (r PayoutRepo) SetStatus(ctx context.Context, id string, status domain.PayoutStatus, txn string) (domain.Payout, error) {
	_, err := r.DB.ExecContext(ctx, `UPDATE payouts SET status=$1,ledger_txn_id=NULLIF($2,'')::uuid WHERE id=$3`, status, txn, id)
	if err != nil {
		return domain.Payout{}, err
	}
	return r.ByID(ctx, id)
}
