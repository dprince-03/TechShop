package purchasing

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/dprince-03/techshop/backend/internal/platform/auth"
	"github.com/dprince-03/techshop/backend/internal/platform/httpx"
	"github.com/dprince-03/techshop/backend/internal/platform/kit"
	"github.com/dprince-03/techshop/backend/internal/store"
)

// PurchaseOrder is a purchase order with its lines and deliveries.
type PurchaseOrder struct {
	Number        string              `json:"number"`
	Status        string              `json:"status" enum:"draft,awaiting_approval,sent,partially_received,received,cancelled"`
	SupplierID    uuid.UUID           `json:"supplierId"`
	SupplierName  string              `json:"supplierName"`
	WarehouseID   uuid.UUID           `json:"warehouseId"`
	ExpectedOn    *time.Time          `json:"expectedOn,omitempty"`
	Notes         *string             `json:"notes,omitempty"`
	TotalKobo     int64               `json:"totalKobo"`
	NeedsApproval bool                `json:"needsApproval" doc:"At or above the approval threshold"`
	CreatedBy     uuid.UUID           `json:"createdBy"`
	ApprovedBy    *uuid.UUID          `json:"approvedBy,omitempty"`
	CreatedAt     time.Time           `json:"createdAt"`
	SentAt        *time.Time          `json:"sentAt,omitempty"`
	CancelReason  *string             `json:"cancelReason,omitempty"`
	Lines         []PurchaseOrderLine `json:"lines"`
	Receipts      []GoodsInRow        `json:"receipts"`
}

// PurchaseOrderLine is one product on a purchase order.
type PurchaseOrderLine struct {
	ID               uuid.UUID `json:"id"`
	VariantID        uuid.UUID `json:"variantId"`
	SKU              string    `json:"sku"`
	Name             string    `json:"name"`
	Condition        string    `json:"condition"`
	Serialised       bool      `json:"serialised"`
	QuantityOrdered  int32     `json:"quantityOrdered"`
	QuantityReceived int32     `json:"quantityReceived"`
	UnitCostKobo     int64     `json:"unitCostKobo"`
}

// GoodsInRow is one delivery booked against a purchase order.
type GoodsInRow struct {
	ID         uuid.UUID `json:"id"`
	ReceivedAt time.Time `json:"receivedAt"`
	ReceivedBy string    `json:"receivedBy"`
	Units      int32     `json:"units"`
	Notes      *string   `json:"notes,omitempty"`
}

// PurchaseOrderRow is a purchase order in a list.
type PurchaseOrderRow struct {
	Number        string    `json:"number"`
	Status        string    `json:"status"`
	SupplierName  string    `json:"supplierName"`
	WarehouseName string    `json:"warehouseName"`
	TotalKobo     int64     `json:"totalKobo"`
	CreatedAt     time.Time `json:"createdAt"`
}

// PurchasableVariant is a product variant that can go on a purchase order.
type PurchasableVariant struct {
	ID         uuid.UUID `json:"id"`
	SKU        string    `json:"sku"`
	Name       string    `json:"name"`
	Serialised bool      `json:"serialised"`
}

// Order returns a purchase order by number.
func (s *Service) Order(ctx context.Context, number string) (PurchaseOrder, error) {
	po, err := s.d.Q.PurchasingOrderByNumber(ctx, strings.ToUpper(strings.TrimSpace(number)))
	if err != nil {
		return PurchaseOrder{}, httpx.NotFound("Purchase order")
	}
	sup, err := s.d.Q.PurchasingGetSupplier(ctx, po.SupplierID)
	if err != nil {
		return PurchaseOrder{}, err
	}
	lines, err := s.d.Q.PurchasingOrderLines(ctx, po.ID)
	if err != nil {
		return PurchaseOrder{}, err
	}
	rcs, err := s.d.Q.PurchasingReceipts(ctx, po.ID)
	if err != nil {
		return PurchaseOrder{}, err
	}
	out := PurchaseOrder{Number: po.PoNumber, Status: po.Status, SupplierID: po.SupplierID, SupplierName: sup.Name, WarehouseID: po.WarehouseID, ExpectedOn: po.ExpectedOn,
		Notes: po.Notes, TotalKobo: po.TotalKobo, NeedsApproval: po.TotalKobo >= s.d.Cfg.PurchaseApprovalThreshold, CreatedBy: po.CreatedBy, ApprovedBy: po.ApprovedBy,
		CreatedAt: po.CreatedAt, SentAt: po.SentAt, CancelReason: po.CancelReason, Lines: make([]PurchaseOrderLine, len(lines)), Receipts: make([]GoodsInRow, len(rcs))}
	for i, l := range lines {
		out.Lines[i] = PurchaseOrderLine{ID: l.ID, VariantID: l.VariantID, SKU: l.Sku, Name: l.ProductName + " " + l.VariantName, Condition: l.Condition, Serialised: l.IsSerialised,
			QuantityOrdered: l.QuantityOrdered, QuantityReceived: l.QuantityReceived, UnitCostKobo: l.UnitCostKobo}
	}
	for i, r := range rcs {
		out.Receipts[i] = GoodsInRow{ID: r.ID, ReceivedAt: r.ReceivedAt, ReceivedBy: r.ReceivedByName, Units: r.Units, Notes: r.Notes}
	}
	return out, nil
}

