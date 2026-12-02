package telegram

import (
	"context"
	"github.com/codercollo/taipan/internal/domain"
	"github.com/codercollo/taipan/internal/infra"
	"net/http"
	"net/http/httptest"
	"testing"
)

type credentialRepo struct {
	c   domain.TelegramBotCredentials
	err error
}

func (r credentialRepo) ResolveCredentials(context.Context, string) (domain.TelegramBotCredentials, error) {
	return r.c, r.err
}

func TestRegistryRoutesUsingRegisteredBotToken(t *testing.T) {
	var got string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got = r.URL.Path; _, _ = w.Write([]byte(`{"ok":true}`)) }))
	defer server.Close()
	key := []byte("01234567890123456789012345678901")
	encrypted, err := infra.Encrypt(key, []byte("registered-token"))
	if err != nil {
		t.Fatal(err)
	}
	r := Registry{Repo: credentialRepo{c: domain.TelegramBotCredentials{EncryptedToken: encrypted}}, Key: key, BaseURL: server.URL, Client: server.Client()}
	api, secret, err := r.ResolveMessenger(context.Background(), "bot-a")
	if err != nil || secret != "" {
		t.Fatalf("api=%v secret=%q err=%v", api, secret, err)
	}
	if err = api.SendMessage(context.Background(), 1, "hello", nil); err != nil {
		t.Fatal(err)
	}
	if got != "/botregistered-token/sendMessage" {
		t.Fatalf("path=%q", got)
	}
}

func TestRegistryRejectsMissingCredentials(t *testing.T) {
	r := Registry{Repo: credentialRepo{c: domain.TelegramBotCredentials{}}}
	if _, _, err := r.ResolveMessenger(context.Background(), "x"); err == nil {
		t.Fatal("expected decrypt failure")
	}
}
