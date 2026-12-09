package notify

import (
	"bytes"
	"fmt"
	"text/template"
)

// Transactional templates live in code and are reviewed like code (messaging-marketing.md §3.3).
// Marketing content comes from template_versions instead.
var codeTemplates = map[string]map[string]string{
	"otp": {
		"sms":   "Your TechShop code is {{.code}}. It expires in 10 minutes. Never share it — TechShop will never call to ask for it.",
		"email": "Your TechShop sign-in code is {{.code}}. It expires in 10 minutes.",
	},
	"new_device": {
		"push":  "New sign-in to your TechShop account from {{.device}}. Not you? Secure your account.",
		"email": "New sign-in to your TechShop account from {{.device}}. If this wasn't you, change your password and sign out other devices.",
	},
	"session_reuse": {
		"push":  "We signed out a device because an old sign-in token was reused. Check your recent activity.",
		"email": "We signed out a device because an old sign-in token was reused, which can mean it was stolen.",
	},
	"staff_invite":     {"email": "You've been invited to the TechShop Staff portal. Set your password and authenticator: {{.link}} (expires in 72 hours)."},
	"password_changed": {"email": "Your TechShop password was changed. All other devices were signed out."},
	"order_confirmed": {
		"push":  "Order {{.order}} is confirmed. We'll tell you when it ships.",
		"sms":   "TechShop: order {{.order}} is confirmed. Total {{.total}}.",
		"email": "Thanks {{.firstName}}! Order {{.order}} is confirmed. Total {{.total}}.",
	},
	"order_review": {
		"push":   "We're confirming order {{.order}}. This usually takes under 2 hours; we'll tell you when it's on its way.",
		"in_app": "We're confirming order {{.order}}. This usually takes under 2 hours; we'll tell you when it's on its way.",
	},
	"order_shipped": {
		"push": "{{.order}} is on its way.",
		"sms":  "TechShop: {{.order}} is on its way. Track it in the app.",
	},
	"delivery_code": {
		"sms":  "Your TechShop delivery code for {{.order}} is {{.code}}. Give it to the rider only when you have your parcel.",
		"push": "Your delivery code for {{.order}} is {{.code}}.",
	},
	"car_viewing_requested":  {"sms": "TechShop Cars: we got your request {{.ref}} to see the {{.car}} on {{.date}}, {{.slot}}. We'll call you to confirm the time."},
	"car_viewing_confirmed":  {"sms": "TechShop Cars: your viewing {{.ref}} of the {{.car}} is confirmed for {{.date}}, {{.slot}}. Bring a valid ID."},
	"car_viewing_cancelled":  {"sms": "TechShop Cars: sorry, viewing {{.ref}} of the {{.car}} is cancelled. The car may no longer be available. See other cars on TechShop."},
	"car_financing_received": {"sms": "TechShop Cars: thanks for asking about financing for the {{.car}}. We'll call you to talk through the options."},
	"pos_receipt":            {"sms": "Thank you for shopping at TechShop {{.store}}. Receipt {{.order}}: {{.total}} paid by {{.tender}}. Keep this text with your warranty."},
	"order_delivered":        {"push": "{{.order}} was delivered. Enjoy! How was it? Leave a review."},
	"order_cancelled":        {"push": "{{.order}} was cancelled: {{.reason}}. Any payment will be refunded.", "sms": "TechShop: {{.order}} was cancelled. Any payment will be refunded."},
	"refund_processed":       {"push": "We've refunded {{.amount}} for {{.order}}.", "email": "We've refunded {{.amount}} for {{.order}}. It can take 3-5 working days to reach you."},
	"payment_partial":        {"sms": "TechShop: we received {{.received}} for {{.order}}. Please send the remaining {{.remaining}} to the same account."},
	"seller_new_order":       {"push": "New order {{.order}}: accept it within 24 hours.", "email": "You have a new order {{.order}}. Accept it within 24 hours in Seller Centre."},
	"seller_parcel_received": {"push": "We've received your parcel for order {{.order}} at the TechShop hub. We'll deliver it from here.", "in_app": "We've received your parcel for order {{.order}} at the TechShop hub. We'll deliver it from here."},
	"business_invite":        {"sms": "{{.inviter}} invited you to buy for {{.business}} on TechShop Wholesale as {{.role}}. Accept within 7 days: {{.link}}", "email": "{{.inviter}} invited you to buy for {{.business}} on TechShop Wholesale as {{.role}}. Accept within 7 days: {{.link}}"},
	"business_verified":      {"email": "{{.business}} is verified on TechShop Wholesale. You can now see trade prices, request quotes and apply for credit.", "push": "{{.business}} is verified. Trade prices are on.", "in_app": "{{.business}} is verified. You can now see trade prices, request quotes and apply for credit."},
	"business_rejected":      {"email": "We couldn't verify {{.business}} on TechShop Wholesale: {{.reason}}. Reply to this email or use the contact form if you think this is wrong.", "in_app": "We couldn't verify {{.business}}: {{.reason}}"},
	"business_suspended":     {"email": "The TechShop Wholesale account for {{.business}} is suspended: {{.reason}}. Contact your account manager.", "in_app": "{{.business}} is suspended: {{.reason}}"},
	"seller_invite":          {"sms": "{{.inviter}} invited you to help run {{.shop}} on TechShop as {{.role}}. Accept within 7 days: {{.link}}", "email": "{{.inviter}} invited you to help run {{.shop}} on TechShop Seller Centre as {{.role}}. Accept within 7 days: {{.link}}"},
	"seller_kyc_result":      {"email": "Your TechShop seller application was {{.result}}. {{.note}}"},
	"payout_sent":            {"email": "We've sent {{.amount}} to your bank account ending {{.last4}}.", "push": "Payout of {{.amount}} sent."},
	"payout_failed":          {"email": "We couldn't pay {{.amount}} to your bank account: {{.reason}}. Please update your bank details."},
	"quote_sent":             {"email": "Your TechShop quote {{.quote}} is ready: {{.total}} including VAT and delivery, valid until {{.until}}. Sign in to TechShop Wholesale to accept it.", "sms": "TechShop: quote {{.quote}} is ready, {{.total}}, valid until {{.until}}. Sign in to TechShop Wholesale to accept it.", "push": "Quote {{.quote}} is ready: {{.total}}.", "in_app": "Quote {{.quote}} is ready: {{.total}}, valid until {{.until}}."},
	"quote_closed":           {"email": "We can't quote for {{.quote}}: {{.reason}}. Reply to this email if you'd like to discuss alternatives.", "sms": "TechShop: we can't quote for {{.quote}}: {{.reason}}", "push": "We can't quote for {{.quote}}.", "in_app": "We can't quote for {{.quote}}: {{.reason}}"},
	"credit_approved":        {"email": "Credit terms for {{.business}} are approved: {{.limit}}, {{.term}} days to pay each invoice. Choose \"Pay on account\" at checkout.", "push": "Credit approved: {{.limit}}, {{.term}} days.", "in_app": "Credit approved for {{.business}}: {{.limit}}, {{.term}} days to pay each invoice."},
	"credit_declined":        {"email": "We couldn't approve the credit request for {{.business}}: {{.reason}}. Your account manager can talk you through it.", "in_app": "Credit request not approved: {{.reason}}"},
	"credit_status":          {"email": "The credit line for {{.business}} is now {{.status}}. {{.reason}}", "push": "Your credit line is now {{.status}}.", "in_app": "Credit line now {{.status}}. {{.reason}}"},
	"b2b_order_approval":     {"push": "Order {{.order}} ({{.total}}) needs your approval.", "in_app": "Order {{.order}} for {{.total}} is above the buyer's limit and needs your approval within 24 hours."},
	"b2b_order_approved":     {"push": "Order {{.order}} was approved.", "in_app": "Order {{.order}} ({{.total}}) was approved. If it isn't on account, pay from the order page."},
	"b2b_order_rejected":     {"push": "Order {{.order}} wasn't approved.", "in_app": "Order {{.order}} ({{.total}}) wasn't approved: {{.reason}}"},
	"invoice_issued":         {"email": "Invoice {{.invoice}} for order {{.order}}: {{.amount}}, due {{.due}}. Download it from TechShop Wholesale › Invoices.", "in_app": "Invoice {{.invoice}} ({{.amount}}) is due {{.due}}."},
	"invoice_paid":           {"email": "Tax invoice {{.invoice}} for order {{.order}} ({{.amount}}, paid). Download it from TechShop Wholesale › Invoices.", "in_app": "Tax invoice {{.invoice}} for order {{.order}} is ready."},
	"invoice_due":            {"email": "Reminder: invoice {{.invoice}} has {{.amount}} to pay by {{.due}}.", "push": "Invoice {{.invoice}}: {{.amount}} due {{.due}}.", "in_app": "Invoice {{.invoice}}: {{.amount}} due {{.due}}."},
	"invoice_overdue":        {"email": "Invoice {{.invoice}} is {{.days}} days overdue: {{.amount}} was due on {{.due}}. Please pay to keep your credit active.", "push": "Invoice {{.invoice}} is overdue ({{.amount}}).", "in_app": "Invoice {{.invoice}} is {{.days}} days overdue: {{.amount}}."},
	"payment_received":       {"email": "We've received {{.amount}} from {{.business}}, applied to {{.invoices}}. Thank you.", "push": "Payment of {{.amount}} received.", "in_app": "Payment of {{.amount}} received and applied to {{.invoices}}."},
	"credit_note_issued":     {"email": "We've issued a credit of {{.amount}} to {{.business}}, applied to {{.invoices}}.", "in_app": "Credit of {{.amount}} applied to {{.invoices}}."},
	"ticket_reply":           {"email": "There's a new reply on your TechShop ticket {{.ref}}. Read it in your account under Help › My tickets.", "push": "New reply on ticket {{.ref}}.", "in_app": "TechShop support replied on ticket {{.ref}}."},
	"ticket_received":        {"email": "Hi {{.name}}, we've got your message (ticket {{.ref}}). We reply within 24 hours, sooner for payment problems.", "sms": "TechShop: we've got your message. Ticket {{.ref}}. We reply within 24 hours."},
	"ticket_reply_contact":   {"email": "{{.body}}\n\nTechShop support, ticket {{.ref}}. To reply, use the contact form and mention {{.ref}}.", "sms": "TechShop support (ticket {{.ref}}): {{.body}}"},
	"trade_in_update":        {"push": "Trade-in {{.ref}}: {{.status}}.", "in_app": "Trade-in {{.ref}}: {{.status}}."},
	"warranty_update":        {"push": "Warranty claim {{.ref}}: {{.status}}.", "in_app": "Warranty claim {{.ref}}: {{.status}}."},
	"return_update":          {"push": "Return {{.ref}}: {{.status}}.", "email": "Your return {{.ref}} is now {{.status}}."},
	"rider_new_job":          {"push": "New delivery job {{.order}} in {{.zone}}."},
	"viewing_confirmed":      {"sms": "TechShop: your viewing of {{.car}} is booked for {{.date}} ({{.slot}})."},
	"campaign":               {"email": "{{.body}}", "sms": "{{.body}} Reply STOP to opt out.", "push": "{{.body}}"},
	"journey":                {"email": "{{.body}}", "push": "{{.body}}", "sms": "{{.body}} Reply STOP to opt out."},
	"back_in_stock":          {"push": "{{.product}} is back in stock.", "email": "Good news: {{.product}} is back in stock."},
}

// Render fills a code template for a channel.
func Render(key, channel string, data map[string]any) (string, error) {
	byChannel, ok := codeTemplates[key]
	if !ok {
		return "", fmt.Errorf("notify: unknown template %q", key)
	}
	src, ok := byChannel[channel]
	if !ok {
		return "", fmt.Errorf("notify: template %q has no %s version", key, channel)
	}
	t, err := template.New(key).Option("missingkey=zero").Parse(src)
	if err != nil {
		return "", err
	}
	var b bytes.Buffer
	if err := t.Execute(&b, data); err != nil {
		return "", err
	}
	return b.String(), nil
}

// HasChannel reports whether a code template exists for a channel.
func HasChannel(key, channel string) bool { _, ok := codeTemplates[key][channel]; return ok }
