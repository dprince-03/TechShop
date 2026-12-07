// Package pos runs the store tills: tills per store, cashier shifts with a blind cash count at
// close, and till sales (an order with channel "pos", paid and handed over at the counter).
// Plan: docs/plan.md 2026-12-07 "M7 started" (POS decisions).
package pos

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/dprince-03/techshop/backend/internal/modules/ledger"
	"github.com/dprince-03/techshop/backend/internal/modules/notify"
	"github.com/dprince-03/techshop/backend/internal/modules/sales"
	"github.com/dprince-03/techshop/backend/internal/platform/httpx"
	"github.com/dprince-03/techshop/backend/internal/platform/jobs"
	"github.com/dprince-03/techshop/backend/internal/platform/kit"
	"github.com/dprince-03/techshop/backend/internal/platform/outbox"
	"github.com/dprince-03/techshop/backend/internal/platform/uow"
	"github.com/dprince-03/techshop/backend/internal/store"
	"github.com/dprince-03/techshop/backend/pkg/money"
	"github.com/dprince-03/techshop/backend/pkg/validate"
)

// ExpenseCashOverShort takes till cash differences found at shift close (an addition to the
// payments-finance.md §4.1 chart; logged in docs/plan.md).
const ExpenseCashOverShort = "expense:cash_over_short"

// maxFloat caps the opening float a cashier can declare (₦500,000), catching typing slips.
const maxFloat = 50_000_000

// Service is the POS module.
type Service struct {
	d      *kit.Deps
	sales  *sales.Service
	ledger *ledger.Service
	notify *notify.Service
}

// New builds the module.
func New(d *kit.Deps, sl *sales.Service, led *ledger.Service, n *notify.Service) *Service {
	return &Service{d: d, sales: sl, ledger: led, notify: n}
}

// Name implements kit.Module.
func (s *Service) Name() string { return "pos" }

// Jobs implements kit.Module.
func (s *Service) Jobs(*jobs.Registry) {}

// Events implements kit.Module.
func (s *Service) Events(*outbox.Relay) {}

// ---- Tills

// PosStore is a shop with tills.
type PosStore struct {
	ID    uuid.UUID `json:"id"`
	Code  string    `json:"code"`
	Name  string    `json:"name"`
	City  string    `json:"city"`
	State string    `json:"stateCode"`
}

// PosTill is a till in a store and, if a shift is open on it, who is on it.
type PosTill struct {
	ID          uuid.UUID  `json:"id"`
	Label       string     `json:"label"`
	Status      string     `json:"status" enum:"active,retired"`
	StoreID     uuid.UUID  `json:"storeId"`
	StoreCode   string     `json:"storeCode"`
	StoreName   string     `json:"storeName"`
	ShiftID     *uuid.UUID `json:"shiftId,omitempty"`
	CashierName *string    `json:"cashierName,omitempty"`
	OpenedAt    *time.Time `json:"openedAt,omitempty"`
}

// PosNewTill adds a till to a store.
type PosNewTill struct {
	StoreID uuid.UUID `json:"storeId"`
	Label   string    `json:"label" minLength:"1" maxLength:"40" doc:"What staff call it, e.g. PosTill 1"`
}

func (s *Service) Stores(ctx context.Context) ([]PosStore, error) {
	rows, err := s.d.Q.PosStores(ctx)
	out := make([]PosStore, 0, len(rows))
	for _, r := range rows {
		out = append(out, PosStore{ID: r.ID, Code: r.Code, Name: r.Name, City: r.City, State: r.StateCode})
	}
	return out, err
}

func (s *Service) Tills(ctx context.Context, storeID *uuid.UUID) ([]PosTill, error) {
	rows, err := s.d.Q.PosTerminals(ctx, storeID)
	out := make([]PosTill, 0, len(rows))
	for _, r := range rows {
		t := PosTill{ID: r.ID, Label: r.Label, Status: r.Status, StoreID: r.WarehouseID, StoreCode: r.StoreCode, StoreName: r.StoreName, ShiftID: r.ShiftID, OpenedAt: r.OpenedAt}
		if r.ShiftID != nil {
			t.CashierName = &r.CashierName
		}
		out = append(out, t)
	}
	return out, err
}