// Routes implements kit.Module.
func (s *Service) Routes(r *kit.Routes) {
	g := r.Public
	op := func(o httpx.Op) httpx.Op { o.Tag = "Staff · Purchasing"; o.Auth = []string{auth.AudStaff}; return o }
	type orderOut struct{ Body PurchaseOrder }
	type numberIn struct {
		Number string `path:"number" maxLength:"20"`
	}

	httpx.Register(g, op(httpx.Op{ID: "staffSuppliers", Method: http.MethodGet, Path: "/api/v1/staff/purchasing/suppliers", Perm: "purchasing.view", Summary: "Suppliers"}),
		func(ctx context.Context, in *struct {
			Status string `query:"status" enum:"active,on_hold,inactive,"`
		}) (*struct{ Body []Supplier }, error) {
			out, err := s.Suppliers(ctx, in.Status)
			return &struct{ Body []Supplier }{out}, err
		})
	httpx.Register(g, op(httpx.Op{ID: "staffCreateSupplier", Method: http.MethodPost, Path: "/api/v1/staff/purchasing/suppliers", Perm: "purchasing.manage", Status: 201, Summary: "Add a supplier"}),
		func(ctx context.Context, in *struct{ Body NewSupplier }) (*struct{ Body Supplier }, error) {
			out, err := s.CreateSupplier(ctx, in.Body)
			return &struct{ Body Supplier }{out}, err
		})
	httpx.Register(g, op(httpx.Op{ID: "staffSetSupplierStatus", Method: http.MethodPost, Path: "/api/v1/staff/purchasing/suppliers/{id}/status", Perm: "purchasing.manage",
		Summary: "Put a supplier on hold, retire or reactivate it"}),
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"id"`
			Body struct {
				Status string `json:"status" enum:"active,on_hold,inactive"`
				Reason string `json:"reason" minLength:"3" maxLength:"300"`
			}
		}) (*struct{ Body Supplier }, error) {
			out, err := s.SetSupplierStatus(ctx, in.ID, in.Body.Status, in.Body.Reason)
			return &struct{ Body Supplier }{out}, err
		})

	httpx.Register(g, op(httpx.Op{ID: "staffPurchasableVariants", Method: http.MethodGet, Path: "/api/v1/staff/purchasing/variants", Perm: "purchasing.manage",
		Summary: "Find products to order by SKU (prefix) or product name"}),
		func(ctx context.Context, in *struct {
			Q string `query:"q" minLength:"2" maxLength:"60"`
		}) (*struct{ Body []PurchasableVariant }, error) {
			q := strings.NewReplacer("%", "", "_", "").Replace(strings.TrimSpace(in.Q))
			rows, err := s.d.Q.PurchasingFindVariants(ctx, q)
			out := make([]PurchasableVariant, len(rows))
			for i, x := range rows {
				out[i] = PurchasableVariant{ID: x.ID, SKU: x.Sku, Name: x.ProductName + " " + x.VariantName, Serialised: x.IsSerialised}
			}
			return &struct{ Body []PurchasableVariant }{out}, err
		})
	httpx.Register(g, op(httpx.Op{ID: "staffPurchaseOrders", Method: http.MethodGet, Path: "/api/v1/staff/purchasing/orders", Perm: "purchasing.view", Summary: "Purchase orders (newest first)"}),
		func(ctx context.Context, in *struct {
			Status     string `query:"status" enum:"draft,awaiting_approval,sent,partially_received,received,cancelled,"`
			SupplierID string `query:"supplierId"`
		}) (*struct{ Body []PurchaseOrderRow }, error) {
			p := store.PurchasingOrdersParams{Status: opt(in.Status)}
			if id, err := uuid.Parse(in.SupplierID); err == nil {
				p.SupplierID = &id
			}
			rows, err := s.d.Q.PurchasingOrders(ctx, p)
			out := make([]PurchaseOrderRow, len(rows))
			for i, x := range rows {
				out[i] = PurchaseOrderRow{Number: x.PoNumber, Status: x.Status, SupplierName: x.SupplierName, WarehouseName: x.WarehouseName, TotalKobo: x.TotalKobo, CreatedAt: x.CreatedAt}
			}
			return &struct{ Body []PurchaseOrderRow }{out}, err
		})
	httpx.Register(g, op(httpx.Op{ID: "staffCreatePurchaseOrder", Method: http.MethodPost, Path: "/api/v1/staff/purchasing/orders", Perm: "purchasing.manage", Status: 201,
		Summary: "Save a draft purchase order"}),
		func(ctx context.Context, in *struct{ Body NewPurchaseOrder }) (*orderOut, error) {
			out, err := s.CreateOrder(ctx, in.Body)
			return &orderOut{out}, err
		})
	httpx.Register(g, op(httpx.Op{ID: "staffPurchaseOrder", Method: http.MethodGet, Path: "/api/v1/staff/purchasing/orders/{number}", Perm: "purchasing.view", Summary: "A purchase order"}),
		func(ctx context.Context, in *numberIn) (*orderOut, error) {
			out, err := s.Order(ctx, in.Number)
			return &orderOut{out}, err
		})
	httpx.Register(g, op(httpx.Op{ID: "staffSubmitPurchaseOrder", Method: http.MethodPost, Path: "/api/v1/staff/purchasing/orders/{number}/submit", Perm: "purchasing.manage",
		Summary: "Send to the supplier, or to finance for approval at or above the threshold"}),
		func(ctx context.Context, in *numberIn) (*orderOut, error) {
			out, err := s.Submit(ctx, in.Number)
			return &orderOut{out}, err
		})
	httpx.Register(g, op(httpx.Op{ID: "staffDecidePurchaseOrder", Method: http.MethodPost, Path: "/api/v1/staff/purchasing/orders/{number}/decision", Perm: "purchasing.approve",
		Summary: "Approve or reject a large purchase order (not your own)"}),
		func(ctx context.Context, in *struct {
			Number string `path:"number" maxLength:"20"`
			Body   struct {
				Approve bool   `json:"approve"`
				Reason  string `json:"reason,omitempty" maxLength:"300" doc:"Required to reject"`
			}
		}) (*orderOut, error) {
			out, err := s.Decide(ctx, in.Number, in.Body.Approve, in.Body.Reason)
			return &orderOut{out}, err
		})
	httpx.Register(g, op(httpx.Op{ID: "staffCancelPurchaseOrder", Method: http.MethodPost, Path: "/api/v1/staff/purchasing/orders/{number}/cancel", Perm: "purchasing.manage",
		Summary: "Cancel a purchase order nothing has been received on"}),
		func(ctx context.Context, in *struct {
			Number string `path:"number" maxLength:"20"`
			Body   struct {
				Reason string `json:"reason" minLength:"3" maxLength:"300"`
			}
		}) (*orderOut, error) {
			out, err := s.Cancel(ctx, in.Number, in.Body.Reason)
			return &orderOut{out}, err
		})
	httpx.Register(g, op(httpx.Op{ID: "staffReceiveGoods", Method: http.MethodPost, Path: "/api/v1/staff/purchasing/orders/{number}/receipts", Perm: "purchasing.manage", Status: 201,
		Summary: "Book a delivery: stock in, IMEIs checked against the blocklist"}),
		func(ctx context.Context, in *struct {
			Number string `path:"number" maxLength:"20"`
			Body   GoodsDelivery
		}) (*orderOut, error) {
			out, err := s.Receive(ctx, in.Number, in.Body)
			return &orderOut{out}, err
		})
}
