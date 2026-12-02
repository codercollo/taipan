package bot

func MasterScreen(intent Intent) (string, Keyboard) {
	switch intent {
	case IntentStart, IntentGetStarted:
		return "Welcome to Taipan Studio. Your shared-bot creator workspace is ready. Trial includes 7 days and 3 posts.", Keyboard{{{Text: "Create a Post", Data: "post"}, {Text: "Pricing", Data: "pricing"}}, {{Text: "How It Works", Data: "how_it_works"}, {Text: "Connect Custom Bot", Data: "connect_bot"}}, {{Text: "Save", Data: "save"}, {Text: "Refer", Data: "refer"}}}
	case IntentConnectBot:
		return "Connect a custom BotFather bot on Pro or Business. Send its token to validate it with Telegram getMe.", Keyboard{{{Text: "View Plans", Data: "pricing"}, {Text: "Back", Data: "back"}}}
	default:
		return Screen(intent)
	}
}