func (s *Service) AddTill(ctx context.Context, in PosNewTill) (PosTill, error) {
	label := strings.Join(strings.Fields(in.Label), " ")
	if label == "" {
		return PosTill{}, httpx.Invalid("label_required", "Give the till a name, for example PosTill 1.")
	}
	if _, err := s.d.Q.PosStore(ctx, in.StoreID); err != nil {
		return PosTill{}, notFound(err, "Store")
	}
	var t store.PosPosTerminal
	err := s.d.Runner.Run(ctx, func(tx *uow.Tx) error {
		var err error
		if t, err = tx.Q.PosCreateTerminal(ctx, store.PosCreateTerminalParams{WarehouseID: in.StoreID, Label: label}); err != nil {
			return httpx.DB(err, "till")
		}
		return tx.Audit("pos.till_added", "pos_terminal", t.ID.String(), map[string]any{"storeId": in.StoreID, "label": label})
	})
	if err != nil {
		return PosTill{}, err
	}
	return s.till(ctx, t.ID)
}

// SetTillStatus retires a till (or brings it back). A till with an open shift can't be retired.
func (s *Service) SetTillStatus(ctx context.Context, id uuid.UUID, status string) (PosTill, error) {
	t, err := s.till(ctx, id)
	if err != nil {
		return PosTill{}, err
	}
	if status == "retired" && t.ShiftID != nil {
		return PosTill{}, httpx.Conflict("shift_open", "Close the open shift on this till first.")
	}
	err = s.d.Runner.Run(ctx, func(tx *uow.Tx) error {
		if _, err := tx.Q.PosSetTerminalStatus(ctx, store.PosSetTerminalStatusParams{ID: id, Status: status}); err != nil {
			return err
		}
		return tx.Audit("pos.till_status", "pos_terminal", id.String(), map[string]any{"status": status})
	})
	if err != nil {
		return PosTill{}, err
	}
	return s.till(ctx, id)
}

func (s *Service) till(ctx context.Context, id uuid.UUID) (PosTill, error) {
	t, err := s.d.Q.PosTerminal(ctx, id)
	if err != nil {
		return PosTill{}, notFound(err, "Till")
	}
	all, err := s.Tills(ctx, &t.WarehouseID)
	if err != nil {
		return PosTill{}, err
	}
	for _, x := range all {
		if x.ID == id {
			return x, nil
		}
	}
	return PosTill{}, httpx.NotFound("Till")
}

// ---- Shifts

// PosShift is a cashier's session on a till. While it is open the cash figures stay hidden, so
// whoever closes it counts the drawer without knowing what to expect (a blind count).
type PosShift struct {
	ID               uuid.UUID    `json:"id"`
	TillID           uuid.UUID    `json:"tillId"`
	TillLabel        string       `json:"tillLabel"`
	StoreID          uuid.UUID    `json:"storeId"`
	StoreName        string       `json:"storeName"`
	CashierID        uuid.UUID    `json:"cashierId"`
	CashierName      string       `json:"cashierName"`
	OpenedAt         time.Time    `json:"openedAt"`
	OpeningFloatKobo int64        `json:"openingFloatKobo"`
	Sales            int32        `json:"sales"`
	CardKobo         int64        `json:"cardKobo" doc:"Card sales on the store terminal"`
	ClosedAt         *time.Time   `json:"closedAt,omitempty"`
	ClosedByName     *string      `json:"closedByName,omitempty"`
	CashSalesKobo    *int64       `json:"cashSalesKobo,omitempty" doc:"Shown once the shift is closed"`
	ExpectedCashKobo *int64       `json:"expectedCashKobo,omitempty" doc:"Float plus cash sales; shown once closed"`
	CountedCashKobo  *int64       `json:"countedCashKobo,omitempty"`
	VarianceKobo     *int64       `json:"varianceKobo,omitempty" doc:"Counted minus expected: negative is a shortage"`
	CloseNote        *string      `json:"closeNote,omitempty"`
	Receipts         []PosReceipt `json:"receipts"`
}

