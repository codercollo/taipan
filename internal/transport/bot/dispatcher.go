package bot

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/codercollo/taipan/internal/domain"
	"github.com/codercollo/taipan/internal/platform/logger"
	"github.com/codercollo/taipan/internal/service"
)

type Intent string

const (
	IntentStart      Intent = "start"
	IntentPricing    Intent = "pricing"
	IntentGetStarted Intent = "get_started"
	IntentAccount    Intent = "account"
	IntentSupport    Intent = "support"
	IntentHowItWorks Intent = "how_it_works"
	IntentHelp       Intent = "help"
	IntentBack       Intent = "back"
	IntentDemo       Intent = "demo"
	IntentRefer      Intent = "refer"
	IntentPost       Intent = "post"
	IntentPayouts    Intent = "payouts"
	IntentSave       Intent = "save"
	IntentConnectBot Intent = "connect_bot"
	IntentCheckout   Intent = "checkout"
	IntentUnknown    Intent = "unknown"
)

type Button struct {
	Text string `json:"text"`
	Data string `json:"callback_data"`
}
type Keyboard [][]Button

type Messenger interface {
	SendMessage(context.Context, int64, string, Keyboard) error
	EditMessage(context.Context, int64, int, string, Keyboard) error
	AnswerCallback(context.Context, string) error
}

type MediaMessenger interface {
	SendPhoto(context.Context, int64, string, string, Keyboard, bool) error
	SendVideo(context.Context, int64, string, string, Keyboard, bool) error
	SendDocument(context.Context, int64, string, string, Keyboard, bool) error
}

type Event struct {
	BotID         string
	UserID        int64
	Username      string
	ChatID        int64
	MessageID     int
	CallbackID    string
	CallbackData  string
	Text          string
	StartPayload  string
	Media         *domain.TelegramFile
	AssetID       string
	AssetTenantID string
	ContactPhone  string
	IsMaster      bool
}

type Dispatcher struct {
	Messenger         Messenger
	Tenant            *service.TenantService
	Content           *service.ContentService
	Delivery          *service.ContentDeliveryService
	Billing           *service.BillingService
	Access            *service.AccessService
	Payouts           *service.PayoutService
	MasterBotID       string
	MasterBotUsername string
	Sessions          domain.BotSessionRepository
}

type DeepLink struct{ Kind, Value string }

func ParseDeepLink(payload string) DeepLink {
	payload = strings.TrimSpace(payload)
	for _, prefix := range []string{"c_", "post_", "refer_"} {
		if strings.HasPrefix(strings.ToLower(payload), prefix) && len(payload) > len(prefix) {
			return DeepLink{Kind: strings.TrimSuffix(prefix, "_"), Value: payload[len(prefix):]}
		}
	}
	return DeepLink{}
}

func Normalize(text, callbackData, startPayload string) Intent {
	value := strings.TrimSpace(callbackData)
	if value == "" {
		value = strings.TrimSpace(text)
	}
	fields := strings.Fields(strings.ToLower(value))
	if len(fields) == 0 && strings.TrimSpace(startPayload) != "" {
		fields = strings.Fields(strings.ToLower(startPayload))
	}
	if len(fields) == 0 {
		return IntentStart
	}
	command := strings.TrimPrefix(fields[0], "/")
	if strings.HasPrefix(command, "checkout:") {
		return IntentCheckout
	}
	if at := strings.IndexByte(command, '@'); at >= 0 {
		command = command[:at]
	}
	switch command {
	case "start":
		if len(fields) > 1 {
			return Normalize(fields[1], "", "")
		}
		if strings.TrimSpace(startPayload) != "" {
			return Normalize(startPayload, "", "")
		}
		return IntentStart
	case "pricing", "prices", "plans", "cost":
		return IntentPricing
	case "get_started", "get-started", "begin", "join":
		return IntentGetStarted
	case "account", "me", "profile":
		return IntentAccount
	case "support", "help", "human":
		return IntentSupport
	case "how", "how_it_works", "how-it-works":
		return IntentHowItWorks
	case "back", "menu", "home":
		return IntentBack
	case "demo":
		return IntentDemo
	case "refer", "referral":
		return IntentRefer
	case "post":
		return IntentPost
	case "payouts", "payout":
		return IntentPayouts
	case "save":
		return IntentSave
	case "connect_bot", "connect-bot", "bot":
		return IntentConnectBot
	case "checkout", "payhero", "nowpayments", "crypto":
		return IntentCheckout
	default:
		return IntentUnknown
	}
}

