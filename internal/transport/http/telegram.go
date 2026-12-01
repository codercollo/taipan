package http

import (
	"encoding/json"
	"log"
	"net/http"
	"strings"

	"github.com/codercollo/taipan/internal/domain"
	"github.com/codercollo/taipan/internal/service"
	"github.com/codercollo/taipan/internal/transport/bot"
)

type telegramUpdate struct {
	Message *struct {
		Chat struct {
			ID int64 `json:"id"`
		} `json:"chat"`
		Text     string `json:"text"`
		Document *struct {
			FileID   string `json:"file_id"`
			FileName string `json:"file_name"`
			MimeType string `json:"mime_type"`
			FileSize int64  `json:"file_size"`
		} `json:"document"`
		Photo []struct {
			FileID   string `json:"file_id"`
			Width    int    `json:"width"`
			Height   int    `json:"height"`
			FileSize int64  `json:"file_size"`
		} `json:"photo"`
	} `json:"message"`
	CallbackQuery *struct {
		ID      string `json:"id"`
		Data    string `json:"data"`
		Message *struct {
			MessageID int `json:"message_id"`
			Chat      struct {
				ID int64 `json:"id"`
			} `json:"chat"`
		} `json:"message"`
	} `json:"callback_query"`
}

func TelegramWebhookHandler(ingest *service.TelegramIngestService, secret string, messenger bot.Messenger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		log.Printf("telegram webhook received path=%s", r.URL.Path)
		if secret != "" && r.Header.Get("X-Telegram-Bot-Api-Secret-Token") != secret {
			log.Printf("telegram webhook rejected: invalid secret")
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var u telegramUpdate
		botID := r.PathValue("bot_id")
		if json.NewDecoder(r.Body).Decode(&u) != nil || (u.Message == nil && u.CallbackQuery == nil) {
			log.Printf("telegram webhook rejected: invalid update")
			http.Error(w, "invalid telegram update", http.StatusBadRequest)
			return
		}
		if u.CallbackQuery != nil {
			if u.CallbackQuery.Message == nil {
				http.Error(w, "callback message is required", http.StatusBadRequest)
				return
			}
			event := bot.Event{ChatID: u.CallbackQuery.Message.Chat.ID, MessageID: u.CallbackQuery.Message.MessageID, CallbackID: u.CallbackQuery.ID, CallbackData: u.CallbackQuery.Data}
			if messenger == nil {
				http.Error(w, "telegram messenger unavailable", http.StatusServiceUnavailable)
				return
			}
			if err := (bot.Dispatcher{Messenger: messenger}).Handle(r.Context(), event); err != nil {
				log.Printf("telegram callback failed callback_id=%s data=%s: %v", event.CallbackID, event.CallbackData, err)
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusOK)
			return
		}
		if u.Message.Text != "" && u.Message.Document == nil && len(u.Message.Photo) == 0 {
			if messenger != nil {
				payload := ""
				fields := strings.Fields(u.Message.Text)
				if len(fields) > 1 && strings.EqualFold(fields[0], "/start") {
					payload = fields[1]
				}
				if err := (bot.Dispatcher{Messenger: messenger}).Handle(r.Context(), bot.Event{ChatID: u.Message.Chat.ID, Text: u.Message.Text, StartPayload: payload}); err != nil {
					log.Printf("telegram command failed chat_id=%d text=%q: %v", u.Message.Chat.ID, u.Message.Text, err)
					http.Error(w, err.Error(), http.StatusInternalServerError)
					return
				}
			}
			w.WriteHeader(http.StatusOK)
			return
		}
		var file domain.TelegramFile
		if d := u.Message.Document; d != nil {
			file = domain.TelegramFile{FileID: d.FileID, Name: d.FileName, ContentType: d.MimeType, Size: d.FileSize}
		} else if len(u.Message.Photo) > 0 {
			p := u.Message.Photo[len(u.Message.Photo)-1]
			file = domain.TelegramFile{FileID: p.FileID, Name: "telegram_photo_" + p.FileID + ".jpg", ContentType: "image/jpeg", Size: p.FileSize}
		} else {
			// Acknowledge commands and other updates so Telegram does not retry them.
			w.WriteHeader(http.StatusOK)
			return
		}
		a, err := ingest.IngestBotUpdate(r.Context(), botID, file)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(a)
	}
}