// PosReceipt is one sale in a shift.
type PosReceipt struct {
	Number    string    `json:"number"`
	TotalKobo int64     `json:"totalKobo"`
	Tender    string    `json:"tender" enum:"cash,card_terminal"`
	Lines     int32     `json:"lines"`
	SoldAt    time.Time `json:"soldAt"`
}

// PosShiftRow is one shift in the list.
type PosShiftRow struct {
	ID           uuid.UUID  `json:"id"`
	StoreName    string     `json:"storeName"`
	TillLabel    string     `json:"tillLabel"`
	CashierName  string     `json:"cashierName"`
	OpenedAt     time.Time  `json:"openedAt"`
	ClosedAt     *time.Time `json:"closedAt,omitempty"`
	Sales        int32      `json:"sales"`
	TotalKobo    int64      `json:"totalKobo"`
	VarianceKobo *int64     `json:"varianceKobo,omitempty"`
}

// PosOpenShiftInput starts a shift.
type PosOpenShiftInput struct {
	TillID           uuid.UUID `json:"tillId"`
	OpeningFloatKobo int64     `json:"openingFloatKobo" minimum:"0" doc:"Cash in the drawer at the start"`
}

// PosCloseShiftInput ends a shift with the counted cash.
type PosCloseShiftInput struct {
	CountedCashKobo int64  `json:"countedCashKobo" minimum:"0"`
	Note            string `json:"note,omitempty" maxLength:"500"`
}

func (s *Service) OpenShift(ctx context.Context, in PosOpenShiftInput) (PosShift, error) {
	p := httpx.MustPrincipal(ctx)
	if in.OpeningFloatKobo > maxFloat {
		return PosShift{}, httpx.Invalid("float_too_large", "The opening float can't be more than ₦500,000. Check the amount.")
	}
	t, err := s.d.Q.PosTerminal(ctx, in.TillID)
	if err != nil {
		return PosShift{}, notFound(err, "Till")
	}
	if t.Status != "active" {
		return PosShift{}, httpx.Conflict("till_retired", "This till is retired.")
	}
	var sh store.PosPosShift
	err = s.d.Runner.Run(ctx, func(tx *uow.Tx) error {
		var err error
		sh, err = tx.Q.PosOpenShift(ctx, store.PosOpenShiftParams{TerminalID: t.ID, CashierID: p.UserID, OpeningFloatKobo: in.OpeningFloatKobo})
		if err != nil {
			if httpx.IsUnique(err, "pos_shifts_one_open_per_terminal") {
				return httpx.Conflict("till_busy", "Someone already has a shift open on this till.")
			}
			if httpx.IsUnique(err, "pos_shifts_one_open_per_cashier") {
				return httpx.Conflict("shift_already_open", "You already have a shift open. Close it before starting another.")
			}
			if httpx.IsForeignKey(err) {
				return httpx.Forbidden("Only staff members can open a till.")
			}
			return err
		}
		return tx.Audit("pos.shift_opened", "pos_shift", sh.ID.String(), map[string]any{"tillId": t.ID, "openingFloatKobo": in.OpeningFloatKobo})
	})
	if err != nil {
		return PosShift{}, err
	}
	return s.Shift(ctx, sh.ID)
}

// CurrentShift is the caller's open shift.
func (s *Service) CurrentShift(ctx context.Context) (PosShift, error) {
	id, err := s.d.Q.PosMyOpenShift(ctx, httpx.MustPrincipal(ctx).UserID)
	if err != nil {
		return PosShift{}, notFound(err, "Open shift")
	}
	return s.Shift(ctx, id)
}

