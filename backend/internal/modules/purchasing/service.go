// Package purchasing buys stock from suppliers: purchase orders (finance approves large ones,
// never the person who raised them) and goods receipts that put stock in through inventory
// (orders-fulfilment.md §5 and §9; docs/plan.md 2026-12-07).
package purchasing

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/dprince-03/techshop/backend/internal/modules/inventory"
	"github.com/dprince-03/techshop/backend/internal/modules/risk"
	"github.com/dprince-03/techshop/backend/internal/platform/httpx"
	"github.com/dprince-03/techshop/backend/internal/platform/jobs"
	"github.com/dprince-03/techshop/backend/internal/platform/kit"
	"github.com/dprince-03/techshop/backend/internal/platform/outbox"
	"github.com/dprince-03/techshop/backend/internal/platform/uow"
	"github.com/dprince-03/techshop/backend/internal/store"
	"github.com/dprince-03/techshop/backend/pkg/validate"
)

// Service is the purchasing module.
type Service struct {
	d    *kit.Deps
	inv  *inventory.Service
	risk *risk.Service
}

// New builds the module.
func New(d *kit.Deps, inv *inventory.Service, rk *risk.Service) *Service {
	return &Service{d: d, inv: inv, risk: rk}
}

// Name implements kit.Module.
func (s *Service) Name() string { return "purchasing" }

// Jobs implements kit.Module.
func (s *Service) Jobs(*jobs.Registry) {}

// Events implements kit.Module.
func (s *Service) Events(*outbox.Relay) {}

// ---- Suppliers

// Supplier is a company TechShop buys stock from.
type Supplier struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	RCNumber    *string   `json:"rcNumber,omitempty"`
	ContactName *string   `json:"contactName,omitempty"`
	Email       *string   `json:"email,omitempty"`
	Phone       *string   `json:"phone,omitempty"`
	Status      string    `json:"status" enum:"active,on_hold,inactive"`
	CreatedAt   time.Time `json:"createdAt"`
}

func supplierView(x store.PurchasingSupplier) Supplier {
	return Supplier{ID: x.ID, Name: x.Name, RCNumber: x.RcNumber, ContactName: x.ContactName, Email: x.Email, Phone: x.Phone, Status: x.Status, CreatedAt: x.CreatedAt}
}

// NewSupplier is what purchasing enters for a new supplier.
type NewSupplier struct {
	Name        string `json:"name" minLength:"2" maxLength:"120"`
	RCNumber    string `json:"rcNumber,omitempty" maxLength:"20" doc:"CAC registration number"`
	ContactName string `json:"contactName,omitempty" maxLength:"120"`
	Email       string `json:"email,omitempty" format:"email" maxLength:"254"`
	Phone       string `json:"phone,omitempty" maxLength:"20"`
}

// CreateSupplier adds a supplier (names and RC numbers are unique).
func (s *Service) CreateSupplier(ctx context.Context, in NewSupplier) (Supplier, error) {
	var out Supplier
	phone := strings.TrimSpace(in.Phone)
	if phone != "" {
		if phone = validate.NormalisePhone(phone); phone == "" {
			return out, httpx.Invalid("invalid_phone", "Use a Nigerian phone number.")
		}
	}
	err := s.d.Runner.Run(ctx, func(tx *uow.Tx) error {
		x, err := tx.Q.PurchasingCreateSupplier(ctx, store.PurchasingCreateSupplierParams{Name: strings.TrimSpace(in.Name), RcNumber: opt(strings.ToUpper(strings.TrimSpace(in.RCNumber))),
			ContactName: opt(strings.TrimSpace(in.ContactName)), Email: opt(strings.ToLower(strings.TrimSpace(in.Email))), Phone: opt(phone)})
		if err != nil {
			if p := httpx.DB(err, "supplier"); p != nil {
				var prob *httpx.Problem
				if errors.As(p, &prob) && prob.Status == 409 {
					return httpx.Conflict("supplier_exists", "A supplier with this name or RC number already exists.")
				}
				return p
			}
			return err
		}
		out = supplierView(x)
		return tx.Audit("supplier.created", "supplier", x.ID.String(), in)
	})
	return out, err
}

