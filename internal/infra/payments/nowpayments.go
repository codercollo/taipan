package payments

import (
	"context"
	"crypto/hmac"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/codercollo/taipan/internal/domain"
)

const defaultNOWPaymentsBaseURL = "https://api.nowpayments.io"

type NOWPayments struct {
	APIKey, IPNSecret, BaseURL string
	Client                     *http.Client
}

func NewNOWPayments(apiKey, ipnSecret, baseURL string) *NOWPayments {
	if baseURL == "" {
		baseURL = defaultNOWPaymentsBaseURL
	}
	return &NOWPayments{APIKey: apiKey, IPNSecret: ipnSecret, BaseURL: strings.TrimRight(baseURL, "/"), Client: http.DefaultClient}
}

func (p *NOWPayments) Collect(ctx context.Context, req domain.CollectRequest) (domain.ProviderReference, error) {
	currency := strings.ToUpper(req.Currency)
	if req.AmountMinor <= 0 || (currency != "USDT" && currency != "USDC") {
		return domain.ProviderReference{}, errors.New("nowpayments supports positive USDT and USDC amounts only")
	}
	body := map[string]any{"price_amount": json.Number(minorToCrypto(req.AmountMinor)), "price_currency": strings.ToLower(currency), "pay_currency": strings.ToLower(currency), "order_id": req.ExternalReference, "ipn_callback_url": req.CallbackURL}
	var out struct {
		ID            json.RawMessage `json:"payment_id"`
		AlternativeID json.RawMessage `json:"id"`
	}
	if err := p.doJSON(ctx, http.MethodPost, "/v1/payment", body, &out); err != nil {
		return domain.ProviderReference{}, err
	}
	id := out.ID
	if len(id) == 0 {
		id = out.AlternativeID
	}
	ref := strings.Trim(string(id), `"`)
	if ref == "" || ref == "null" {
		return domain.ProviderReference{}, errors.New("nowpayments returned no payment id")
	}
	return domain.ProviderReference{Provider: "nowpayments", Reference: ref}, nil
}

func (p *NOWPayments) Status(ctx context.Context, ref domain.ProviderReference) (domain.ProviderStatus, error) {
	if ref.Reference == "" {
		return domain.ProviderStatus{}, errors.New("nowpayments payment reference is required")
	}
	var out struct {
		ID            json.RawMessage `json:"payment_id"`
		Status        string          `json:"payment_status"`
		PriceAmount   json.Number     `json:"price_amount"`
		PriceCurrency string          `json:"price_currency"`
	}
	if err := p.doJSON(ctx, http.MethodGet, "/v1/payment/"+ref.Reference, nil, &out); err != nil {
		return domain.ProviderStatus{}, err
	}
	amount, err := cryptoToMinor(out.PriceAmount.String())
	if err != nil {
		return domain.ProviderStatus{}, fmt.Errorf("invalid nowpayments amount: %w", err)
	}
	return domain.ProviderStatus{Status: normalizeNOWStatus(out.Status), ProviderReference: firstNonEmpty(strings.Trim(string(out.ID), `"`), ref.Reference), AmountMinor: amount, Currency: strings.ToUpper(out.PriceCurrency)}, nil
}

func (*NOWPayments) Payout(context.Context, domain.PayoutRequest) (domain.ProviderReference, error) {
	return domain.ProviderReference{}, errors.New("nowpayments payout is intentionally disabled; use the ledger payout workflow")
}

func (p *NOWPayments) VerifyIPNSignature(body []byte, signature string) error {
	if p.IPNSecret == "" || signature == "" {
		return errors.New("nowpayments IPN secret or signature is missing")
	}
	canonical, err := canonicalJSON(body)
	if err != nil {
		return err
	}
	h := hmac.New(sha512.New, []byte(p.IPNSecret))
	_, _ = h.Write(canonical)
	if !hmac.Equal([]byte(hex.EncodeToString(h.Sum(nil))), []byte(strings.ToLower(strings.TrimSpace(signature)))) {
		return errors.New("invalid nowpayments IPN signature")
	}
	return nil
}

func canonicalJSON(body []byte) ([]byte, error) {
	var value any
	if err := json.Unmarshal(body, &value); err != nil {
		return nil, fmt.Errorf("invalid IPN JSON: %w", err)
	}
	return marshalSorted(value)
}
func marshalSorted(value any) ([]byte, error) {
	switch v := value.(type) {
	case map[string]any:
		keys := make([]string, 0, len(v))
		for key := range v {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		var b strings.Builder
		b.WriteByte('{')
		for i, key := range keys {
			if i > 0 {
				b.WriteByte(',')
			}
			keyJSON, _ := json.Marshal(key)
			child, err := marshalSorted(v[key])
			if err != nil {
				return nil, err
			}
			b.Write(keyJSON)
			b.WriteByte(':')
			b.Write(child)
		}
		b.WriteByte('}')
		return []byte(b.String()), nil
	case []any:
		parts := make([]string, len(v))
		for i := range v {
			child, err := marshalSorted(v[i])
			if err != nil {
				return nil, err
			}
			parts[i] = string(child)
		}
		return []byte("[" + strings.Join(parts, ",") + "]"), nil
	default:
		return json.Marshal(value)
	}
}

func (p *NOWPayments) doJSON(ctx context.Context, method, path string, payload, out any) error {
	var reader io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		reader = strings.NewReader(string(raw))
	}
	req, err := http.NewRequestWithContext(ctx, method, p.BaseURL+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("x-api-key", p.APIKey)
	req.Header.Set("Content-Type", "application/json")
	client := p.Client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("nowpayments HTTP %s: %s", resp.Status, strings.TrimSpace(string(body)))
	}
	decoder := json.NewDecoder(resp.Body)
	decoder.UseNumber()
	if err := decoder.Decode(out); err != nil {
		return fmt.Errorf("decode nowpayments response: %w", err)
	}
	return nil
}
func normalizeNOWStatus(status string) domain.PaymentStatus {
	switch strings.ToLower(status) {
	case "finished", "confirmed":
		return domain.PaymentSuccess
	case "failed", "expired", "refunded", "partially_paid":
		return domain.PaymentFailed
	default:
		return domain.PaymentQueued
	}
}
func minorToCrypto(minor int64) string {
	return fmt.Sprintf("%d.%06d", minor/1_000_000, minor%1_000_000)
}
func cryptoToMinor(value string) (int64, error) {
	parsed, err := strconv.ParseFloat(value, 64)
	if err != nil || parsed < 0 {
		return 0, errors.New("invalid amount")
	}
	minor := math.Round(parsed * 1_000_000)
	if minor > math.MaxInt64 {
		return 0, errors.New("amount overflows minor units")
	}
	return int64(minor), nil
}
func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

var _ domain.PaymentProvider = (*NOWPayments)(nil)
