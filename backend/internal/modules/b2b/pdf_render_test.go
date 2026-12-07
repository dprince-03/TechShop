package b2b

import (
	"os"
	"testing"
	"time"

	"github.com/dprince-03/techshop/backend/internal/platform/config"
	"github.com/dprince-03/techshop/backend/internal/platform/kit"
)

func TestRenderPDF(t *testing.T) {
	s := &Service{d: &kit.Deps{Cfg: &config.Config{InvoiceIssuerName: "TechShop", InvoiceIssuerAddress: "1 Test Road, Ikeja, Lagos", InvoiceIssuerTIN: "00000000-0001", VATBps: 750}}}
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	inv := Invoice{Number: "INV-000123", OrderNumber: "TS-000456", Kind: "tax", Status: "issued", IssuedAt: now, DueAt: now.AddDate(0, 0, 30),
		SubtotalKobo: 55_813_954, VATKobo: 4_186_046, TotalKobo: 60_000_000, BalanceKobo: 60_000_000,
		BillTo: BillTo{LegalName: "Dev Office Supplies Ltd", RCNumber: "RC7654321", TIN: "12345678-0001", Address: "14 Allen Avenue, Ikeja, LA", Email: "accounts@devoffice.ng"},
		Lines:  []InvoiceLine{{Description: "Nova X5 Pro 5G 12GB RAM · 256GB", SKU: "P1-12GB", Quantity: 2, UnitPriceKobo: 30_000_000, LineTotalKobo: 60_000_000}}}
	b, err := s.renderPDF(inv)
	if err != nil || len(b) < 500 || string(b[:4]) != "%PDF" {
		t.Fatalf("render: %v (%d bytes)", err, len(b))
	}
	if out := os.Getenv("PDF_OUT"); out != "" {
		_ = os.WriteFile(out, b, 0o600)
	}
}

func TestNGN(t *testing.T) {
	cases := map[int64]string{0: "NGN 0.00", 60_000_000: "NGN 600,000.00", 123_456_789: "NGN 1,234,567.89", -150: "-NGN 1.50"}
	for in, want := range cases {
		if got := ngn(in); got != want {
			t.Errorf("ngn(%d) = %q, want %q", in, got, want)
		}
	}
	if pct(750) != "7.5" || pct(1000) != "10" {
		t.Errorf("pct: %s %s", pct(750), pct(1000))
	}
}