// ShiftFor returns a shift to its cashier, or to anyone who closes shifts.
func (s *Service) ShiftFor(ctx context.Context, id uuid.UUID) (PosShift, error) {
	sh, err := s.Shift(ctx, id)
	if err != nil {
		return PosShift{}, err
	}
	p := httpx.MustPrincipal(ctx)
	if sh.CashierID != p.UserID {
		ok, err := s.d.RBAC.HasPermission(ctx, p.UserID, "pos.close_shift")
		if err != nil {
			return PosShift{}, err
		}
		if !ok {
			return PosShift{}, httpx.NotFound("Shift")
		}
	}
	return sh, nil
}

// PosShift loads a shift with its receipts. Cash figures only once it is closed.
func (s *Service) Shift(ctx context.Context, id uuid.UUID) (PosShift, error) {
	r, err := s.d.Q.PosShift(ctx, id)
	if err != nil {
		return PosShift{}, notFound(err, "Shift")
	}
	tot, err := s.d.Q.PosShiftTotals(ctx, id)
	if err != nil {
		return PosShift{}, err
	}
	sales, err := s.d.Q.PosShiftSales(ctx, id)
	if err != nil {
		return PosShift{}, err
	}
	sh := PosShift{ID: r.ID, TillID: r.TerminalID, TillLabel: r.TerminalLabel, StoreID: r.WarehouseID, StoreName: r.StoreName, CashierID: r.CashierID,
		CashierName: r.CashierName, OpenedAt: r.OpenedAt, OpeningFloatKobo: r.OpeningFloatKobo, Sales: tot.Sales, CardKobo: tot.CardKobo,
		ClosedAt: r.ClosedAt, CountedCashKobo: r.CountedCashKobo, ExpectedCashKobo: r.ExpectedCashKobo, VarianceKobo: r.VarianceKobo, CloseNote: r.CloseNote,
		Receipts: make([]PosReceipt, 0, len(sales))}
	if r.ClosedAt != nil {
		sh.ClosedByName = &r.ClosedByName
		sh.CashSalesKobo = &tot.CashKobo
	}
	for _, x := range sales {
		sh.Receipts = append(sh.Receipts, PosReceipt{Number: x.OrderNumber, TotalKobo: x.TotalKobo, Tender: x.Tender, Lines: x.Lines, SoldAt: x.PlacedAt})
	}
	return sh, nil
}

func (s *Service) Shifts(ctx context.Context, open *bool) ([]PosShiftRow, error) {
	rows, err := s.d.Q.PosShifts(ctx, store.PosShiftsParams{Limit: 100, Open: open})
	out := make([]PosShiftRow, 0, len(rows))
	for _, r := range rows {
		out = append(out, PosShiftRow{ID: r.ID, StoreName: r.StoreName, TillLabel: r.TerminalLabel, CashierName: r.CashierName, OpenedAt: r.OpenedAt,
			ClosedAt: r.ClosedAt, Sales: r.Sales, TotalKobo: r.TotalKobo, VarianceKobo: r.VarianceKobo})
	}
	return out, err
}

