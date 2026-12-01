package bot

import (
	"context"
	"fmt"
	"strings"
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

type Event struct {
	ChatID       int64
	MessageID    int
	CallbackID   string
	CallbackData string
	Text         string
	StartPayload string
}

type Dispatcher struct{ Messenger Messenger }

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
	text, keyboard := Screen(intent)
	if e.CallbackID != "" && e.MessageID != 0 {
		return d.Messenger.EditMessage(ctx, e.ChatID, e.MessageID, text, keyboard)
	}
	return d.Messenger.SendMessage(ctx, e.ChatID, text, keyboard)
}

func Screen(intent Intent) (string, Keyboard) {
	switch intent {
	case IntentPricing:
		return "Here are the available plans. Choose an option to continue.", Keyboard{{{Text: "← Back to Menu", Data: "back"}}}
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
	default:
		return "Welcome to Taipan. What would you like to do?", mainKeyboard()
	}
}

func mainKeyboard() Keyboard {
	return Keyboard{{{Text: "View Pricing", Data: "pricing"}, {Text: "Get Started", Data: "get_started"}}, {{Text: "My Account", Data: "account"}, {Text: "Support", Data: "support"}}}
}
