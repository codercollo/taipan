package http

import (
	"encoding/json"
	"net/http"

	"github.com/codercollo/taipan/internal/domain"
	"github.com/codercollo/taipan/internal/service"
	"github.com/codercollo/taipan/internal/transport/bot"
)

func NewRouter(billing *service.BillingService, content *service.ContentService, delivery *service.ContentDeliveryService, telegram *service.TelegramIngestService, telegramSecret string, messenger bot.Messenger) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok\n"))
	})
	mux.Handle("POST /webhooks/payhero", PayHeroWebhookHandler(billing))
	if telegram != nil {
		mux.Handle("POST /webhooks/telegram/{bot_id}", TelegramWebhookHandler(telegram, telegramSecret, messenger))
	}
	mux.HandleFunc("GET /content/{id}/url", func(w http.ResponseWriter, r *http.Request) {
		if delivery == nil {
			http.Error(w, "content delivery unavailable", http.StatusServiceUnavailable)
			return
		}
		url, err := delivery.URL(r.Context(), r.PathValue("id"), r.URL.Query().Get("viewer_id"), r.URL.Query().Get("preview") == "true")
		if err != nil {
			http.Error(w, err.Error(), http.StatusForbidden)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"url": url})
	})
	mux.HandleFunc("POST /content/upload", func(w http.ResponseWriter, r *http.Request) {
		if content == nil {
			http.Error(w, "content storage unavailable", http.StatusServiceUnavailable)
			return
		}
		// Reject oversized multipart bodies before parsing or writing to storage.
		r.Body = http.MaxBytesReader(w, r.Body, domain.MaxContentUploadBytes+1<<20)
		if err := r.ParseMultipartForm(256 << 20); err != nil {
			http.Error(w, "upload exceeds the 2000 MB limit or is invalid multipart data", http.StatusRequestEntityTooLarge)
			return
		}
		file, header, err := r.FormFile("file")
		if err != nil {
			http.Error(w, "file is required", http.StatusBadRequest)
			return
		}
		defer file.Close()
		asset, err := content.Upload(r.Context(), r.FormValue("tenant_id"), r.FormValue("owner_id"), header.Filename, header.Header.Get("Content-Type"), file)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(asset)
	})
	mux.HandleFunc("POST /payments/collect", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			TenantID, ViewerID, PhoneNumber, ExternalReference, CallbackURL string
			AmountMinor                                                     int64
			Currency                                                        string
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil {
			http.Error(w, "invalid request", 400)
			return
		}
		p, err := billing.Collect(r.Context(), domain.Payment{TenantID: req.TenantID, ViewerID: req.ViewerID, Provider: "payhero", ExternalReference: req.ExternalReference}, domain.CollectRequest{AmountMinor: req.AmountMinor, Currency: req.Currency, PhoneNumber: req.PhoneNumber, ExternalReference: req.ExternalReference, CallbackURL: req.CallbackURL})
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(p)
	})
	return mux
}