// CloseShift records the blind count, works out the variance, and posts it: a shortage is an
// expense, an overage reduces it. Someone other than the cashier closes the shift.
func (s *Service) CloseShift(ctx context.Context, id uuid.UUID, in PosCloseShiftInput) (PosShift, error) {
	p := httpx.MustPrincipal(ctx)
	note := strings.TrimSpace(in.Note)
	err := s.d.Runner.Run(ctx, func(tx *uow.Tx) error {
		sh, err := tx.Q.PosShiftForUpdate(ctx, id)
		if err != nil {
			return notFound(err, "Shift")
		}
		if sh.ClosedAt != nil {
			return httpx.Conflict("shift_closed", "This shift is already closed.")
		}
		if sh.CashierID == p.UserID {
			return httpx.E(403, "separation_of_duties", "Ask a manager to count the drawer and close your shift.")
		}
		tot, err := tx.Q.PosShiftTotals(ctx, id)
		if err != nil {
			return err
		}
		expected := sh.OpeningFloatKobo + tot.CashKobo
		var notePtr *string
		if note != "" {
			notePtr = &note
		}
		closed, err := tx.Q.PosCloseShift(ctx, store.PosCloseShiftParams{ID: id, ClosedBy: &p.UserID, ExpectedCashKobo: &expected, CountedCashKobo: &in.CountedCashKobo, Note: notePtr})
		if err != nil {
			return httpx.DB(err, "shift")
		}
		if v := in.CountedCashKobo - expected; v != 0 {
			t, err := tx.Q.PosShift(ctx, id)
			if err != nil {
				return err
			}
			// Positive v: more cash than expected (debit the till, credit the expense).
			if _, _, err := s.ledger.Post(ctx, tx, ledger.Journal{Key: "pos_shift:" + id.String() + ":variance", Kind: "adjustment", RefType: "pos_shift", RefID: id,
				Memo: "Till cash difference at shift close", PostedBy: &p.UserID,
				Lines: []ledger.Line{{Code: ledger.CashStore(t.StoreCode), Amount: v}, {Code: ExpenseCashOverShort, Amount: -v}}}); err != nil {
				return err
			}
		}
		return tx.Audit("pos.shift_closed", "pos_shift", id.String(), map[string]any{"expectedCashKobo": expected, "countedCashKobo": in.CountedCashKobo,
			"varianceKobo": closed.VarianceKobo, "note": note})
	})
	if err != nil {
		return PosShift{}, err
	}
	return s.Shift(ctx, id)
}

// ---- Selling

// PosItem is what the till can sell for a scanned code at this store.
type PosItem struct {
	ListingID   uuid.UUID `json:"listingId"`
	ProductName string    `json:"productName"`
	VariantName string    `json:"variantName"`
	SKU         string    `json:"sku"`
	Condition   string    `json:"condition" enum:"new,uk_used,refurbished,open_box"`
	PriceKobo   int64     `json:"priceKobo"`
	Serialised  bool      `json:"serialised"`
	InStore     int32     `json:"inStore" doc:"Free stock in this store"`
	Unit        *string   `json:"unit,omitempty" doc:"The scanned IMEI or serial, when the code was a device"`
	Warranty    string    `json:"warranty"`
}

// Lookup turns a scanned or typed code (IMEI, serial, SKU or barcode) into sellable items at the
// caller's till. A device must be TechShop's, in stock, in this store.
func (s *Service) Lookup(ctx context.Context, code string) ([]PosItem, error) {
	sh, err := s.CurrentShift(ctx)
	if err != nil {
		return nil, httpx.Conflict("no_open_shift", "Open a shift on a till first.")
	}
	code = strings.TrimSpace(code)
	if code == "" {
		return nil, httpx.Invalid("code_required", "Scan or type a code.")
	}
	var variantID uuid.UUID
	var unitCode *string
	var unitCondition string
	if u, err := s.d.Q.PosUnitInStore(ctx, store.PosUnitInStoreParams{Code: code, WarehouseID: sh.StoreID}); err == nil {
		switch {
		case !u.FirstParty:
			return nil, httpx.Conflict("not_ours", "This device isn't TechShop stock.")
		case u.WarehouseID == nil || *u.WarehouseID != sh.StoreID:
			return nil, httpx.Conflict("not_in_store", "This device isn't booked into this store.")
		case u.Status != "in_stock":
			return nil, httpx.Conflict("unit_unavailable", "This device can't be sold: it is "+strings.ReplaceAll(u.Status, "_", " ")+".")
		}
		variantID, unitCode, unitCondition = u.VariantID, &code, u.Condition
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	} else if variantID, err = s.d.Q.PosVariantBySKU(ctx, code); err != nil {
		return nil, notFound(err, "Product")
	}
	rows, err := s.d.Q.PosItem(ctx, store.PosItemParams{WarehouseID: sh.StoreID, VariantID: variantID})
	if err != nil {
		return nil, err
	}
	out := []PosItem{}
	for _, r := range rows {
		if unitCode != nil && r.Condition != unitCondition {
			continue
		}
		it := PosItem{ListingID: r.ListingID, ProductName: r.ProductName, VariantName: r.VariantName, SKU: r.Sku, Condition: r.Condition, PriceKobo: r.PriceKobo,
			Serialised: r.IsSerialised, InStore: r.InStore, Unit: unitCode, Warranty: warranty(r.WarrantyProvider, r.WarrantyMonths)}
		out = append(out, it)
	}
	if len(out) == 0 {
		return nil, httpx.Conflict("not_for_sale", "TechShop doesn't have this on sale right now.")
	}
	return out, nil
}

