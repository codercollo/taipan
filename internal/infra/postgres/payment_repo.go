package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/codercollo/taipan/internal/domain"
)

type PaymentRepo struct{ DB *sql.DB }

func (r PaymentRepo) Create(ctx context.Context, p domain.Payment) (domain.Payment, error) {
	snapshot, _ := json.Marshal(p.PriceSnapshot)
	row := r.DB.QueryRowContext(ctx, `INSERT INTO payments(tenant_id,viewer_id,provider,provider_ref,status,amount_minor,currency,external_reference,checkout_request_id,price_snapshot,coupon_id) VALUES($1,NULLIF($2,'')::uuid,$3,$4,$5,$6,$7,$8,$9,$10,NULLIF($11,'')::uuid) RETURNING id::text`, p.TenantID, p.ViewerID, p.Provider, p.ProviderReference, p.Status, p.AmountMinor, p.Currency, p.ExternalReference, p.CheckoutRequestID, snapshot, p.CouponID)
	if err := row.Scan(&p.ID); err != nil {
		return domain.Payment{}, err
	}
	return p, nil
}

func (r PaymentRepo) ByReference(ctx context.Context, ref string) (domain.Payment, error) {
	return r.get(ctx, `provider_ref=$1`, ref)
}
func (r PaymentRepo) ByID(ctx context.Context, id string) (domain.Payment, error) {
	return r.get(ctx, `id=$1`, id)
}
func (r PaymentRepo) ByExternalReference(ctx context.Context, ref string) (domain.Payment, error) {
	return r.get(ctx, `external_reference=$1`, ref)
}
func (r PaymentRepo) get(ctx context.Context, where string, arg string) (domain.Payment, error) {
	var p domain.Payment
	var snapshot []byte
	err := r.DB.QueryRowContext(ctx, `SELECT id::text,tenant_id::text,COALESCE(viewer_id::text,''),provider,provider_ref,status,amount_minor,currency,COALESCE(ledger_txn_id::text,''),COALESCE(external_reference,''),COALESCE(checkout_request_id,''),price_snapshot,COALESCE(coupon_id::text,'') FROM payments WHERE `+where, arg).Scan(&p.ID, &p.TenantID, &p.ViewerID, &p.Provider, &p.ProviderReference, &p.Status, &p.AmountMinor, &p.Currency, &p.LedgerTxnID, &p.ExternalReference, &p.CheckoutRequestID, &snapshot, &p.CouponID)
	_ = json.Unmarshal(snapshot, &p.PriceSnapshot)
	if err == sql.ErrNoRows {
		return domain.Payment{}, fmt.Errorf("payment not found")
	}
	return p, err
}
func (r PaymentRepo) SetProviderReference(ctx context.Context, id string, ref domain.ProviderReference) (domain.Payment, error) {
	_, err := r.DB.ExecContext(ctx, `UPDATE payments SET provider_ref=$1,checkout_request_id=$2 WHERE id=$3`, ref.Reference, ref.CheckoutRequestID, id)
	if err != nil {
		return domain.Payment{}, err
	}
	return r.get(ctx, `id=$1`, id)
}
func (r PaymentRepo) Settle(ctx context.Context, id string, status domain.PaymentStatus, txn string) (domain.Payment, error) {
	_, err := r.DB.ExecContext(ctx, `UPDATE payments SET status=$1,ledger_txn_id=NULLIF($2,'')::uuid WHERE id=$3`, status, txn, id)
	if err != nil {
		return domain.Payment{}, err
	}
	return r.get(ctx, `id=$1`, id)
}
func (r PaymentRepo) Reverse(ctx context.Context, id, txn string) (domain.Payment, error) {
	_, err := r.DB.ExecContext(ctx, `UPDATE payments SET status=$1,reversed_at=now(),reversal_ledger_txn_id=$2 WHERE id=$3`, domain.PaymentReversed, txn, id)
	if err != nil {
		return domain.Payment{}, err
	}
	return r.get(ctx, `id=$1`, id)
}