func (d Dispatcher) Handle(ctx context.Context, e Event) error {
	if d.Messenger == nil {
		return fmt.Errorf("telegram messenger is required")
	}
	if e.CallbackID != "" {
		if err := d.Messenger.AnswerCallback(ctx, e.CallbackID); err != nil {
			return err
		}
	}
	intent := Normalize(e.Text, e.CallbackData, e.StartPayload)
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(e.CallbackData)), "checkout:") {
		intent = IntentCheckout
	}
	deepLink := ParseDeepLink(e.StartPayload)
	if deepLink.Kind == "post" || deepLink.Kind == "c" {
		intent = IntentPricing
	}
	log := logger.FromContext(ctx).With(slog.Int64("chat_id", e.ChatID), slog.String("intent", string(intent)), slog.String("start_payload", e.StartPayload))
	text, keyboard := Screen(intent)
	if d.Sessions != nil && e.BotID != "" && e.ChatID != 0 {
		step := ""
		if strings.HasPrefix(e.CallbackData, "access:") {
			step = "post_access"
		}
		if strings.HasPrefix(e.CallbackData, "price:") {
			step = "price_input"
		}
		if intent == IntentConnectBot {
			step = "connect_bot_token"
		}
		if intent == IntentCheckout {
			step = "checkout_phone_or_invoice"
		}
		if e.AssetID != "" {
			_ = d.Sessions.Upsert(ctx, domain.BotSession{BotID: e.BotID, ChatID: e.ChatID, UserID: e.UserID, TenantID: e.AssetTenantID, Step: "post_access", Payload: map[string]any{"asset_id": e.AssetID, "tenant_id": e.AssetTenantID}, UpdatedAt: time.Now().UTC()})
		}
		if intent == IntentBack {
			_ = d.Sessions.Clear(ctx, e.BotID, e.ChatID)
		}
		if step != "" && !strings.HasPrefix(e.CallbackData, "access:") {
			_ = d.Sessions.Upsert(ctx, domain.BotSession{BotID: e.BotID, ChatID: e.ChatID, UserID: e.UserID, Step: step, UpdatedAt: time.Now().UTC()})
		}
	}
	if d.Content != nil && d.Sessions != nil && e.BotID != "" && e.ChatID != 0 && strings.HasPrefix(e.CallbackData, "access:") {
		if session, err := d.Sessions.Get(ctx, e.BotID, e.ChatID); err == nil {
			access := domain.AccessType(strings.TrimPrefix(e.CallbackData, "access:"))
			if access == domain.AccessPayPerDrop {
				_ = d.Sessions.Upsert(ctx, domain.BotSession{BotID: e.BotID, ChatID: e.ChatID, UserID: e.UserID, TenantID: session.TenantID, Step: "post_price", Payload: session.Payload, UpdatedAt: time.Now().UTC()})
				text, keyboard = "Send the price in minor currency units (for example 500 for KES 5.00).", Keyboard{{{Text: "Back", Data: "back"}}}
			} else if assetID, ok := session.Payload["asset_id"].(string); ok && assetID != "" {
				post, createErr := d.Content.CreatePost(ctx, domain.Post{TenantID: session.TenantID, AssetID: assetID, AccessType: access})
				if createErr == nil {
					text, keyboard = sharePostMessage(post.ID, d.MasterBotUsername)
				}
			}
		}
	}
	if d.Content != nil && d.Sessions != nil && e.Text != "" && e.BotID != "" && e.ChatID != 0 {
		if session, err := d.Sessions.Get(ctx, e.BotID, e.ChatID); err == nil && session.Step == "post_price" {
			if price, parseErr := strconv.ParseInt(strings.TrimSpace(e.Text), 10, 64); parseErr == nil && price > 0 {
				if assetID, ok := session.Payload["asset_id"].(string); ok {
					post, createErr := d.Content.CreatePost(ctx, domain.Post{TenantID: session.TenantID, AssetID: assetID, AccessType: domain.AccessPayPerDrop, PriceMinor: &price})
					if createErr == nil {
						text, keyboard = sharePostMessage(post.ID, d.MasterBotUsername)
						_ = d.Sessions.Clear(ctx, e.BotID, e.ChatID)
					}
				}
			}
		}
	}
	isMaster := e.IsMaster || (d.MasterBotID != "" && d.MasterBotID == e.BotID)
	if isMaster {
		text, keyboard = MasterScreen(intent)
		if intent == IntentStart && d.Tenant != nil && e.UserID != 0 {
			name := e.Username
			tenant, plan, err := d.Tenant.Onboard(ctx, fmt.Sprintf("%d", e.UserID), name)
			if err == nil {
				username := strings.TrimPrefix(d.MasterBotUsername, "@")
				if username == "" {
					username = "taipan"
				}
				text = fmt.Sprintf("Welcome to Taipan Studio. Trial activated for 7 days.\n\nShare: https://t.me/%s?start=c_%s\nPlan: %s", username, tenant.ID, plan.PlanID)
			}
		}
	}
	if deepLink.Kind != "" {
		text, keyboard = ViewerScreen(deepLink, intent)
	}
	if e.Media != nil {
		text, keyboard = CreatorMediaScreen()
	}
	if deepLink.Kind == "c" {
		text = "Welcome to this Taipan storefront. Choose an option below.\n\nTenant: " + deepLink.Value
	}
	if deepLink.Kind == "post" {
		text = "This post is ready to unlock. Choose a payment option below.\n\nPost: " + deepLink.Value
	}
	log.Info("telegram dispatch", "screen", string(intent), "action", "reply")
	if e.CallbackID != "" && e.MessageID != 0 {
		log.Info("telegram reply", "method", "EditMessage")
		return d.Messenger.EditMessage(ctx, e.ChatID, e.MessageID, text, keyboard)
	}
	log.Info("telegram reply", "method", "SendMessage")
	return d.Messenger.SendMessage(ctx, e.ChatID, text, keyboard)
}