// PosSaleInput is a till sale. Prices come from the listings, never from the till.
type PosSaleInput struct {
	Lines             []PosSaleLine `json:"lines" minItems:"1" maxItems:"50"`
	Tender            string        `json:"tender" enum:"cash,card_terminal"`
	TenderedKobo      int64         `json:"tenderedKobo,omitempty" minimum:"0" doc:"Cash handed over (cash only)"`
	TerminalReference string        `json:"terminalReference,omitempty" maxLength:"40" doc:"The slip's reference (RRN) for a card payment"`
	CustomerPhone     string        `json:"customerPhone,omitempty" maxLength:"20" doc:"Optional: for the receipt text and warranty"`
}

// PosSaleLine is one product on the sale. Serialised products list the scanned units instead of a
// quantity.
type PosSaleLine struct {
	ListingID uuid.UUID `json:"listingId"`
	Quantity  int32     `json:"quantity,omitempty" minimum:"0" maximum:"100"`
	Units     []string  `json:"units,omitempty" maxItems:"100" doc:"IMEIs or serials, one per unit"`
}

// PosSale is a till receipt.
type PosSale struct {
	Number            string           `json:"number"`
	StoreName         string           `json:"storeName"`
	StoreAddress      string           `json:"storeAddress"`
	TillLabel         string           `json:"tillLabel"`
	SoldBy            string           `json:"soldBy"`
	SoldAt            time.Time        `json:"soldAt"`
	Tender            string           `json:"tender" enum:"cash,card_terminal"`
	TotalKobo         int64            `json:"totalKobo"`
	VATKobo           int64            `json:"vatKobo"`
	TenderedKobo      *int64           `json:"tenderedKobo,omitempty"`
	ChangeKobo        *int64           `json:"changeKobo,omitempty"`
	TerminalReference *string          `json:"terminalReference,omitempty"`
	Lines             []PosReceiptLine `json:"lines"`
}

// PosReceiptLine is one line on a receipt.
type PosReceiptLine struct {
	Description   string  `json:"description"`
	SKU           string  `json:"sku"`
	Condition     string  `json:"condition"`
	Quantity      int32   `json:"quantity"`
	UnitPriceKobo int64   `json:"unitPriceKobo"`
	LineTotalKobo int64   `json:"lineTotalKobo"`
	Unit          *string `json:"unit,omitempty" doc:"IMEI or serial"`
	Warranty      string  `json:"warranty"`
}

