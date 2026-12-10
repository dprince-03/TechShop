package sales

import (
	"context"

	"github.com/google/uuid"
)

// TradePrices says whether the caller buys for a verified business and, if so, the price
// breaks for the listings asked about. Everyone else gets no tiers: they pay the list price.
type TradePrices struct {
	TradeBuyer bool        `json:"tradeBuyer"`
	Tiers      []TradeTier `json:"tiers"`
}

// TradeTier is one quantity break: from MinQuantity units, each costs UnitPriceKobo.
type TradeTier struct {
	ListingID     uuid.UUID `json:"listingId"`
	MinQuantity   int32     `json:"minQuantity"`
	UnitPriceKobo int64     `json:"unitPriceKobo"`
}

// TradePrices returns the caller's trade price breaks for up to 50 listings.
func (s *Service) TradePrices(ctx context.Context, userID uuid.UUID, listings []uuid.UUID) (TradePrices, error) {
	out := TradePrices{Tiers: []TradeTier{}}
	trade, err := s.d.Q.B2BIsTradeBuyer(ctx, userID)
	if err != nil || !trade {
		return out, err
	}
	out.TradeBuyer = true
	rows, err := s.d.Q.SalesTradeTiers(ctx, listings)
	for _, r := range rows {
		out.Tiers = append(out.Tiers, TradeTier{r.ListingID, r.MinQuantity, r.UnitPriceKobo})
	}
	return out, err
}
