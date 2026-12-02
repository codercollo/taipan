package telegram

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/codercollo/taipan/internal/domain"
	"github.com/codercollo/taipan/internal/transport/bot"
)

func TestBotAPIDownloadsResolvedFile(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/botTOKEN/getFile" {
			_, _ = w.Write([]byte(`{"ok":true,"result":{"file_path":"documents/a.jpg"}}`))
			return
		}
		if r.URL.Path == "/file/botTOKEN/documents/a.jpg" {
			_, _ = w.Write([]byte("media"))
			return
		}
		http.NotFound(w, r)
	}))
	defer s.Close()
	r, err := (BotAPI{BaseURL: s.URL, Token: "TOKEN", Client: s.Client()}).Download(context.Background(), domain.TelegramFile{FileID: "f1"})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(r)
	r.Close()
	if string(b) != "media" {
		t.Fatalf("body=%q", b)
	}
}

func TestBotAPISendsMessage(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/botTOKEN/sendMessage" {
			t.Fatalf("request=%s %s", r.Method, r.URL.Path)
		}
		var body struct {
			ChatID int64  `json:"chat_id"`
			Text   string `json:"text"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body.ChatID != 42 || body.Text != "hello" {
			t.Fatalf("body=%+v", body)
		}
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":1}}`))
	}))
	defer s.Close()

	if err := (BotAPI{BaseURL: s.URL, Token: "TOKEN", Client: s.Client()}).SendMessage(context.Background(), 42, "hello", bot.Keyboard{{{Text: "Pricing", Data: "pricing"}}}); err != nil {
		t.Fatal(err)
	}
}

func TestBotAPISurfacesSendMessageFailure(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"ok":false,"description":"chat not found"}`))
	}))
	defer s.Close()

	if err := (BotAPI{BaseURL: s.URL, Token: "TOKEN", Client: s.Client()}).SendMessage(context.Background(), 42, "hello", nil); err == nil {
		t.Fatal("expected sendMessage error")
	}
}

func TestBotAPIMediaAndBotProvisioning(t *testing.T) {
	seen := map[string]bool{}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen[r.URL.Path] = true
		if r.URL.Path == "/botTOKEN/getMe" {
			_, _ = w.Write([]byte(`{"ok":true,"result":{"id":9,"username":"taipan_bot"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer s.Close()
	b := BotAPI{BaseURL: s.URL, Token: "TOKEN", Client: s.Client()}
	identity, err := b.GetMe(context.Background())
	if err != nil || identity.Username != "taipan_bot" {
		t.Fatalf("identity=%+v err=%v", identity, err)
	}
	if err = b.SetWebhook(context.Background(), "https://example/webhook", "secret"); err != nil {
		t.Fatal(err)
	}
	if err = b.SendPhoto(context.Background(), 42, "file", "caption", bot.Keyboard{{{Text: "Buy", Data: "buy"}}}, true); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/botTOKEN/getMe", "/botTOKEN/setWebhook", "/botTOKEN/sendPhoto"} {
		if !seen[path] {
			t.Errorf("missing %s", path)
		}
	}
}
