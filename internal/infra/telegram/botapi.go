package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/codercollo/taipan/internal/domain"
	"github.com/codercollo/taipan/internal/transport/bot"
)

type BotAPI struct {
	BaseURL, Token string
	Client         *http.Client
}

type inlineKeyboard struct {
	InlineKeyboard [][]map[string]string `json:"inline_keyboard"`
}

func keyboardPayload(k bot.Keyboard) inlineKeyboard {
	out := inlineKeyboard{InlineKeyboard: make([][]map[string]string, len(k))}
	for i, row := range k {
		for _, button := range row {
			out.InlineKeyboard[i] = append(out.InlineKeyboard[i], map[string]string{"text": button.Text, "callback_data": button.Data})
		}
	}
	return out
}

func (b BotAPI) SendMessage(ctx context.Context, chatID int64, text string, keyboard bot.Keyboard) error {
	client := b.Client
	if client == nil {
		client = http.DefaultClient
	}
	payload, err := json.Marshal(map[string]any{"chat_id": chatID, "text": text, "reply_markup": keyboardPayload(keyboard)})
	if err != nil {
		return err
	}
	base := strings.TrimRight(b.BaseURL, "/")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("%s/bot%s/sendMessage", base, b.Token), strings.NewReader(string(payload)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("telegram sendMessage returned %s: %s", resp.Status, strings.TrimSpace(string(body)))
	}
	var result struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return err
	}
	if !result.OK {
		return fmt.Errorf("telegram sendMessage failed: %s", result.Description)
	}
	return nil
}

func (b BotAPI) EditMessage(ctx context.Context, chatID int64, messageID int, text string, keyboard bot.Keyboard) error {
	return b.callJSON(ctx, "editMessageText", map[string]any{"chat_id": chatID, "message_id": messageID, "text": text, "reply_markup": keyboardPayload(keyboard)})
}

func (b BotAPI) AnswerCallback(ctx context.Context, callbackID string) error {
	return b.callJSON(ctx, "answerCallbackQuery", map[string]any{"callback_query_id": callbackID})
}

func (b BotAPI) SetMyCommands(ctx context.Context) error {
	commands := []map[string]string{{"command": "start", "description": "Open the Taipan menu"}, {"command": "pricing", "description": "View plans and pricing"}, {"command": "support", "description": "Get help from Taipan"}}
	return b.callJSON(ctx, "setMyCommands", map[string]any{"commands": commands})
}

func (b BotAPI) callJSON(ctx context.Context, method string, body any) error {
	client := b.Client
	if client == nil {
		client = http.DefaultClient
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return err
	}
	base := strings.TrimRight(b.BaseURL, "/")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("%s/bot%s/%s", base, b.Token, method), strings.NewReader(string(payload)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("telegram %s returned %s: %s", method, resp.Status, strings.TrimSpace(string(body)))
	}
	var result struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return err
	}
	if !result.OK {
		return fmt.Errorf("telegram %s failed: %s", method, result.Description)
	}
	return nil
}

func (b BotAPI) Download(ctx context.Context, file domain.TelegramFile) (io.ReadCloser, error) {
	client := b.Client
	if client == nil {
		client = http.DefaultClient
	}
	base := strings.TrimRight(b.BaseURL, "/")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/bot%s/getFile?file_id=%s", base, b.Token, file.FileID), nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var result struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
		Result      struct {
			FilePath string `json:"file_path"`
		} `json:"result"`
	}
	if err = json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, err
	}
	if !result.OK || result.Result.FilePath == "" {
		return nil, fmt.Errorf("telegram getFile failed: %s", result.Description)
	}
	download, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/file/bot%s/%s", base, b.Token, result.Result.FilePath), nil)
	if err != nil {
		return nil, err
	}
	dr, err := client.Do(download)
	if err != nil {
		return nil, err
	}
	if dr.StatusCode < 200 || dr.StatusCode >= 300 {
		dr.Body.Close()
		return nil, fmt.Errorf("telegram file download returned %s", dr.Status)
	}
	return dr.Body, nil
}
