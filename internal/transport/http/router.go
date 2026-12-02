package http

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/codercollo/taipan/internal/domain"
	"github.com/codercollo/taipan/internal/platform/logger"
	"github.com/codercollo/taipan/internal/service"
	"github.com/codercollo/taipan/internal/transport/bot"
)

func NewRouter(billing *service.BillingService, content *service.ContentService, delivery *service.ContentDeliveryService, telegram *service.TelegramIngestService, telegramSecret string, messenger bot.Messenger, options ...any) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok\n"))
	})
	mux.Handle("POST /webhooks/payhero", PayHeroWebhookHandler(billing))
	var nowpaymentVerifier NOWPaymentsIPNVerifier
	var dispatchers []bot.Dispatcher
	for _, option := range options {
		switch value := option.(type) {
		case NOWPaymentsIPNVerifier:
			nowpaymentVerifier = value
		case bot.Dispatcher:
			dispatchers = append(dispatchers, value)
		}
	}
	if nowpaymentVerifier != nil {
		mux.Handle("POST /webhooks/nowpayments", NOWPaymentsWebhookHandler(billing, nowpaymentVerifier))
	}
	if telegram != nil {
		mux.Handle("POST /webhooks/telegram/{bot_id}", TelegramWebhookHandler(telegram, telegramSecret, messenger, dispatchers...))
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
			Currency, Provider                                              string
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil {
			http.Error(w, "invalid request", 400)
			return
		}
		provider := req.Provider
		if provider == "" {
			provider = "payhero"
		}
		p, err := billing.Collect(r.Context(), domain.Payment{TenantID: req.TenantID, ViewerID: req.ViewerID, Provider: provider, ExternalReference: req.ExternalReference}, domain.CollectRequest{Provider: provider, AmountMinor: req.AmountMinor, Currency: req.Currency, PhoneNumber: req.PhoneNumber, ExternalReference: req.ExternalReference, CallbackURL: req.CallbackURL})
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(p)
	})
	return requestLogger(mux)
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}
func (w *statusWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(p)
}

func requestLogger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-ID")
		if id == "" {
			var b [16]byte
			if _, err := rand.Read(b[:]); err == nil {
				id = fmt.Sprintf("%x", b[:])
			} else {
				id = fmt.Sprintf("%d", time.Now().UnixNano())
			}
		}
		ctx := logger.WithRequestID(r.Context(), id)
		w.Header().Set("X-Request-ID", id)
		sw := &statusWriter{ResponseWriter: w}
		started := time.Now()
		next.ServeHTTP(sw, r.WithContext(ctx))
		if sw.status == 0 {
			sw.status = http.StatusOK
		}
		logger.FromContext(ctx).Info("http request", "method", r.Method, "path", r.URL.Path, "status", sw.status, "duration_ms", time.Since(started).Seconds()*1000)
	})
}