// Sell records a sale on the caller's open shift.
func (s *Service) Sell(ctx context.Context, key string, in PosSaleInput) (*PosSale, error) {
	p := httpx.MustPrincipal(ctx)
	var phone *string
	if raw := strings.TrimSpace(in.CustomerPhone); raw != "" {
		n := validate.NormalisePhone(raw)
		if n == "" {
			return nil, httpx.Invalid("invalid_phone", "Enter a Nigerian phone number, or leave it empty.")
		}
		phone = &n
	}
	ref := strings.ToUpper(strings.TrimSpace(in.TerminalReference))
	switch in.Tender {
	case "card_terminal":
		if len(ref) < 6 || strings.Trim(ref, "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-") != "" {
			return nil, httpx.Invalid("terminal_reference_required", "Enter the reference printed on the card slip (6 to 40 letters or digits).")
		}
	case "cash":
		ref = ""
	}
	var number string
	err := s.d.Runner.Run(ctx, func(tx *uow.Tx) error {
		shiftID, err := tx.Q.PosMyOpenShift(ctx, p.UserID)
		if err != nil {
			return notFound(err, "Open shift")
		}
		sh, err := tx.Q.PosShiftForUpdate(ctx, shiftID) // a close waits for the sale, and the reverse
		if err != nil {
			return err
		}
		if sh.ClosedAt != nil {
			return httpx.Conflict("no_open_shift", "Your shift is closed. Open a new one.")
		}
		info, err := tx.Q.PosShift(ctx, shiftID)
		if err != nil {
			return err
		}
		lines, err := s.resolve(ctx, tx, info.WarehouseID, in.Lines)
		if err != nil {
			return err
		}
		var total int64
		for _, l := range lines {
			total += l.UnitPriceKobo * int64(l.Quantity)
		}
		var tendered, change *int64
		if in.Tender == "cash" {
			if in.TenderedKobo < total {
				return httpx.Invalid("not_enough_cash", "The cash handed over is less than the total.")
			}
			c := in.TenderedKobo - total
			tendered, change = &in.TenderedKobo, &c
		}
		provider := map[string]string{"cash": "cash", "card_terminal": "pos_terminal"}[in.Tender]
		o, err := s.sales.RecordTillSale(ctx, tx, sales.TillSale{ShiftID: shiftID, StoreID: info.WarehouseID, StoreCode: info.StoreCode, Lines: lines,
			Provider: provider, Reference: ref, ContactPhone: phone, Actor: p.UserID, Key: "pos:" + p.UserID.String() + ":" + key})
		if err != nil {
			if httpx.IsUnique(err, "payments_provider_provider_reference_key") {
				return httpx.Conflict("slip_already_used", "This card slip reference is already on another sale.")
			}
			return err
		}
		var refPtr *string
		if ref != "" {
			refPtr = &ref
		}
		if err := tx.Q.PosCreateSale(ctx, store.PosCreateSaleParams{OrderID: o.ID, ShiftID: shiftID, Tender: in.Tender, TenderedKobo: tendered, ChangeKobo: change,
			TerminalReference: refPtr, CustomerPhone: phone, SoldBy: p.UserID}); err != nil {
			if httpx.IsUnique(err, "pos_sales_terminal_reference_key") {
				return httpx.Conflict("slip_already_used", "This card slip reference is already on another sale.")
			}
			return httpx.DB(err, "sale")
		}
		number = o.OrderNumber
		if phone != nil { // the receipt by text, when the customer gave a number
			tender := map[string]string{"cash": "cash", "card_terminal": "card"}[in.Tender]
			if err := s.notify.Send(ctx, tx, notify.Msg{To: *phone, Channel: "sms", Category: notify.CatOrders, Template: "pos_receipt",
				Data: map[string]any{"store": info.StoreName, "order": o.OrderNumber, "total": money.Format(o.TotalKobo), "tender": tender},
				Key:  "order:" + o.OrderNumber + ":pos_receipt:sms"}); err != nil {
				return err
			}
		}
		return tx.Audit("pos.sale", "order", o.ID.String(), map[string]any{"number": o.OrderNumber, "totalKobo": o.TotalKobo, "tender": in.Tender, "shiftId": shiftID})
	})
	if err != nil {
		return nil, err
	}
	sale, err := s.Receipt(ctx, number)
	return &sale, err
}