func sharePostMessage(postID, username string) (string, Keyboard) {
	username = strings.TrimPrefix(username, "@")
	if username == "" {
		username = "taipan"
	}
	return fmt.Sprintf("Post published. Share: https://t.me/%s?start=post_%s", username, postID), Keyboard{{{Text: "View Post", Data: "post_" + postID}}}
}

func Screen(intent Intent) (string, Keyboard) {
	switch intent {
	case IntentPricing:
		return "Here are the available plans. Choose an option to continue.", Keyboard{{{Text: "Pay with M-Pesa", Data: "checkout:payhero"}, {Text: "Pay with Crypto", Data: "checkout:nowpayments"}}, {{Text: "Back to Menu", Data: "back"}}}
	case IntentGetStarted:
		return "Great — let’s get you started. Choose what you need.", Keyboard{{{Text: "View Pricing", Data: "pricing"}, {Text: "How It Works", Data: "how_it_works"}}, {{Text: "My Account", Data: "account"}, {Text: "Support", Data: "support"}}, {{Text: "← Back to Menu", Data: "back"}}}
	case IntentAccount:
		return "Your account area is ready. Choose an option below.", Keyboard{{{Text: "View Pricing", Data: "pricing"}, {Text: "Support", Data: "support"}}, {{Text: "← Back to Menu", Data: "back"}}}
	case IntentSupport:
		return "Tell us what you need help with and our team will get back to you.", Keyboard{{{Text: "← Back to Menu", Data: "back"}}}
	case IntentHowItWorks:
		return "Choose a plan, share your content, and viewers unlock access through secure payments.", Keyboard{{{Text: "Get Started", Data: "get_started"}, {Text: "View Pricing", Data: "pricing"}}, {{Text: "← Back to Menu", Data: "back"}}}
	case IntentHelp:
		return "Tap an option below — you can also type pricing, support, or account.", mainKeyboard()
	case IntentUnknown:
		return "I can help with that. Choose an option below or type pricing, support, or account.", mainKeyboard()
	case IntentDemo:
		return "Taipan lets you publish a protected storefront in under a minute.", Keyboard{{{Text: "Get Started", Data: "get_started"}, {Text: "View Pricing", Data: "pricing"}}}
	case IntentRefer:
		return "Share your Taipan link and earn ledger-backed referral credits.", Keyboard{{{Text: "View Account", Data: "account"}, {Text: "Back to Menu", Data: "back"}}}
	case IntentSave:
		return "Compare Taipan's yearly fee with other creator platforms from your plan dashboard.", Keyboard{{{Text: "View Pricing", Data: "pricing"}, {Text: "Back to Menu", Data: "back"}}}
	case IntentPost:
		return "Send a photo, video, or document to create a post.", Keyboard{{{Text: "View Pricing", Data: "pricing"}, {Text: "Back to Menu", Data: "back"}}}
	case IntentPayouts:
		return "Your payout balance and recent payout activity are available here.", Keyboard{{{Text: "Back to Menu", Data: "back"}}}
	case IntentConnectBot:
		return "Connect a custom BotFather bot on Pro or Business. Send its token to continue.", Keyboard{{{Text: "View Pricing", Data: "pricing"}, {Text: "Back to Menu", Data: "back"}}}
	case IntentCheckout:
		return "Checkout started. Choose M-Pesa or crypto and follow the secure payment prompt.", Keyboard{{{Text: "Pay with M-Pesa", Data: "checkout:payhero"}, {Text: "Pay with Crypto", Data: "checkout:nowpayments"}}, {{Text: "Back to Menu", Data: "back"}}}
	default:
		return "Welcome to Taipan. What would you like to do?", mainKeyboard()
	}
}

func mainKeyboard() Keyboard {
	return Keyboard{{{Text: "View Pricing", Data: "pricing"}, {Text: "Get Started", Data: "get_started"}}, {{Text: "My Account", Data: "account"}, {Text: "Support", Data: "support"}}}
}
