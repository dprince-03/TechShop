package cars

import (
	"context"
	"net/http"

	"github.com/google/uuid"

	"github.com/dprince-03/techshop/backend/internal/platform/auth"
	"github.com/dprince-03/techshop/backend/internal/platform/httpx"
	"github.com/dprince-03/techshop/backend/internal/platform/kit"
)

// shoppers may be signed in when they book (optional).
var shoppers = []string{auth.AudMarket, auth.AudCustomerApp}

// Routes implements kit.Module.
func (s *Service) Routes(r *kit.Routes) {
	s.publicRoutes(r)
	s.staffRoutes(r)
}

func (s *Service) publicRoutes(r *kit.Routes) {
	g := r.Public
	type slugIn struct {
		Slug string `path:"slug" maxLength:"120"`
	}
	httpx.Register(g, httpx.Op{ID: "cars", Method: http.MethodGet, Path: "/api/v1/cars", Tag: "Cars", Summary: "Cars for sale, filtered and sorted (24 a page)"},
		func(ctx context.Context, in *CarFilter) (*struct{ Body CarPage }, error) {
			out, err := s.Browse(ctx, *in)
			return &struct{ Body CarPage }{out}, err
		})
	httpx.Register(g, httpx.Op{ID: "car", Method: http.MethodGet, Path: "/api/v1/cars/{slug}", Tag: "Cars", Summary: "A car's page: photos, checked papers, inspection, similar cars"},
		func(ctx context.Context, in *slugIn) (*struct{ Body PublicCar }, error) {
			out, err := s.Car(ctx, in.Slug)
			return &struct{ Body PublicCar }{out}, err
		})
	httpx.Register(g, httpx.Op{ID: "requestCarViewing", Method: http.MethodPost, Path: "/api/v1/cars/{slug}/viewings", Tag: "Cars", Auth: shoppers, Optional: true,
		Status: 201, MaxBody: 8 << 10, Summary: "Ask to see a car (signed in or not); we call to confirm"},
		func(ctx context.Context, in *struct {
			Slug string `path:"slug" maxLength:"120"`
			Body ViewingRequest
		}) (*struct{ Body ViewingReceipt }, error) {
			out, err := s.RequestViewing(ctx, in.Slug, in.Body)
			return &struct{ Body ViewingReceipt }{out}, err
		})
	httpx.Register(g, httpx.Op{ID: "askCarFinancing", Method: http.MethodPost, Path: "/api/v1/cars/{slug}/financing", Tag: "Cars", Auth: shoppers, Optional: true,
		Status: 201, MaxBody: 8 << 10, Summary: "Ask about paying for a car over time"},
		func(ctx context.Context, in *struct {
			Slug string `path:"slug" maxLength:"120"`
			Body FinancingRequest
		}) (*struct{ Body FinancingReceipt }, error) {
			out, err := s.AskFinancing(ctx, in.Slug, in.Body)
			return &struct{ Body FinancingReceipt }{out}, err
		})
}

