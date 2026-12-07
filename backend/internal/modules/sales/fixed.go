package sales

import (
	"context"
	"errors"
	"sort"

	"github.com/google/uuid"

	"github.com/dprince-03/techshop/backend/internal/platform/httpx"
	"github.com/dprince-03/techshop/backend/internal/platform/uow"
	"github.com/dprince-03/techshop/backend/internal/store"
	"github.com/dprince-03/techshop/backend/pkg/money"
)

// FixedOrder is an order at agreed prices instead of the cart: an accepted B2B quote. Only
// TechShop's own listings can be quoted (TechShop is the supplier; docs/plan.md 2026-12-07).
type FixedOrder struct {
	QuoteID         uuid.UUID
	Lines           []FixedLine
	DeliveryFeeKobo int64
}

// FixedLine is one agreed line.
type FixedLine struct {
	ListingID     uuid.UUID
	Quantity      int32
	UnitPriceKobo int64
}

// Hook runs inside the checkout transaction once the order exists and stock is reserved. It may
// write its own rows (quote accepted, approval request) and defer the payment (the order then
// waits, unpaid, until its payment window ends).
type Hook func(ctx context.Context, tx *uow.Tx, o store.SalesOrder) (deferPayment bool, err error)

// fixedQuote prices agreed lines: no promotions, coupons or flash prices; VAT-inclusive like
// every TechShop price; one TechShop fulfilment carrying the agreed delivery fee.
func (s *Service) fixedQuote(ctx context.Context, q *store.Queries, f FixedOrder) (*Quote, error) {
	if len(f.Lines) == 0 {
		return nil, httpx.Invalid("no_lines", "There is nothing to order.")
	}
	// Sorted by listing, like cart pricing, so concurrent checkouts lock stock rows in one order.
	sort.Slice(f.Lines, func(i, j int) bool { return f.Lines[i].ListingID.String() < f.Lines[j].ListingID.String() })
	ids := make([]uuid.UUID, len(f.Lines))
	for i, l := range f.Lines {
		ids[i] = l.ListingID
	}
	rows, err := q.SalesListingLines(ctx, ids)
	if err != nil {
		return nil, err
	}
	byID := map[uuid.UUID]store.SalesListingLinesRow{}
	for _, r := range rows {
		byID[r.ListingID] = r
	}
	qt := &Quote{ShipState: "", Problems: []string{}, Lines: make([]Line, 0, len(f.Lines)), Groups: []Group{}}
	for _, fl := range f.Lines {
		r, ok := byID[fl.ListingID]
		if !ok || r.SellerType != "first_party" {
			return nil, errors.New("fixed order line is not a TechShop listing")
		}
		gross, err := money.Mul(fl.UnitPriceKobo, int64(fl.Quantity))
		if err != nil {
			return nil, err
		}
		l := Line{ListingID: r.ListingID, VariantID: r.VariantID, ProductID: r.ProductID, ProductName: r.ProductName, ProductSlug: r.ProductSlug,
			VariantName: r.VariantName, SKU: r.Sku, Condition: r.Condition, SellerID: r.SellerID, SellerName: r.SellerName, FulfilledBy: "techshop",
			Quantity: fl.Quantity, ListPriceKobo: r.PriceKobo, UnitPriceKobo: fl.UnitPriceKobo, PriceSource: "quote", GrossKobo: gross, LineTotalKobo: gross,
			firstParty: true, categoryID: r.CategoryID}
		_, l.VATKobo = money.SplitVAT(gross, s.d.Cfg.VATBps)
		if l.Available, err = q.SalesListingAvailable(ctx, r.ListingID); err != nil {
			return nil, err
		}
		switch {
		case r.ListingStatus != "active" || r.SellerStatus != "active":
			l.Problem = "unavailable"
		case l.Available <= 0:
			l.Problem = "sold_out"
		case l.Available < fl.Quantity:
			l.Problem = "not_enough_stock"
		}
		if l.Problem != "" {
			qt.Problems = append(qt.Problems, l.ProductName+": "+problemText(l.Problem))
		}
		qt.ItemsKobo += gross
		qt.VATKobo += l.VATKobo
		qt.Lines = append(qt.Lines, l)
	}
	g := Group{SellerID: qt.Lines[0].SellerID, SellerName: qt.Lines[0].SellerName, FulfilledBy: "techshop", DeliveryFeeKobo: f.DeliveryFeeKobo}
	for i := range qt.Lines {
		g.ItemsKobo += qt.Lines[i].LineTotalKobo
		g.Lines = append(g.Lines, i)
	}
	qt.Groups = []Group{g}
	qt.DeliveryKobo = f.DeliveryFeeKobo
	qt.TotalKobo = qt.ItemsKobo + qt.DeliveryKobo
	qt.Purchasable = !hasLineProblem(qt.Lines)
	return qt, nil
}
