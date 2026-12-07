package pos

import (
	"context"
	"net/http"

	"github.com/google/uuid"

	"github.com/dprince-03/techshop/backend/internal/platform/auth"
	"github.com/dprince-03/techshop/backend/internal/platform/httpx"
	"github.com/dprince-03/techshop/backend/internal/platform/idempotency"
	"github.com/dprince-03/techshop/backend/internal/platform/kit"
)

// Routes implements kit.Module.
func (s *Service) Routes(r *kit.Routes) {
	g := r.Public
	op := func(o httpx.Op) httpx.Op { o.Tag = "Staff · POS"; o.Auth = []string{auth.AudStaff}; return o }
	type tillOut struct{ Body PosTill }
	type shiftOut struct{ Body PosShift }
	type idIn struct {
		ID uuid.UUID `path:"id"`
	}

	httpx.Register(g, op(httpx.Op{ID: "posStores", Method: http.MethodGet, Path: "/api/v1/staff/pos/stores", Perm: "pos.sell", Summary: "Stores with tills"}),
		func(ctx context.Context, _ *struct{}) (*struct{ Body []PosStore }, error) {
			out, err := s.Stores(ctx)
			return &struct{ Body []PosStore }{out}, err
		})
	httpx.Register(g, op(httpx.Op{ID: "posTills", Method: http.MethodGet, Path: "/api/v1/staff/pos/tills", Perm: "pos.sell", Summary: "Tills, and who has a shift open on each"}),
		func(ctx context.Context, in *struct {
			StoreID string `query:"storeId" format:"uuid"`
		}) (*struct{ Body []PosTill }, error) {
			var id *uuid.UUID
			if in.StoreID != "" {
				x := uuid.MustParse(in.StoreID)
				id = &x
			}
			out, err := s.Tills(ctx, id)
			return &struct{ Body []PosTill }{out}, err
		})
	httpx.Register(g, op(httpx.Op{ID: "posAddTill", Method: http.MethodPost, Path: "/api/v1/staff/pos/tills", Perm: "pos.close_shift", Status: 201, Summary: "Add a till to a store"}),
		func(ctx context.Context, in *struct{ Body PosNewTill }) (*tillOut, error) {
			out, err := s.AddTill(ctx, in.Body)
			return &tillOut{out}, err
		})
	httpx.Register(g, op(httpx.Op{ID: "posSetTillStatus", Method: http.MethodPost, Path: "/api/v1/staff/pos/tills/{id}/status", Perm: "pos.close_shift",
		Summary: "Retire a till, or bring it back"}),
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"id"`
			Body struct {
				Status string `json:"status" enum:"active,retired"`
			}
		}) (*tillOut, error) {
			out, err := s.SetTillStatus(ctx, in.ID, in.Body.Status)
			return &tillOut{out}, err
		})

	httpx.Register(g, op(httpx.Op{ID: "posOpenShift", Method: http.MethodPost, Path: "/api/v1/staff/pos/shifts", Perm: "pos.sell", Status: 201,
		Summary: "Open a shift on a till with the opening float"}),
		func(ctx context.Context, in *struct{ Body PosOpenShiftInput }) (*shiftOut, error) {
			out, err := s.OpenShift(ctx, in.Body)
			return &shiftOut{out}, err
		})
	httpx.Register(g, op(httpx.Op{ID: "posCurrentShift", Method: http.MethodGet, Path: "/api/v1/staff/pos/shifts/current", Perm: "pos.sell", Summary: "Your open shift (404 when none)"}),
		func(ctx context.Context, _ *struct{}) (*shiftOut, error) {
			out, err := s.CurrentShift(ctx)
			return &shiftOut{out}, err
		})
	httpx.Register(g, op(httpx.Op{ID: "posShifts", Method: http.MethodGet, Path: "/api/v1/staff/pos/shifts", Perm: "pos.close_shift", Summary: "Recent shifts, newest first"}),
		func(ctx context.Context, in *struct {
			Status string `query:"status" enum:"open,closed,"`
		}) (*struct{ Body []PosShiftRow }, error) {
			var open *bool
			if in.Status != "" {
				v := in.Status == "open"
				open = &v
			}
			out, err := s.Shifts(ctx, open)
			return &struct{ Body []PosShiftRow }{out}, err
		})
	httpx.Register(g, op(httpx.Op{ID: "posShift", Method: http.MethodGet, Path: "/api/v1/staff/pos/shifts/{id}", Perm: "pos.sell",
		Summary: "A shift and its receipts (its cashier, or anyone who closes shifts); cash figures once closed"}),
		func(ctx context.Context, in *idIn) (*shiftOut, error) {
			out, err := s.ShiftFor(ctx, in.ID)
			return &shiftOut{out}, err
		})
	httpx.Register(g, op(httpx.Op{ID: "posCloseShift", Method: http.MethodPost, Path: "/api/v1/staff/pos/shifts/{id}/close", Perm: "pos.close_shift",
		Summary: "Close a shift with the counted cash (not your own); the difference is posted"}),
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"id"`
			Body PosCloseShiftInput
		}) (*shiftOut, error) {
			out, err := s.CloseShift(ctx, in.ID, in.Body)
			return &shiftOut{out}, err
		})

	httpx.Register(g, op(httpx.Op{ID: "posLookup", Method: http.MethodGet, Path: "/api/v1/staff/pos/items", Perm: "pos.sell",
		Summary: "What a scanned code (IMEI, serial, SKU or barcode) sells as at your till"}),
		func(ctx context.Context, in *struct {
			Code string `query:"code" required:"true" maxLength:"60"`
		}) (*struct{ Body []PosItem }, error) {
			out, err := s.Lookup(ctx, in.Code)
			return &struct{ Body []PosItem }{out}, err
		})
	httpx.Register(g, op(httpx.Op{ID: "posSell", Method: http.MethodPost, Path: "/api/v1/staff/pos/sales", Perm: "pos.sell", Status: 201,
		Summary: "Record a sale on your open shift (idempotent); prices come from the listings"}),
		func(ctx context.Context, in *struct {
			Key  string `header:"Idempotency-Key" required:"true"`
			Body PosSaleInput
		}) (*struct {
			Replayed bool `header:"Idempotent-Replayed"`
			Body     PosSale
		}, error) {
			p := httpx.MustPrincipal(ctx)
			out, replayed, err := idempotency.Do(ctx, s.d.Idem, "pos.sale", in.Key, &p.UserID, http.MethodPost, "/api/v1/staff/pos/sales", in.Body,
				func() (*PosSale, error) { return s.Sell(ctx, in.Key, in.Body) })
			if err != nil {
				return nil, err
			}
			return &struct {
				Replayed bool `header:"Idempotent-Replayed"`
				Body     PosSale
			}{replayed, *out}, nil
		})
	httpx.Register(g, op(httpx.Op{ID: "posReceipt", Method: http.MethodGet, Path: "/api/v1/staff/pos/sales/{number}", Perm: "pos.sell", Summary: "A till receipt"}),
		func(ctx context.Context, in *struct {
			Number string `path:"number" maxLength:"20"`
		}) (*struct{ Body PosSale }, error) {
			out, err := s.Receipt(ctx, in.Number)
			return &struct{ Body PosSale }{out}, err
		})
}
