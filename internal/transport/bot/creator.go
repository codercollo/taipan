package bot

func CreatorMediaScreen() (string, Keyboard) {
	return "Media received. Choose how viewers should access this post.", Keyboard{{{Text: "Public", Data: "access:public"}, {Text: "Subscribers", Data: "access:subscribers"}}, {{Text: "Pay per drop", Data: "access:pay_per_drop"}, {Text: "Tier", Data: "access:tier"}}}
}

func CreatorScreen(intent Intent) (string, Keyboard) {
	switch intent {
	case IntentPost:
		return "Send a photo, video, or document to create a protected post.", Keyboard{{{Text: "Pricing", Data: "pricing"}, {Text: "Back", Data: "back"}}}
	case IntentPricing:
		return "Creator pricing studio: subscriptions, tiers, drops, and coupons.", Keyboard{{{Text: "New Subscription", Data: "price:new:subscription"}, {Text: "New Drop", Data: "price:new:drop"}}, {{Text: "Net Preview", Data: "price:preview"}, {Text: "Back", Data: "back"}}}
	case IntentPayouts:
		return "Creator payouts and stats are read-only until you request a payout.", Keyboard{{{Text: "Request Payout", Data: "payout:request"}, {Text: "Back", Data: "back"}}}
	default:
		return Screen(intent)
	}
}