// SetSupplierStatus puts a supplier on hold or retires it (no new purchase orders then).
func (s *Service) SetSupplierStatus(ctx context.Context, id uuid.UUID, status, reason string) (Supplier, error) {
	var out Supplier
	err := s.d.Runner.Run(ctx, func(tx *uow.Tx) error {
		x, err := tx.Q.PurchasingSetSupplierStatus(ctx, store.PurchasingSetSupplierStatusParams{ID: id, Status: status})
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound("Supplier")
		}
		if err != nil {
			return err
		}
		out = supplierView(x)
		return tx.Audit("supplier.status_changed", "supplier", id.String(), map[string]any{"status": status, "reason": reason})
	})
	return out, err
}

// Suppliers lists suppliers, optionally by status.
func (s *Service) Suppliers(ctx context.Context, status string) ([]Supplier, error) {
	rows, err := s.d.Q.PurchasingSuppliers(ctx, opt(status))
	out := make([]Supplier, len(rows))
	for i, x := range rows {
		out[i] = supplierView(x)
	}
	return out, err
}

// ---- Purchase orders

// NewPurchaseOrder is a draft purchase order.
type NewPurchaseOrder struct {
	SupplierID  uuid.UUID         `json:"supplierId"`
	WarehouseID uuid.UUID         `json:"warehouseId" doc:"Where the supplier delivers"`
	ExpectedOn  string            `json:"expectedOn,omitempty" format:"date"`
	Notes       string            `json:"notes,omitempty" maxLength:"500"`
	Lines       []NewPurchaseLine `json:"lines" minItems:"1" maxItems:"100"`
}

// NewPurchaseLine is one product on a purchase order.
type NewPurchaseLine struct {
	VariantID    uuid.UUID `json:"variantId"`
	Condition    string    `json:"condition,omitempty" enum:"new,uk_used,refurbished,open_box" default:"new"`
	Quantity     int32     `json:"quantity" minimum:"1" maximum:"100000"`
	UnitCostKobo int64     `json:"unitCostKobo" minimum:"1" doc:"Agreed cost per unit, VAT inclusive"`
}

// CreateOrder saves a draft purchase order.
func (s *Service) CreateOrder(ctx context.Context, in NewPurchaseOrder) (PurchaseOrder, error) {
	p := httpx.MustPrincipal(ctx)
	var expected *time.Time
	if in.ExpectedOn != "" {
		d, err := time.Parse(time.DateOnly, in.ExpectedOn)
		if err != nil {
			return PurchaseOrder{}, httpx.Invalid("invalid_date", "expectedOn must be a date (YYYY-MM-DD).")
		}
		expected = &d
	}
	var number string
	err := s.d.Runner.Run(ctx, func(tx *uow.Tx) error {
		sup, err := tx.Q.PurchasingGetSupplier(ctx, in.SupplierID)
		if err != nil {
			return httpx.Invalid("unknown_supplier", "Choose an existing supplier.")
		}
		if sup.Status != "active" {
			return httpx.Conflict("supplier_not_active", "This supplier is "+strings.ReplaceAll(sup.Status, "_", " ")+"; no new purchase orders.")
		}
		po, err := tx.Q.PurchasingCreateOrder(ctx, store.PurchasingCreateOrderParams{SupplierID: sup.ID, WarehouseID: in.WarehouseID, ExpectedOn: expected,
			Notes: opt(strings.TrimSpace(in.Notes)), CreatedBy: p.UserID})
		if err != nil {
			return httpx.DB(err, "purchase order")
		}
		for _, l := range in.Lines {
			cond := l.Condition
			if cond == "" {
				cond = "new"
			}
			if _, err := tx.Q.PurchasingAddLine(ctx, store.PurchasingAddLineParams{PurchaseOrderID: po.ID, VariantID: l.VariantID, Condition: cond,
				QuantityOrdered: l.Quantity, UnitCostKobo: l.UnitCostKobo}); err != nil {
				if p := httpx.DB(err, "purchase order line"); p != nil {
					var prob *httpx.Problem
					if errors.As(p, &prob) && prob.Status == 409 {
						return httpx.Invalid("duplicate_line", "Each product and condition appears once; change the quantity instead.")
					}
					return p
				}
				return err
			}
		}
		if _, err := tx.Q.PurchasingSetTotal(ctx, po.ID); err != nil {
			return err
		}
		number = po.PoNumber
		return tx.Audit("purchase_order.created", "purchase_order", po.ID.String(), map[string]any{"number": po.PoNumber, "supplier": sup.Name, "lines": len(in.Lines)})
	})
	if err != nil {
		return PurchaseOrder{}, err
	}
	return s.Order(ctx, number)
}