// resolve prices each line from TechShop's listing and checks it can be sold from this store:
// every serialised unit scanned once, in stock here, of the listing's product and condition.
func (s *Service) resolve(ctx context.Context, tx *uow.Tx, storeID uuid.UUID, in []PosSaleLine) ([]sales.TillLine, error) {
	out := []sales.TillLine{}
	seen := map[string]bool{}
	for i, l := range in {
		rows, err := tx.Q.SalesListingLines(ctx, []uuid.UUID{l.ListingID})
		if err != nil {
			return nil, err
		}
		if len(rows) == 0 || rows[0].SellerType != "first_party" || rows[0].ListingStatus != "active" {
			return nil, httpx.Invalid("not_for_sale", "Line "+itoa(i+1)+" isn't on sale at TechShop.")
		}
		r := rows[0]
		v, err := tx.Q.CatalogGetVariant(ctx, r.VariantID)
		if err != nil {
			return nil, err
		}
		base := sales.TillLine{ListingID: r.ListingID, VariantID: r.VariantID, SellerID: r.SellerID, ProductName: r.ProductName, VariantName: r.VariantName,
			SKU: r.Sku, Condition: r.Condition, UnitPriceKobo: r.PriceKobo}
		if !v.IsSerialised {
			if len(l.Units) > 0 || l.Quantity < 1 {
				return nil, httpx.Invalid("quantity_required", "Line "+itoa(i+1)+" needs a quantity.")
			}
			base.Quantity = l.Quantity
			out = append(out, base)
			continue
		}
		if len(l.Units) == 0 {
			return nil, httpx.Invalid("units_required", "Scan the IMEI or serial of each "+r.ProductName+".")
		}
		for _, code := range l.Units {
			code = strings.TrimSpace(code)
			if seen[code] {
				return nil, httpx.Invalid("unit_repeated", code+" was scanned twice.")
			}
			seen[code] = true
			u, err := tx.Q.PosUnitInStore(ctx, store.PosUnitInStoreParams{Code: code, WarehouseID: storeID})
			if err != nil {
				return nil, notFound(err, "Device "+code)
			}
			if u.VariantID != r.VariantID || u.Condition != r.Condition || !u.FirstParty {
				return nil, httpx.Invalid("unit_mismatch", code+" isn't a "+r.ProductName+" ("+strings.ReplaceAll(r.Condition, "_", " ")+").")
			}
			n, err := tx.Q.PosSetUnitSold(ctx, store.PosSetUnitSoldParams{ID: u.ID, WarehouseID: &storeID})
			if err != nil {
				return nil, err
			}
			if n == 0 {
				return nil, httpx.Conflict("unit_unavailable", code+" isn't in stock in this store.")
			}
			line := base
			line.Quantity, line.DeviceUnitID = 1, &u.ID
			out = append(out, line)
		}
	}
	return out, nil
}

// PosReceipt is a till sale by its order number.
func (s *Service) Receipt(ctx context.Context, number string) (PosSale, error) {
	r, err := s.d.Q.PosSaleByNumber(ctx, strings.ToUpper(strings.TrimSpace(number)))
	if err != nil {
		return PosSale{}, notFound(err, "Sale")
	}
	ls, err := s.d.Q.PosSaleLines(ctx, r.OrderID)
	if err != nil {
		return PosSale{}, err
	}
	out := PosSale{Number: r.OrderNumber, StoreName: r.StoreName, StoreAddress: r.StoreAddress + ", " + r.StoreCity, TillLabel: r.TerminalLabel, SoldBy: r.SoldByName,
		SoldAt: r.PlacedAt, Tender: r.Tender, TotalKobo: r.TotalKobo, VATKobo: r.VatKobo, TenderedKobo: r.TenderedKobo, ChangeKobo: r.ChangeKobo,
		TerminalReference: r.TerminalReference, Lines: make([]PosReceiptLine, 0, len(ls))}
	for _, l := range ls {
		rl := PosReceiptLine{Description: l.ProductName + ", " + l.VariantName, SKU: l.Sku, Condition: l.Condition, Quantity: l.Quantity,
			UnitPriceKobo: l.UnitPriceKobo, LineTotalKobo: l.LineTotalKobo, Unit: l.Imei}
		if rl.Unit == nil {
			rl.Unit = l.SerialNumber
		}
		if l.WarrantyProvider != nil && l.WarrantyMonths != nil {
			rl.Warranty = warranty(*l.WarrantyProvider, *l.WarrantyMonths)
		}
		out.Lines = append(out.Lines, rl)
	}
	return out, nil
}

func warranty(provider string, months int16) string {
	if provider == "none" || months == 0 {
		return "No warranty"
	}
	who := map[string]string{"manufacturer": "Manufacturer", "techshop": "TechShop", "seller": "Seller"}[provider]
	return who + " warranty, " + itoa(int(months)) + " months"
}

func notFound(err error, what string) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound(what)
	}
	return err
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
