package seed

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/dprince-03/techshop/backend/internal/modules/inventory"
	"github.com/dprince-03/techshop/backend/internal/platform/kit"
	"github.com/dprince-03/techshop/backend/internal/platform/uow"
	"github.com/dprince-03/techshop/backend/internal/store"
)

func init() { Hooks = append(Hooks, seedPOS) }

// seedPOS sets up the Victoria Island store for till sales (development only): two tills, three
// IMEI-tracked phones and ten units of a plain product on its shelves.
func seedPOS(ctx context.Context, d *kit.Deps, out *Output, _ map[string]uuid.UUID) error {
	storeID, err := uuid.Parse(out.Extra["storeVIId"])
	if err != nil {
		return errors.New("seed pos: VI store missing")
	}
	if tills, err := d.Q.PosTerminals(ctx, &storeID); err != nil || len(tills) > 0 {
		return err // already seeded
	}
	// TechShop's first serialised and first plain listing.
	var serial, plain struct {
		listing, variant uuid.UUID
		sku, cond        string
	}
	rows, err := d.Pool.Query(ctx, `select l.id, l.variant_id, v.sku, l.condition, v.is_serialised
		from catalog.listings l join sellers.sellers s on s.id = l.seller_id and s.type = 'first_party'
		join catalog.product_variants v on v.id = l.variant_id
		where l.status = 'active' order by v.sku`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id, vid uuid.UUID
		var sku, cond string
		var ser bool
		if err := rows.Scan(&id, &vid, &sku, &cond, &ser); err != nil {
			rows.Close()
			return err
		}
		if ser && serial.listing == uuid.Nil {
			serial.listing, serial.variant, serial.sku, serial.cond = id, vid, sku, cond
		}
		if !ser && plain.listing == uuid.Nil {
			plain.listing, plain.variant, plain.sku, plain.cond = id, vid, sku, cond
		}
	}
	rows.Close()
	if serial.listing == uuid.Nil || plain.listing == uuid.Nil {
		return errors.New("seed pos: no TechShop serialised and plain listings")
	}
	fp, err := d.Q.SellersGetFirstParty(ctx)
	if err != nil {
		return err
	}
	return d.Runner.Run(ctx, func(tx *uow.Tx) error {
		for i, label := range []string{"Till 1", "Till 2"} {
			t, err := tx.Q.PosCreateTerminal(ctx, store.PosCreateTerminalParams{WarehouseID: storeID, Label: label})
			if err != nil {
				return err
			}
			out.Extra[fmt.Sprintf("posTill%dId", i+1)] = t.ID.String()
		}
		cost := int64(50_000_000)
		// Phones 1-3 are for the backend POS e2e test, phone 4 for the staff screen test, so the
		// two suites can run against one database without selling the same device twice.
		for i := 1; i <= 4; i++ {
			imei := luhnIMEI(fmt.Sprintf("3569900000%04d", i))
			if _, err := Inventory.ReceiveUnit(ctx, tx, serial.variant, storeID, fp.ID, serial.cond, imei, "", "purchase", &cost, "seed", nil, nil); err != nil {
				return fmt.Errorf("seed pos unit: %w", err)
			}
			out.Extra[fmt.Sprintf("posImei%d", i)] = imei
		}
		if _, err := Inventory.Apply(ctx, tx, inventory.Move{WarehouseID: storeID, VariantID: plain.variant, Condition: plain.cond, OwnerSellerID: fp.ID,
			Delta: 10, Reason: "purchase_receipt", RefType: "seed"}); err != nil {
			return err
		}
		out.Extra["posSerialListingId"], out.Extra["posPlainListingId"], out.Extra["posPlainSku"] = serial.listing.String(), plain.listing.String(), plain.sku
		return nil
	})
}

// luhnIMEI completes a 14-digit IMEI body with its check digit.
func luhnIMEI(first14 string) string {
	sum := 0
	for i := 0; i < 14; i++ {
		d := int(first14[13-i] - '0')
		if i%2 == 0 {
			d *= 2
			if d > 9 {
				d -= 9
			}
		}
		sum += d
	}
	return first14 + fmt.Sprint((10-sum%10)%10)
}