// Submit sends a draft on: below the threshold straight to the supplier, at or above it to
// finance for approval.
func (s *Service) Submit(ctx context.Context, number string) (PurchaseOrder, error) {
	err := s.d.Runner.Run(ctx, func(tx *uow.Tx) error {
		po, err := s.lock(ctx, tx, number)
		if err != nil {
			return err
		}
		if po.Status != "draft" {
			return httpx.Conflict("not_draft", "Only a draft can be submitted.")
		}
		sup, err := tx.Q.PurchasingGetSupplier(ctx, po.SupplierID)
		if err != nil {
			return err
		}
		if sup.Status != "active" {
			return httpx.Conflict("supplier_not_active", "This supplier is "+strings.ReplaceAll(sup.Status, "_", " ")+"; the order can't be sent.")
		}
		status := "sent"
		if po.TotalKobo >= s.d.Cfg.PurchaseApprovalThreshold {
			status = "awaiting_approval"
		}
		if _, err := tx.Q.PurchasingSubmit(ctx, store.PurchasingSubmitParams{ID: po.ID, Status: status}); err != nil {
			return err
		}
		return tx.Audit("purchase_order.submitted", "purchase_order", po.ID.String(), map[string]any{"number": number, "status": status, "totalKobo": po.TotalKobo})
	})
	if err != nil {
		return PurchaseOrder{}, err
	}
	return s.Order(ctx, number)
}

// Decide approves or rejects (back to draft) an order awaiting approval. The approver can't be
// the person who raised it (also a database check).
func (s *Service) Decide(ctx context.Context, number string, approve bool, reason string) (PurchaseOrder, error) {
	p := httpx.MustPrincipal(ctx)
	err := s.d.Runner.Run(ctx, func(tx *uow.Tx) error {
		po, err := s.lock(ctx, tx, number)
		if err != nil {
			return err
		}
		if po.Status != "awaiting_approval" {
			return httpx.Conflict("not_awaiting_approval", "This purchase order isn't waiting for approval.")
		}
		if po.CreatedBy == p.UserID {
			return httpx.E(403, "separation_of_duties", "You raised this purchase order; another approver must decide.")
		}
		action := "purchase_order.rejected"
		if approve {
			action = "purchase_order.approved"
			_, err = tx.Q.PurchasingApprove(ctx, store.PurchasingApproveParams{ID: po.ID, ApprovedBy: &p.UserID})
		} else {
			if strings.TrimSpace(reason) == "" {
				return httpx.Invalid("reason_required", "Say why it's rejected so the buyer can fix it.")
			}
			_, err = tx.Q.PurchasingReject(ctx, po.ID)
		}
		if err != nil {
			return err
		}
		return tx.Audit(action, "purchase_order", po.ID.String(), map[string]any{"number": number, "totalKobo": po.TotalKobo, "reason": reason})
	})
	if err != nil {
		return PurchaseOrder{}, err
	}
	return s.Order(ctx, number)
}

// Cancel stops an order nothing has been received on.
func (s *Service) Cancel(ctx context.Context, number, reason string) (PurchaseOrder, error) {
	err := s.d.Runner.Run(ctx, func(tx *uow.Tx) error {
		po, err := s.lock(ctx, tx, number)
		if err != nil {
			return err
		}
		if _, err := tx.Q.PurchasingCancel(ctx, store.PurchasingCancelParams{ID: po.ID, CancelReason: &reason}); errors.Is(err, pgx.ErrNoRows) {
			return httpx.Conflict("cannot_cancel", "Only orders with nothing received yet can be cancelled.")
		} else if err != nil {
			return err
		}
		return tx.Audit("purchase_order.cancelled", "purchase_order", po.ID.String(), map[string]any{"number": number, "reason": reason})
	})
	if err != nil {
		return PurchaseOrder{}, err
	}
	return s.Order(ctx, number)
}

