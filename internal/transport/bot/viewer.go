package bot

func ViewerScreen(link DeepLink, intent Intent) (string, Keyboard) {
	if link.Kind == "post" {
		return "Locked post preview. Unlock it with a one-tap checkout.", Keyboard{{{Text: "Have a Coupon?", Data: "coupon"}}, {{Text: "Pay with M-Pesa", Data: "checkout:payhero"}, {Text: "Pay with Crypto", Data: "checkout:nowpayments"}}}
	}
	return "Storefront ready. Choose a plan or drop to unlock content.", Keyboard{{{Text: "View Pricing", Data: "pricing"}, {Text: "My Account", Data: "account"}}, {{Text: "Support", Data: "support"}}}
}
