package catalog

import (
	"context"
	"errors"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/dprince-03/techshop/backend/internal/platform/httpx"
	"github.com/dprince-03/techshop/backend/internal/platform/uow"
	"github.com/dprince-03/techshop/backend/internal/store"
)

// Accessory compatibility is curated by the catalogue team (docs/plan.md 2026-12-10, open
// decision 6). Pairs staff add are verified; only verified pairs reach shoppers, in "fits your
// device" on the product page and first on the bundle shelf.

// CompatibilityPair is one accessory that fits the device.
type CompatibilityPair struct {
	ID              uuid.UUID `json:"id"`
	AccessoryID     uuid.UUID `json:"accessoryId"`
	AccessorySlug   string    `json:"accessorySlug"`
	AccessoryName   string    `json:"accessoryName"`
	AccessoryStatus string    `json:"accessoryStatus" doc:"Only active accessories are shown to shoppers"`
	Source          string    `json:"source" enum:"manual,attribute_rule,inferred"`
	Verified        bool      `json:"verified"`
}

// Compatibility is a device's accessory list for the staff screen.
type Compatibility struct {
	DeviceID   uuid.UUID           `json:"deviceId"`
	DeviceSlug string              `json:"deviceSlug"`
	DeviceName string              `json:"deviceName"`
	Pairs      []CompatibilityPair `json:"pairs"`
}

func (s *Service) device(ctx context.Context, id uuid.UUID) (store.CatalogProduct, error) {
	p, err := s.d.Q.CatalogGetProduct(ctx, id)
	if err != nil {
		return p, httpx.DB(err, "product")
	}
	return p, nil
}

// Compatibility lists the accessories recorded for a device, unverified first (they need a look).
func (s *Service) Compatibility(ctx context.Context, deviceID uuid.UUID) (*Compatibility, error) {
	d, err := s.device(ctx, deviceID)
	if err != nil {
		return nil, err
	}
	rows, err := s.d.Q.CatalogStaffCompatibility(ctx, &d.ID)
	if err != nil {
		return nil, err
	}
	out := &Compatibility{DeviceID: d.ID, DeviceSlug: d.Slug, DeviceName: d.Name, Pairs: make([]CompatibilityPair, 0, len(rows))}
	for _, r := range rows {
		out.Pairs = append(out.Pairs, CompatibilityPair{ID: r.ID, AccessoryID: r.AccessoryID, AccessorySlug: r.AccessorySlug,
			AccessoryName: r.AccessoryName, AccessoryStatus: r.AccessoryStatus, Source: r.Source, Verified: r.Verified})
	}
	return out, nil
}

// AddCompatibility records that the accessory fits the device, verified by the staff member.
// Adding an existing pair verifies it.
func (s *Service) AddCompatibility(ctx context.Context, deviceID uuid.UUID, accessorySlug string) (*Compatibility, error) {
	d, err := s.device(ctx, deviceID)
	if err != nil {
		return nil, err
	}
	a, err := s.d.Q.CatalogGetProductBySlug(ctx, accessorySlug)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, httpx.Invalid("unknown_accessory", "No product with that slug.")
	}
	if err != nil {
		return nil, err
	}
	if a.ID == d.ID {
		return nil, httpx.Invalid("same_product", "A product can't be its own accessory.")
	}
	err = s.d.Runner.Run(ctx, func(tx *uow.Tx) error {
		id, err := tx.Q.CatalogAddCompatibility(ctx, store.CatalogAddCompatibilityParams{
			AccessoryProductID: a.ID, DeviceProductID: &d.ID, Source: "manual", Verified: true})
		if err != nil {
			return err
		}
		return tx.Audit("compatibility.added", "product", d.ID.String(), map[string]any{"pairId": id, "accessory": a.Slug})
	})
	if err != nil {
		return nil, err
	}
	return s.Compatibility(ctx, deviceID)
}

// RemoveCompatibility deletes a pair from the device's list.
func (s *Service) RemoveCompatibility(ctx context.Context, deviceID, pairID uuid.UUID) error {
	d, err := s.device(ctx, deviceID)
	if err != nil {
		return err
	}
	return s.d.Runner.Run(ctx, func(tx *uow.Tx) error {
		n, err := tx.Q.CatalogDeleteCompatibility(ctx, store.CatalogDeleteCompatibilityParams{ID: pairID, DeviceID: &d.ID})
		if err != nil {
			return err
		}
		if n == 0 {
			return httpx.NotFound("pair")
		}
		return tx.Audit("compatibility.removed", "product", d.ID.String(), map[string]any{"pairId": pairID})
	})
}

func (s *Service) compatibilityRoutes(g *httpx.Guard, st func(httpx.Op) httpx.Op) {
	type out struct{ Body *Compatibility }
	path := "/api/v1/staff/catalog/products/{id}/compatibility"
	httpx.Register(g, st(httpx.Op{ID: "staffCompatibility", Method: http.MethodGet, Path: path, Perm: "catalog.view",
		Summary: "Accessories recorded as fitting a device"}),
		func(ctx context.Context, in *struct {
			ID uuid.UUID `path:"id"`
		}) (*out, error) {
			c, err := s.Compatibility(ctx, in.ID)
			return &out{c}, err
		})
	httpx.Register(g, st(httpx.Op{ID: "staffAddCompatibility", Method: http.MethodPost, Path: path, Perm: "catalog.edit", Status: 201,
		Summary: "Record (and verify) that an accessory fits the device"}),
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"id"`
			Body struct {
				AccessorySlug string `json:"accessorySlug" minLength:"1" maxLength:"200"`
			}
		}) (*out, error) {
			c, err := s.AddCompatibility(ctx, in.ID, in.Body.AccessorySlug)
			return &out{c}, err
		})
	httpx.Register(g, st(httpx.Op{ID: "staffRemoveCompatibility", Method: http.MethodDelete, Path: path + "/{pairId}", Perm: "catalog.edit", Status: 204,
		Summary: "Remove an accessory from the device's list"}),
		func(ctx context.Context, in *struct {
			ID     uuid.UUID `path:"id"`
			PairID uuid.UUID `path:"pairId"`
		}) (*struct{}, error) {
			return nil, s.RemoveCompatibility(ctx, in.ID, in.PairID)
		})
}