func (s *Service) lock(ctx context.Context, tx *uow.Tx, number string) (store.PurchasingPurchaseOrder, error) {
	po, err := tx.Q.PurchasingOrderForUpdate(ctx, strings.ToUpper(strings.TrimSpace(number)))
	if errors.Is(err, pgx.ErrNoRows) {
		return po, httpx.NotFound("Purchase order")
	}
	return po, err
}

// ---- Goods receipts

// overReceipt is how far above the ordered quantity a delivery may go (5 %, also a database check).
const overReceiptPercent = 5

// GoodsDelivery is what arrived from the supplier.
type GoodsDelivery struct {
	Notes string              `json:"notes,omitempty" maxLength:"500" doc:"GoodsDelivery note number, damage seen, and so on"`
	Lines []GoodsDeliveryLine `json:"lines" minItems:"1" maxItems:"100"`
}

// GoodsDeliveryLine is what arrived for one PO line. Serialised products list every unit.
type GoodsDeliveryLine struct {
	LineID   uuid.UUID           `json:"lineId"`
	Quantity int32               `json:"quantity" minimum:"1" maximum:"100000"`
	Units    []GoodsDeliveryUnit `json:"units,omitempty" maxItems:"500" doc:"One per unit for serialised products (IMEI or serial number)"`
}

// GoodsDeliveryUnit is one serialised device.
type GoodsDeliveryUnit struct {
	IMEI   string `json:"imei,omitempty" pattern:"^([0-9]{15})?$"`
	Serial string `json:"serial,omitempty" maxLength:"60"`
}

// Receive books a delivery: stock in for each line at the PO's unit cost (serialised units keep
// their own cost; other stock updates the weighted average). Every IMEI is checked first; a
// blocklisted one stops the whole delivery and opens a risk case, so it never enters stock.
func (s *Service) Receive(ctx context.Context, number string, in GoodsDelivery) (PurchaseOrder, error) {
	p := httpx.MustPrincipal(ctx)
	if blocked, err := s.blocked(ctx, in); err != nil {
		return PurchaseOrder{}, err
	} else if blocked != "" {
		if err := s.quarantine(ctx, number, blocked); err != nil {
			return PurchaseOrder{}, err
		}
		return PurchaseOrder{}, httpx.Invalid("device_blocked", "IMEI "+blocked+" is on the stolen or blocked list. Keep the device aside; a risk case was opened and nothing from this delivery was booked.")
	}
	err := s.d.Runner.Run(ctx, func(tx *uow.Tx) error {
		po, err := s.lock(ctx, tx, number)
		if err != nil {
			return err
		}
		if po.Status != "sent" && po.Status != "partially_received" {
			return httpx.Conflict("not_receivable", "Only a sent purchase order can be received against.")
		}
		lines, err := tx.Q.PurchasingOrderLines(ctx, po.ID)
		if err != nil {
			return err
		}
		fp, err := tx.Q.SellersGetFirstParty(ctx)
		if err != nil {
			return err
		}
		gr, err := tx.Q.PurchasingCreateReceipt(ctx, store.PurchasingCreateReceiptParams{PurchaseOrderID: po.ID, ReceivedBy: p.UserID, Notes: opt(strings.TrimSpace(in.Notes))})
		if err != nil {
			return err
		}
		seen := map[uuid.UUID]bool{}
		for _, d := range in.Lines {
			i := slices.IndexFunc(lines, func(l store.PurchasingOrderLinesRow) bool { return l.ID == d.LineID })
			if i < 0 || seen[d.LineID] {
				return httpx.Invalid("unknown_line", "Each line must be on this purchase order, once.")
			}
			seen[d.LineID] = true
			if err := s.receiveLine(ctx, tx, po, lines[i], d, gr.ID, fp.ID, p.UserID); err != nil {
				return err
			}
		}
		po, err = tx.Q.PurchasingSetReceivedStatus(ctx, po.ID)
		if err != nil {
			return err
		}
		tx.Emit("purchase_order", po.ID, "purchase_order.received", map[string]any{"purchaseOrderId": po.ID, "receiptId": gr.ID, "status": po.Status})
		return tx.Audit("goods.received", "purchase_order", po.ID.String(), map[string]any{"number": po.PoNumber, "receipt": gr.ID, "lines": len(in.Lines), "status": po.Status})
	})
	if err != nil {
		return PurchaseOrder{}, err
	}
	return s.Order(ctx, number)
}

