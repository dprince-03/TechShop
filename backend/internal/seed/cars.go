package seed

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/dprince-03/techshop/backend/internal/modules/cars"
	"github.com/dprince-03/techshop/backend/internal/platform/httpx"
	"github.com/dprince-03/techshop/backend/internal/platform/kit"
	"github.com/dprince-03/techshop/backend/internal/store"
)

func init() { Hooks = append(Hooks, seedCars) }

// seedCars lists the four sample cars from fixtures.json (development only), the way staff would:
// the car_sales account lists each car, adds a photo and the papers and inspects it; the admin
// verifies the papers (a second person); then it is published. The fixture marked not inspected
// stays a draft with its papers missing, for the tests.
func seedCars(ctx context.Context, d *kit.Deps, out *Output, _ map[string]uuid.UUID) error {
	var lister, checker uuid.UUID
	for _, a := range out.Accounts {
		switch a.Role {
		case "car_sales":
			lister = a.UserID
		case "admin":
			checker = a.UserID
		}
	}
	if lister == uuid.Nil || checker == uuid.Nil {
		return errors.New("seed cars: car_sales or admin account missing")
	}
	var fx struct {
		Cars []struct {
			Slug, Title, Location, Condition, Transmission string
			Year, MileageKm                                int
			Price                                          struct{ Amount int64 }
			Inspected                                      bool
		}
	}
	if err := json.Unmarshal(fixturesJSON, &fx); err != nil {
		return err
	}
	existing, err := d.Q.CarsStaffList(ctx, store.CarsStaffListParams{})
	if err != nil || len(existing) > 0 {
		return err // already seeded
	}
	fp, err := d.Q.SellersGetFirstParty(ctx)
	if err != nil {
		return err
	}
	svc := cars.New(d, nil)
	as := func(u uuid.UUID) context.Context {
		return httpx.WithPrincipal(ctx, &httpx.Principal{UserID: u, Audience: "staff"})
	}
	states := map[string]string{"Lagos": "LA", "Abuja": "FC", "Port Harcourt": "RI"}
	bodies := map[string]string{"sedan": "sedan", "suv": "suv", "hatchback": "hatchback", "pickup": "pickup"}
	for _, c := range fx.Cars {
		words := strings.Fields(c.Title)
		city, region, _ := strings.Cut(c.Location, ", ")
		in := cars.CarInput{SellerID: fp.ID, Make: words[0], Model: strings.Join(words[1:len(words)-1], " "), Year: int16(c.Year),
			BodyType: bodies[strings.ToLower(words[len(words)-1])], Transmission: c.Transmission, FuelType: "petrol", MileageKm: int32(c.MileageKm),
			Condition: strings.ReplaceAll(c.Condition, "-", "_"), StateCode: states[region], City: city, PriceKobo: c.Price.Amount,
			Description: "Sample car for development. Service history and spare key with the dealer."}
		car, err := svc.Create(as(lister), in)
		if err != nil {
			return fmt.Errorf("seed car %s: %w", c.Slug, err)
		}
		if !c.Inspected {
			out.Extra["carDraftId"] = car.ID.String()
			continue
		}
		img, err := seedFile(ctx, d, "car_image", "image/jpeg", lister)
		if err != nil {
			return err
		}
		if _, err := svc.AddPhoto(as(lister), car.ID, img, ""); err != nil {
			return err
		}
		for _, kind := range cars.RequiredDocuments(in.Condition) {
			f, err := seedFile(ctx, d, "car_document", "application/pdf", lister)
			if err != nil {
				return err
			}
			car, err = svc.AddDocument(as(lister), car.ID, kind, f)
			if err != nil {
				return err
			}
		}
		for _, doc := range car.Documents {
			if _, err := svc.VerifyDocument(as(checker), car.ID, doc.ID); err != nil {
				return err
			}
		}
		items := make([]cars.InspectionItem, len(cars.InspectionAreas))
		for i, a := range cars.InspectionAreas {
			items[i] = cars.InspectionItem{Area: a, Result: "ok"}
		}
		if _, err := svc.Inspect(as(lister), car.ID, items); err != nil {
			return err
		}
		if car, err = svc.SetStatus(as(lister), car.ID, "publish", ""); err != nil {
			return fmt.Errorf("seed car %s publish: %w", c.Slug, err)
		}
		if out.Extra["carSlug"] == "" {
			out.Extra["carSlug"], out.Extra["carId"] = car.Slug, car.ID.String()
		}
	}
	return nil
}

// seedFile records a finished upload (the dev storage serves a placeholder for it).
func seedFile(ctx context.Context, d *kit.Deps, purpose, contentType string, by uuid.UUID) (uuid.UUID, error) {
	vis := "public"
	if purpose == "car_document" {
		vis = "private"
	}
	f, err := d.Q.PlatformCreateFile(ctx, store.PlatformCreateFileParams{StorageKey: purpose + "/seed/" + uuid.NewString(), Purpose: purpose,
		ContentType: contentType, SizeBytes: 1024, Visibility: vis, UploadedBy: &by})
	if err != nil {
		return uuid.Nil, err
	}
	_, err = d.Q.PlatformMarkFileReady(ctx, store.PlatformMarkFileReadyParams{ID: f.ID})
	return f.ID, err
}
