package sales

import (
	"context"

	"github.com/google/uuid"

	"github.com/dprince-03/techshop/backend/internal/modules/inventory"
	"github.com/dprince-03/techshop/backend/internal/modules/ledger"
	"github.com/dprince-03/techshop/backend/internal/platform/httpx"
	"github.com/dprince-03/techshop/backend/internal/platform/uow"
	"github.com/dprince-03/techshop/backend/internal/store"
	"github.com/dprince-03/techshop/backend/pkg/money"
)

// TillLine is one line of a till sale, already resolved by the till: TechShop's listing at its
// current price and, for a serialised item, the exact unit scanned (then Quantity is 1).
type TillLine struct {
	ListingID     uuid.UUID
	VariantID     uuid.UUID
	SellerID      uuid.UUID
	ProductName   string
	VariantName   string
	SKU           string
	Condition     string
	Quantity      int32
	UnitPriceKobo int64
	DeviceUnitID  *uuid.UUID
}

// TillSale is a sale at a store till: paid and handed over at the counter.
type TillSale struct {
	ShiftID      uuid.UUID
	StoreID      uuid.UUID
	StoreCode    string
	Lines        []TillLine
	Provider     string // "cash" or "pos_terminal"
	Reference    string // the card slip reference; empty for cash (the order number is used)
	ContactPhone *string
	Actor        uuid.UUID
	Key          string // payment idempotency key
}

// RecordTillSale writes a POS order inside the caller's transaction: order, one collected
// fulfilment from the store, lines (one per scanned unit), stock out of the store, a succeeded
// payment and the sale journal (cash into the store's till account, or card into terminal
// clearing). No reservation: the stock moves now, and the move fails if the shelf is empty.
func (s *Service) RecordTillSale(ctx context.Context, tx *uow.Tx, in TillSale) (store.SalesOrder, error) {
	if len(in.Lines) == 0 {
		return store.SalesOrder{}, httpx.Invalid("no_lines", "Scan at least one item.")
	}
	var items, vat int64
	type priced struct {
		TillLine
		total, vat int64
	}
	lines := make([]priced, 0, len(in.Lines))
	for _, l := range in.Lines {
		total, err := money.Mul(l.UnitPriceKobo, int64(l.Quantity))
		if err != nil {
			return store.SalesOrder{}, err
		}
		_, v := money.SplitVAT(total, s.d.Cfg.VATBps)
		lines = append(lines, priced{l, total, v})
		items += total
		vat += v
	}

	o, err := tx.Q.SalesCreateOrder(ctx, store.SalesCreateOrderParams{Channel: "pos", PosShiftID: &in.ShiftID, Status: "paid",
		SubtotalKobo: items - vat, VatKobo: vat, TotalKobo: items, ContactPhone: in.ContactPhone})
	if err != nil {
		return store.SalesOrder{}, httpx.DB(err, "order")
	}
	f, err := tx.Q.SalesCreateFulfilment(ctx, store.SalesCreateFulfilmentParams{OrderID: o.ID, SellerID: in.Lines[0].SellerID, FulfilledBy: "techshop",
		Method: "collection", WarehouseID: &in.StoreID, CollectionStoreID: &in.StoreID})
	if err != nil {
		return store.SalesOrder{}, httpx.DB(err, "fulfilment")
	}
	sl := make([]ledger.SaleLine, 0, len(lines))
	for _, l := range lines {
		ol, err := tx.Q.SalesCreateLine(ctx, store.SalesCreateLineParams{OrderID: o.ID, FulfilmentID: f.ID, ListingID: l.ListingID, SellerID: l.SellerID,
			VariantID: l.VariantID, ProductName: l.ProductName, VariantName: l.VariantName, Sku: l.SKU, Condition: l.Condition, Quantity: l.Quantity,
			UnitPriceKobo: l.UnitPriceKobo, LineTotalKobo: l.total, VatKobo: l.vat})
		if err != nil {
			return store.SalesOrder{}, httpx.DB(err, "order line")
		}
		if l.DeviceUnitID != nil {
			if _, err := tx.Q.SalesBindDeviceUnit(ctx, store.SalesBindDeviceUnitParams{ID: ol.ID, DeviceUnitID: l.DeviceUnitID}); err != nil {
				return store.SalesOrder{}, httpx.DB(err, "device unit")
			}
		}
		if _, err := s.inv.Apply(ctx, tx, inventory.Move{WarehouseID: in.StoreID, VariantID: l.VariantID, Condition: l.Condition, OwnerSellerID: l.SellerID,
			Delta: -l.Quantity, Reason: "sale", DeviceUnitID: l.DeviceUnitID, RefType: "order", RefID: &o.ID, Actor: &in.Actor}); err != nil {
			return store.SalesOrder{}, err
		}
		sl = append(sl, ledger.SaleLine{SellerID: l.SellerID, FirstParty: true, Gross: l.total, VAT: l.vat})
	}
	if _, err := tx.Q.SalesSetFulfilmentStatus(ctx, store.SalesSetFulfilmentStatusParams{ID: f.ID, Status: "delivered"}); err != nil {
		return store.SalesOrder{}, err
	}
	note := "Sold at the till"
	if err := tx.Q.SalesInsertHistory(ctx, store.SalesInsertHistoryParams{OrderID: o.ID, FulfilmentID: &f.ID, ToStatus: "delivered", ActorUserID: &in.Actor, Note: &note}); err != nil {
		return store.SalesOrder{}, err
	}
	if _, err := s.Derive(ctx, tx, o.ID); err != nil {
		return store.SalesOrder{}, err
	}

	channel := map[string]string{"cash": "cash", "pos_terminal": "card"}[in.Provider]
	pay, err := tx.Q.PaymentsCreate(ctx, store.PaymentsCreateParams{OrderID: &o.ID, Provider: in.Provider, Channel: &channel, IdempotencyKey: in.Key, AmountKobo: items})
	if err != nil {
		return store.SalesOrder{}, httpx.DB(err, "payment")
	}
	ref := in.Reference
	if ref == "" { // cash: the order number is the till's reference
		ref = "CASH-" + o.OrderNumber
	}
	if pay, err = tx.Q.PaymentsSetOpened(ctx, store.PaymentsSetOpenedParams{ID: pay.ID, ProviderReference: &ref}); err != nil {
		return store.SalesOrder{}, err // unwrapped: the till turns a reused card slip into its own message
	}
	if pay, err = tx.Q.PaymentsSetStatus(ctx, store.PaymentsSetStatusParams{ID: pay.ID, Status: "succeeded"}); err != nil {
		return store.SalesOrder{}, err
	}
	from := ledger.Clearing(in.Provider)
	if in.Provider == "cash" {
		from = ledger.CashStore(in.StoreCode)
	}
	if err := s.ledger.Sale(ctx, tx, pay.ID, o.ID, from, items, 0, 0, sl); err != nil {
		return store.SalesOrder{}, err
	}
	tx.Emit("order", o.ID, "order.paid", map[string]any{"orderId": o.ID, "orderNumber": o.OrderNumber, "totalKobo": o.TotalKobo, "channel": "pos"})
	return tx.Q.SalesGetOrder(ctx, o.ID)
}
