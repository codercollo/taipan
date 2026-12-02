package http

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/codercollo/taipan/internal/domain"
	"github.com/codercollo/taipan/internal/platform/logger"
	"github.com/codercollo/taipan/internal/service"
	"github.com/codercollo/taipan/internal/transport/bot"
)

type telegramUpdate struct {
	Message *struct {
		MessageID int `json:"message_id"`
		Chat      struct {
			ID int64 `json:"id"`
		} `json:"chat"`
		From *struct {
			ID       int64  `json:"id"`
			Username string `json:"username"`
		} `json:"from"`
		Text    string `json:"text"`
		Contact *struct {
			PhoneNumber string `json:"phone_number"`
		} `json:"contact"`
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
		Video *struct {
			FileID   string `json:"file_id"`
			FileSize int64  `json:"file_size"`
			MimeType string `json:"mime_type"`
		} `json:"video"`
	} `json:"message"`
	CallbackQuery *struct {
		ID   string `json:"id"`
		Data string `json:"data"`
		From *struct {
			ID       int64  `json:"id"`
			Username string `json:"username"`
		} `json:"from"`
		Message *struct {
			MessageID int `json:"message_id"`
			Chat      struct {
				ID int64 `json:"id"`
			} `json:"chat"`
		} `json:"message"`
	} `json:"callback_query"`
}

func TelegramWebhookHandler(ingest *service.TelegramIngestService, secret string, messenger bot.Messenger, dispatchers ...bot.Dispatcher) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		botID := r.PathValue("bot_id")
		activeMessenger := messenger
		expectedSecret := secret
		if resolver, ok := messenger.(interface {
			ResolveMessenger(context.Context, string) (bot.Messenger, string, error)
		}); ok {
			resolved, registeredSecret, err := resolver.ResolveMessenger(r.Context(), botID)
			if err != nil {
				http.Error(w, "telegram bot unavailable", http.StatusNotFound)
				return
			}
			activeMessenger, expectedSecret = resolved, registeredSecret
		}
		ctx := logger.WithBotID(r.Context(), botID)
		log := logger.FromContext(ctx)
		log.Info("telegram webhook received", "path", r.URL.Path)
		if expectedSecret != "" && r.Header.Get("X-Telegram-Bot-Api-Secret-Token") != expectedSecret {
			log.Warn("telegram webhook rejected", "reason", "invalid_secret")
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var u telegramUpdate
		if json.NewDecoder(r.Body).Decode(&u) != nil || (u.Message == nil && u.CallbackQuery == nil) {
			log.Warn("telegram webhook rejected", "reason", "invalid_update")
			http.Error(w, "invalid telegram update", http.StatusBadRequest)
			return
		}
		if u.CallbackQuery != nil {
			if u.CallbackQuery.Message == nil {
				http.Error(w, "callback message is required", http.StatusBadRequest)
				return
			}
			event := bot.Event{BotID: botID, ChatID: u.CallbackQuery.Message.Chat.ID, MessageID: u.CallbackQuery.Message.MessageID, CallbackID: u.CallbackQuery.ID, CallbackData: u.CallbackQuery.Data}
			if u.CallbackQuery.From != nil {
				event.UserID, event.Username = u.CallbackQuery.From.ID, u.CallbackQuery.From.Username
			}
			ctx = logger.WithChatID(ctx, event.ChatID)
			log = logger.FromContext(ctx)
			log.Info("telegram update", "type", "callback_query", "message_id", event.MessageID, "callback_id", event.CallbackID, "callback_data", event.CallbackData)
			if activeMessenger == nil {
				http.Error(w, "telegram messenger unavailable", http.StatusServiceUnavailable)
				return
			}
			d := bot.Dispatcher{Messenger: activeMessenger}
			if len(dispatchers) > 0 {
				d = dispatchers[0]
				d.Messenger = activeMessenger
			}
			if err := d.Handle(ctx, event); err != nil {
				log.Error("telegram callback failed", "error", err)
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusOK)
			return
		}
		if u.Message.Text != "" && u.Message.Document == nil && len(u.Message.Photo) == 0 {
			if activeMessenger != nil {
				payload := ""
				fields := strings.Fields(u.Message.Text)
				if len(fields) > 1 && strings.EqualFold(fields[0], "/start") {
					payload = fields[1]
				}
				ctx = logger.WithChatID(ctx, u.Message.Chat.ID)
				log = logger.FromContext(ctx)
				log.Info("telegram update", "type", "message", "message_id", u.Message.MessageID, "text", u.Message.Text)
				event := bot.Event{BotID: botID, ChatID: u.Message.Chat.ID, Text: u.Message.Text, StartPayload: payload}
				if u.Message.From != nil {
					event.UserID, event.Username = u.Message.From.ID, u.Message.From.Username
				}
				if u.Message.Contact != nil {
					event.ContactPhone = u.Message.Contact.PhoneNumber
				}
				d := bot.Dispatcher{Messenger: activeMessenger}
				if len(dispatchers) > 0 {
					d = dispatchers[0]
					d.Messenger = activeMessenger
				}
				if err := d.Handle(ctx, event); err != nil {
					log.Error("telegram command failed", "error", err)
					http.Error(w, err.Error(), http.StatusInternalServerError)
					return
				}
			}
			w.WriteHeader(http.StatusOK)
			return
		}
		var file domain.TelegramFile
		if d := u.Message.Document; d != nil {
			ctx = logger.WithChatID(ctx, u.Message.Chat.ID)
			logger.FromContext(ctx).Info("telegram update", "type", "document", "message_id", u.Message.MessageID, "file_id", d.FileID)
			file = domain.TelegramFile{FileID: d.FileID, BotID: botID, Name: d.FileName, ContentType: d.MimeType, Size: d.FileSize}
		} else if len(u.Message.Photo) > 0 {
			p := u.Message.Photo[len(u.Message.Photo)-1]
			ctx = logger.WithChatID(ctx, u.Message.Chat.ID)
			logger.FromContext(ctx).Info("telegram update", "type", "photo", "message_id", u.Message.MessageID, "file_id", p.FileID)
			file = domain.TelegramFile{FileID: p.FileID, BotID: botID, Name: "telegram_photo_" + p.FileID + ".jpg", ContentType: "image/jpeg", Size: p.FileSize}
		} else if u.Message.Video != nil {
			v := u.Message.Video
			file = domain.TelegramFile{FileID: v.FileID, BotID: botID, Name: "telegram_video_" + v.FileID + ".mp4", ContentType: v.MimeType, Size: v.FileSize}
		} else {
			logger.FromContext(ctx).Info("telegram update", "type", "unsupported")
			// Acknowledge commands and other updates so Telegram does not retry them.
			w.WriteHeader(http.StatusOK)
			return
		}
		if ingest == nil {
			logger.FromContext(ctx).Warn("telegram media update unavailable", "type", "media")
			http.Error(w, "telegram ingest unavailable", http.StatusServiceUnavailable)
			return
		}
		a, err := ingest.IngestBotUpdate(r.Context(), botID, file)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if len(dispatchers) > 0 && activeMessenger != nil {
			event := bot.Event{BotID: botID, ChatID: u.Message.Chat.ID, MessageID: u.Message.MessageID, Media: &file, AssetID: a.ID, AssetTenantID: a.TenantID}
			if u.Message.From != nil {
				event.UserID, event.Username = u.Message.From.ID, u.Message.From.Username
			}
			d := dispatchers[0]
			d.Messenger = activeMessenger
			if err := d.Handle(ctx, event); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(a)
	}
}
