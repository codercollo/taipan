package telegram

import (
	"context"
	"fmt"
	"io"
	"net/http"

	"github.com/codercollo/taipan/internal/domain"
	"github.com/codercollo/taipan/internal/infra"
	"github.com/codercollo/taipan/internal/transport/bot"
)

type Registry struct {
	Repo    domain.SecureTelegramBotRegistry
	Key     []byte
	BaseURL string
	Client  *http.Client
}

// The webhook handler resolves a concrete BotAPI before dispatching. These
// methods keep Registry assignable to bot.Messenger for callers that provide a
// resolver-aware messenger; direct calls should use ResolveMessenger so the
// bot ID is explicit and cannot accidentally select the wrong tenant bot.
func (r Registry) SendMessage(context.Context, int64, string, bot.Keyboard) error {
	return fmt.Errorf("telegram bot registry requires an explicit bot id")
}

func (r Registry) EditMessage(context.Context, int64, int, string, bot.Keyboard) error {
	return fmt.Errorf("telegram bot registry requires an explicit bot id")
}

func (r Registry) AnswerCallback(context.Context, string) error {
	return fmt.Errorf("telegram bot registry requires an explicit bot id")
}

func (r Registry) resolve(ctx context.Context, botID string) (BotAPI, string, error) {
	if r.Repo == nil {
		return BotAPI{}, "", fmt.Errorf("telegram bot registry is unavailable")
	}
	c, err := r.Repo.ResolveCredentials(ctx, botID)
	if err != nil {
		return BotAPI{}, "", err
	}
	token, err := infra.Decrypt(r.Key, c.EncryptedToken)
	if err != nil {
		return BotAPI{}, "", fmt.Errorf("telegram bot credentials unavailable")
	}
	return BotAPI{BaseURL: r.BaseURL, Token: string(token), Client: r.Client}, c.WebhookSecret, nil
}
func (r Registry) ResolveMessenger(ctx context.Context, botID string) (bot.Messenger, string, error) {
	api, secret, err := r.resolve(ctx, botID)
	return api, secret, err
}
func (r Registry) Download(ctx context.Context, file domain.TelegramFile) (io.ReadCloser, error) {
	api, _, err := r.resolve(ctx, file.BotID)
	if err != nil {
		return nil, err
	}
	return api.Download(ctx, file)
}

var _ domain.TelegramFileProvider = Registry{}
var _ bot.Messenger = Registry{}
