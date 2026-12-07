package b2b

import (
	"testing"

	"github.com/google/uuid"

	"github.com/dprince-03/techshop/backend/internal/store"
)

func TestOrderForAllocation(t *testing.T) {
	a := store.FinanceInvoice{ID: uuid.New(), InvoiceNumber: "INV-000101"}
	b := store.FinanceInvoice{ID: uuid.New(), InvoiceNumber: "INV-000102"}
	c := store.FinanceInvoice{ID: uuid.New(), InvoiceNumber: "INV-000103"}
	oldestFirst := []store.FinanceInvoice{a, b, c}
	numbers := func(xs []store.FinanceInvoice) string {
		out := ""
		for _, x := range xs {
			out += x.InvoiceNumber[len(x.InvoiceNumber)-1:]
		}
		return out
	}
	cases := []struct {
		name      string
		named     *uuid.UUID
		narration string
		want      string
	}{
		{"oldest first", nil, "", "123"},
		{"narration", nil, "payment for inv 103 thanks", "312"},
		{"narration with dash and zeros", nil, "INV-000102", "213"},
		{"several in narration", nil, "INV103 + INV_102", "231"},
		{"named beats narration", &c.ID, "INV-000102", "321"},
		{"no false match", nil, "invoice 103 / INVEST 102", "123"},
	}
	for _, tc := range cases {
		if got := numbers(orderForAllocation(oldestFirst, tc.named, tc.narration)); got != tc.want {
			t.Errorf("%s: got %s, want %s", tc.name, got, tc.want)
		}
	}
}
