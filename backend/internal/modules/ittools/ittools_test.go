package ittools

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/dprince-03/techshop/backend/internal/platform/config"
)

func TestIntegrationsNeverShowSecrets(t *testing.T) {
	c := &config.Config{
		PaymentsEnabledProviders: []string{"paystack", "opay"},
		PaystackSecretKey:        "sk_live_SECRET_paystack_value",
		OPayPublicKey:            "OPAY_PUBLIC_VALUE",
		SMSProvider:              "termii", TermiiAPIKey: "TERMII_SECRET_VALUE", TermiiSenderID: "TechShop",
		EmailProvider: "log", PushProvider: "expo", StorageProvider: "s3",
		S3AccessKeyID: "AKIA_SECRET_VALUE", S3SecretAccessKey: "S3_SECRET_VALUE",
		KMSProvider: "aws", KYCProvider: "manual", CarrierProvider: "fake",
		RecsAPIURL: "http://recs:8000", RecsAPIToken: "RECS_SECRET_VALUE",
	}
	got := Integrations(c)
	raw, _ := json.Marshal(got)
	for _, secret := range []string{"SECRET", "OPAY_PUBLIC_VALUE", "recs:8000"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("integration report leaks %q: %s", secret, raw)
		}
	}
	by := map[string]Integration{}
	for _, i := range got {
		by[i.Name] = i
	}
	cases := []struct {
		name, mode string
		configured bool
	}{
		{"Paystack", "live", true},
		{"OPay", "live", false},               // secret key missing
		{"Moniepoint (Monnify)", "off", true}, // not enabled
		{"SMS", "live", true},
		{"Email", "fake", true},
		{"Push", "live", false}, // no Expo token
		{"Identity checks", "live", true},
		{"Delivery carrier", "fake", true},
		{"Recommender results", "live", true},
	}
	for _, c := range cases {
		i := by[c.name]
		if i.Mode != c.mode || i.Configured != c.configured {
			t.Errorf("%s: mode %s configured %v; want %s %v", c.name, i.Mode, i.Configured, c.mode, c.configured)
		}
	}
}