func (s *Service) staffRoutes(r *kit.Routes) {
	g := r.Public
	st := func(perm string, o httpx.Op) httpx.Op {
		o.Tag, o.Auth, o.Perm = "Staff · Cars", []string{auth.AudStaff}, perm
		return o
	}
	type carOut struct{ Body StaffCar }
	type idIn struct {
		ID uuid.UUID `path:"id"`
	}

	httpx.Register(g, st("cars.view", httpx.Op{ID: "staffCarSellers", Method: http.MethodGet, Path: "/api/v1/staff/cars/sellers", Summary: "Who a car can be listed for"}),
		func(ctx context.Context, _ *struct{}) (*struct{ Body []CarSeller }, error) {
			out, err := s.Sellers(ctx)
			return &struct{ Body []CarSeller }{out}, err
		})
	httpx.Register(g, st("cars.view", httpx.Op{ID: "staffCars", Method: http.MethodGet, Path: "/api/v1/staff/cars", Summary: "Car listings, newest first"}),
		func(ctx context.Context, in *struct {
			Status string `query:"status" enum:"draft,in_review,active,reserved,sold,withdrawn,"`
			Q      string `query:"q" maxLength:"80"`
		}) (*struct{ Body []CarRow }, error) {
			out, err := s.List(ctx, in.Status, in.Q)
			return &struct{ Body []CarRow }{out}, err
		})
	httpx.Register(g, st("cars.manage", httpx.Op{ID: "staffCreateCar", Method: http.MethodPost, Path: "/api/v1/staff/cars", Status: 201, Summary: "List a car (as a draft)"}),
		func(ctx context.Context, in *struct{ Body CarInput }) (*carOut, error) {
			out, err := s.Create(ctx, in.Body)
			return &carOut{out}, err
		})
	httpx.Register(g, st("cars.view", httpx.Op{ID: "staffCar", Method: http.MethodGet, Path: "/api/v1/staff/cars/{id}", Summary: "One car with photos, papers, inspection and what blocks publishing"}),
		func(ctx context.Context, in *idIn) (*carOut, error) {
			out, err := s.Get(ctx, in.ID)
			return &carOut{out}, err
		})
	httpx.Register(g, st("cars.manage", httpx.Op{ID: "staffUpdateCar", Method: http.MethodPut, Path: "/api/v1/staff/cars/{id}", Summary: "Change a car's facts and price"}),
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"id"`
			Body CarInput
		}) (*carOut, error) {
			out, err := s.Update(ctx, in.ID, in.Body)
			return &carOut{out}, err
		})
	httpx.Register(g, st("cars.manage", httpx.Op{ID: "staffCarStatus", Method: http.MethodPost, Path: "/api/v1/staff/cars/{id}/status",
		Summary: "Publish, reserve, release, sell or withdraw"}),
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"id"`
			Body struct {
				Action string `json:"action" enum:"publish,reserve,release,sell,withdraw"`
				Note   string `json:"note,omitempty" maxLength:"500"`
			}
		}) (*carOut, error) {
			out, err := s.SetStatus(ctx, in.ID, in.Body.Action, in.Body.Note)
			return &carOut{out}, err
		})
	httpx.Register(g, st("cars.manage", httpx.Op{ID: "staffAddCarPhoto", Method: http.MethodPost, Path: "/api/v1/staff/cars/{id}/photos", Summary: "Attach an uploaded photo (purpose car_image)"}),
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"id"`
			Body struct {
				FileID uuid.UUID `json:"fileId"`
				Alt    string    `json:"alt,omitempty" maxLength:"200"`
			}
		}) (*carOut, error) {
			out, err := s.AddPhoto(ctx, in.ID, in.Body.FileID, in.Body.Alt)
			return &carOut{out}, err
		})
	httpx.Register(g, st("cars.manage", httpx.Op{ID: "staffRemoveCarPhoto", Method: http.MethodDelete, Path: "/api/v1/staff/cars/{id}/photos/{photoId}", Summary: "Take a photo off"}),
		func(ctx context.Context, in *struct {
			ID      uuid.UUID `path:"id"`
			PhotoID uuid.UUID `path:"photoId"`
		}) (*carOut, error) {
			out, err := s.RemovePhoto(ctx, in.ID, in.PhotoID)
			return &carOut{out}, err
		})
	httpx.Register(g, st("cars.manage", httpx.Op{ID: "staffAddCarDocument", Method: http.MethodPost, Path: "/api/v1/staff/cars/{id}/documents", Summary: "Attach an uploaded paper (purpose car_document)"}),
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"id"`
			Body struct {
				Kind   string    `json:"kind" enum:"customs_papers,proof_of_ownership,vehicle_licence,roadworthiness,insurance"`
				FileID uuid.UUID `json:"fileId"`
			}
		}) (*carOut, error) {
			out, err := s.AddDocument(ctx, in.ID, in.Body.Kind, in.Body.FileID)
			return &carOut{out}, err
		})
	httpx.Register(g, st("cars.manage", httpx.Op{ID: "staffVerifyCarDocument", Method: http.MethodPost, Path: "/api/v1/staff/cars/{id}/documents/{docId}/verify",
		Summary: "Record that the paper was checked (not by the person who uploaded it)"}),
		func(ctx context.Context, in *struct {
			ID    uuid.UUID `path:"id"`
			DocID uuid.UUID `path:"docId"`
		}) (*carOut, error) {
			out, err := s.VerifyDocument(ctx, in.ID, in.DocID)
			return &carOut{out}, err
		})
	httpx.Register(g, st("cars.manage", httpx.Op{ID: "staffRemoveCarDocument", Method: http.MethodDelete, Path: "/api/v1/staff/cars/{id}/documents/{docId}", Summary: "Take off a paper that isn't verified yet"}),
		func(ctx context.Context, in *struct {
			ID    uuid.UUID `path:"id"`
			DocID uuid.UUID `path:"docId"`
		}) (*carOut, error) {
			out, err := s.RemoveDocument(ctx, in.ID, in.DocID)
			return &carOut{out}, err
		})
	httpx.Register(g, st("cars.manage", httpx.Op{ID: "staffInspectCar", Method: http.MethodPost, Path: "/api/v1/staff/cars/{id}/inspections",
		Summary: "Record an inspection of every area (a fail takes a live car off sale)"}),
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"id"`
			Body struct {
				Items []InspectionItem `json:"items" minItems:"1" maxItems:"20"`
			}
		}) (*carOut, error) {
			out, err := s.Inspect(ctx, in.ID, in.Body.Items)
			return &carOut{out}, err
		})

	httpx.Register(g, st("cars.view", httpx.Op{ID: "staffCarViewings", Method: http.MethodGet, Path: "/api/v1/staff/cars/viewings", Summary: "Viewing requests, soonest first"}),
		func(ctx context.Context, in *struct {
			Status string `query:"status" enum:"requested,confirmed,completed,no_show,cancelled,"`
			CarID  string `query:"carId" format:"uuid"`
		}) (*struct{ Body []Viewing }, error) {
			var car *uuid.UUID
			if in.CarID != "" {
				x := uuid.MustParse(in.CarID)
				car = &x
			}
			out, err := s.Viewings(ctx, in.Status, car)
			return &struct{ Body []Viewing }{out}, err
		})
	httpx.Register(g, st("cars.manage", httpx.Op{ID: "staffUpdateCarViewing", Method: http.MethodPost, Path: "/api/v1/staff/cars/viewings/{id}",
		Summary: "Confirm, complete, mark a no-show or cancel (the customer is texted on confirm and cancel)"}),
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"id"`
			Body struct {
				Status string `json:"status" enum:"confirmed,completed,no_show,cancelled"`
				Note   string `json:"note,omitempty" maxLength:"1000"`
			}
		}) (*struct{ Body Viewing }, error) {
			out, err := s.UpdateViewing(ctx, in.ID, in.Body.Status, in.Body.Note)
			return &struct{ Body Viewing }{out}, err
		})
	httpx.Register(g, st("cars.view", httpx.Op{ID: "staffCarFinancing", Method: http.MethodGet, Path: "/api/v1/staff/cars/financing", Summary: "Financing enquiries, oldest first"}),
		func(ctx context.Context, in *struct {
			Status string `query:"status" enum:"new,contacted,referred,closed,"`
		}) (*struct{ Body []Financing }, error) {
			out, err := s.FinancingQueue(ctx, in.Status)
			return &struct{ Body []Financing }{out}, err
		})
	httpx.Register(g, st("cars.manage", httpx.Op{ID: "staffUpdateCarFinancing", Method: http.MethodPost, Path: "/api/v1/staff/cars/financing/{id}",
		Summary: "Mark contacted, referred to a partner (needs the customer's consent) or closed"}),
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"id"`
			Body struct {
				Status string `json:"status" enum:"contacted,referred,closed"`
				Note   string `json:"note,omitempty" maxLength:"1000"`
			}
		}) (*struct{ Body Financing }, error) {
			out, err := s.UpdateFinancing(ctx, in.ID, in.Body.Status, in.Body.Note)
			return &struct{ Body Financing }{out}, err
		})
}
