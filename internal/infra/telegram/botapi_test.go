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