func (s *Service) receiveLine(ctx context.Context, tx *uow.Tx, po store.PurchasingPurchaseOrder, l store.PurchasingOrderLinesRow, d GoodsDeliveryLine, receiptID, owner, actor uuid.UUID) error {
	limit := l.QuantityOrdered + l.QuantityOrdered*overReceiptPercent/100
	if l.QuantityReceived+d.Quantity > limit {
		return httpx.Invalid("over_receipt", l.Sku+": that's more than 5 % over what was ordered. Receive up to the order and raise a new purchase order for the rest.")
	}
	if _, err := tx.Q.PurchasingReceiveLine(ctx, store.PurchasingReceiveLineParams{ID: l.ID, QuantityReceived: d.Quantity}); err != nil {
		return err
	}
	if err := tx.Q.PurchasingAddReceiptLine(ctx, store.PurchasingAddReceiptLineParams{GoodsReceiptID: receiptID, PurchaseOrderLineID: l.ID, Quantity: d.Quantity}); err != nil {
		return err
	}
	if l.IsSerialised {
		if len(d.Units) != int(d.Quantity) {
			return httpx.Invalid("units_required", l.Sku+" is serialised: scan one IMEI or serial number per unit received.")
		}
		cost := l.UnitCostKobo
		for _, u := range d.Units {
			if u.IMEI == "" && strings.TrimSpace(u.Serial) == "" {
				return httpx.Invalid("imei_or_serial_required", "Each unit needs an IMEI or a serial number.")
			}
			if _, err := s.inv.ReceiveUnit(ctx, tx, l.VariantID, po.WarehouseID, owner, l.Condition, u.IMEI, strings.TrimSpace(u.Serial), "purchase", &cost,
				"goods_receipt", &receiptID, &actor); err != nil {
				return err
			}
		}
		return nil
	}
	if len(d.Units) > 0 {
		return httpx.Invalid("not_serialised", l.Sku+" isn't serialised; send a quantity only.")
	}
	if _, err := s.inv.Apply(ctx, tx, inventory.Move{WarehouseID: po.WarehouseID, VariantID: l.VariantID, Condition: l.Condition, OwnerSellerID: owner,
		Delta: d.Quantity, Reason: "purchase_receipt", RefType: "goods_receipt", RefID: &receiptID, Actor: &actor}); err != nil {
		return err
	}
	return tx.Q.InventoryUpsertCost(ctx, store.InventoryUpsertCostParams{VariantID: l.VariantID, Condition: l.Condition, WarehouseID: po.WarehouseID,
		OwnerSellerID: owner, AvgCostKobo: l.UnitCostKobo, QuantityBasis: d.Quantity})
}

// blocked returns the first blocklisted IMEI in a delivery ("" when none).
func (s *Service) blocked(ctx context.Context, in GoodsDelivery) (string, error) {
	for _, l := range in.Lines {
		for _, u := range l.Units {
			if u.IMEI == "" {
				continue
			}
			b, err := s.d.Q.InventoryIsBlocklisted(ctx, u.IMEI)
			if err != nil || b {
				return u.IMEI, err
			}
		}
	}
	return "", nil
}

// quarantine opens a risk case for a blocked device found at intake. It commits on its own,
// because the delivery itself is refused.
func (s *Service) quarantine(ctx context.Context, number, imei string) error {
	po, err := s.d.Q.PurchasingOrderByNumber(ctx, strings.ToUpper(strings.TrimSpace(number)))
	if err != nil {
		return httpx.NotFound("Purchase order")
	}
	return s.d.Runner.Run(ctx, func(tx *uow.Tx) error {
		if _, err := s.risk.OpenCase(ctx, tx, risk.NewCase{Kind: "device", SubjectType: "purchase_order", SubjectID: po.ID, Score: 90, Block: true,
			Reason: "Blocklisted IMEI " + imei + " in a delivery against " + po.PoNumber}); err != nil {
			return err
		}
		tx.Emit("device", po.ID, "device.blocked_at_intake", map[string]any{"imei": imei, "via": "purchase", "purchaseOrder": po.PoNumber})
		return tx.Audit("device.blocked_at_intake", "purchase_order", po.ID.String(), map[string]any{"imei": imei})
	})
}

func opt(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
