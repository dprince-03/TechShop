// Package analytics serves read-only reports for staff with analytics.view: sales by day and
// channel, top products, stock cover and the shopping funnel. Every figure is an aggregate; no
// names, phones or addresses leave this package. Plan: docs/plan.md "2026-12-09 M7 slice 3".
package analytics

import (
	"context"
	"math"
	"net/http"
	"sort"
	"time"

	"github.com/google/uuid"

	"github.com/dprince-03/techshop/backend/internal/platform/auth"
	"github.com/dprince-03/techshop/backend/internal/platform/httpx"
	"github.com/dprince-03/techshop/backend/internal/platform/jobs"
	"github.com/dprince-03/techshop/backend/internal/platform/kit"
	"github.com/dprince-03/techshop/backend/internal/platform/outbox"
	"github.com/dprince-03/techshop/backend/internal/store"
)

var lagos = func() *time.Location {
	l, err := time.LoadLocation("Africa/Lagos")
	if err != nil {
		return time.FixedZone("WAT", 3600)
	}
	return l
}()

const (
	defaultDays = 30
	maxDays     = 366
)

// Channels in report order.
var channels = []string{"market", "app", "wholesale", "pos"}

// Funnel steps in order.
var funnelSteps = []string{"product_view", "add_to_cart", "begin_checkout", "purchase"}

// Service serves the reports.
type Service struct{ d *kit.Deps }

// New builds the module.
func New(d *kit.Deps) *Service { return &Service{d: d} }

// Name implements kit.Module.
func (s *Service) Name() string { return "analytics" }

// Jobs implements kit.Module.
func (s *Service) Jobs(*jobs.Registry) {}

// Events implements kit.Module.
func (s *Service) Events(*outbox.Relay) {}

type Totals struct {
	Orders           int32 `json:"orders"`
	SalesKobo        int64 `json:"salesKobo"`
	AverageOrderKobo int64 `json:"averageOrderKobo"`
	Refunds          int32 `json:"refunds"`
	RefundedKobo     int64 `json:"refundedKobo"`
}

type ChannelSales struct {
	Channel   string `json:"channel"`
	Orders    int32  `json:"orders"`
	SalesKobo int64  `json:"salesKobo"`
}

type DaySales struct {
	Day       string         `json:"day" doc:"YYYY-MM-DD, Lagos time"`
	Orders    int32          `json:"orders"`
	SalesKobo int64          `json:"salesKobo"`
	Channels  []ChannelSales `json:"channels"`
}

type TopProduct struct {
	VariantID   uuid.UUID `json:"variantId"`
	ProductName string    `json:"productName"`
	VariantName string    `json:"variantName"`
	SKU         string    `json:"sku"`
	Units       int32     `json:"units"`
	Orders      int32     `json:"orders"`
	SalesKobo   int64     `json:"salesKobo"`
}

type StockCover struct {
	VariantID   uuid.UUID `json:"variantId"`
	Condition   string    `json:"condition"`
	ProductName string    `json:"productName"`
	VariantName string    `json:"variantName"`
	SKU         string    `json:"sku"`
	Sold30d     int32     `json:"sold30d"`
	Available   int32     `json:"available"`
	CoverDays   float64   `json:"coverDays" doc:"Days the available stock lasts at the last 30 days' rate; 0 when out of stock"`
}

type FunnelStep struct {
	Step     string  `json:"step"`
	Visitors int32   `json:"visitors"`
	Rate     float64 `json:"rate" doc:"Share of the previous step's visitors, 0 to 1 (1 for the first step)"`
}

type Overview struct {
	From        string         `json:"from"`
	To          string         `json:"to"`
	Totals      Totals         `json:"totals"`
	Channels    []ChannelSales `json:"channels"`
	Days        []DaySales     `json:"days"`
	TopProducts []TopProduct   `json:"topProducts"`
	StockCover  []StockCover   `json:"stockCover"`
	Funnel      []FunnelStep   `json:"funnel"`
}

// window turns a Lagos date range into [from, to) instants. Empty means the last 30 days.
func window(from, to string, now time.Time) (time.Time, time.Time, error) {
	today := time.Date(now.In(lagos).Year(), now.In(lagos).Month(), now.In(lagos).Day(), 0, 0, 0, 0, lagos)
	end := today
	if to != "" {
		t, err := time.ParseInLocation(time.DateOnly, to, lagos)
		if err != nil {
			return time.Time{}, time.Time{}, httpx.Invalid("invalid_range", "to must be a date (YYYY-MM-DD)")
		}
		end = t
	}
	start := end.AddDate(0, 0, -(defaultDays - 1))
	if from != "" {
		f, err := time.ParseInLocation(time.DateOnly, from, lagos)
		if err != nil {
			return time.Time{}, time.Time{}, httpx.Invalid("invalid_range", "from must be a date (YYYY-MM-DD)")
		}
		start = f
	}
	if start.After(end) {
		return time.Time{}, time.Time{}, httpx.Invalid("invalid_range", "from must not be after to")
	}
	if int(end.Sub(start).Hours()/24)+1 > maxDays { // Lagos has no daylight saving, so days are 24h
		return time.Time{}, time.Time{}, httpx.Invalid("invalid_range", "pick a range of a year or less")
	}
	return start, end.AddDate(0, 0, 1), nil
}

// Overview builds the whole report for one date range.
func (s *Service) Overview(ctx context.Context, from, to string) (Overview, error) {
	start, end, err := window(from, to, time.Now())
	if err != nil {
		return Overview{}, err
	}
	q := s.d.Q
	days, err := q.AnalyticsSalesByDay(ctx, store.AnalyticsSalesByDayParams{FromAt: start, ToAt: end})
	if err != nil {
		return Overview{}, err
	}
	refunds, err := q.AnalyticsRefunds(ctx, store.AnalyticsRefundsParams{FromAt: start, ToAt: end})
	if err != nil {
		return Overview{}, err
	}
	top, err := q.AnalyticsTopProducts(ctx, store.AnalyticsTopProductsParams{FromAt: start, ToAt: end})
	if err != nil {
		return Overview{}, err
	}
	cover, err := q.AnalyticsStockCover(ctx)
	if err != nil {
		return Overview{}, err
	}
	funnel, err := q.AnalyticsFunnel(ctx, store.AnalyticsFunnelParams{FromAt: start, ToAt: end})
	if err != nil {
		return Overview{}, err
	}

	out := Overview{
		From:   start.Format(time.DateOnly),
		To:     end.AddDate(0, 0, -1).Format(time.DateOnly),
		Totals: Totals{Refunds: refunds.Refunds, RefundedKobo: refunds.RefundedKobo},
	}
	out.Days, out.Channels = salesSeries(days, start, end)
	for _, c := range out.Channels {
		out.Totals.Orders += c.Orders
		out.Totals.SalesKobo += c.SalesKobo
	}
	if out.Totals.Orders > 0 {
		out.Totals.AverageOrderKobo = out.Totals.SalesKobo / int64(out.Totals.Orders)
	}
	out.TopProducts = make([]TopProduct, 0, len(top))
	for _, t := range top {
		out.TopProducts = append(out.TopProducts, TopProduct{t.VariantID, t.ProductName, t.VariantName, t.Sku, t.Units, t.Orders, t.SalesKobo})
	}
	out.StockCover = make([]StockCover, 0, len(cover))
	for _, c := range cover {
		out.StockCover = append(out.StockCover, StockCover{
			VariantID: c.VariantID, Condition: c.Condition, ProductName: c.ProductName, VariantName: c.VariantName,
			SKU: c.Sku, Sold30d: c.Sold30d, Available: c.Available, CoverDays: coverDays(c.Available, c.Sold30d),
		})
	}
	out.Funnel = funnelOf(funnel)
	return out, nil
}

// salesSeries fills every day in the range (zero days included, so charts don't skip) and
// totals each channel.
func salesSeries(rows []store.AnalyticsSalesByDayRow, start, end time.Time) ([]DaySales, []ChannelSales) {
	byDay := map[string]map[string]store.AnalyticsSalesByDayRow{}
	for _, r := range rows {
		d := r.Day.Format(time.DateOnly)
		if byDay[d] == nil {
			byDay[d] = map[string]store.AnalyticsSalesByDayRow{}
		}
		byDay[d][r.Channel] = r
	}
	totals := map[string]*ChannelSales{}
	for _, c := range channels {
		totals[c] = &ChannelSales{Channel: c}
	}
	var days []DaySales
	for d := start; d.Before(end); d = d.AddDate(0, 0, 1) {
		key := d.Format(time.DateOnly)
		day := DaySales{Day: key, Channels: make([]ChannelSales, 0, len(channels))}
		for _, c := range channels {
			r := byDay[key][c]
			day.Orders += r.Orders
			day.SalesKobo += r.SalesKobo
			day.Channels = append(day.Channels, ChannelSales{Channel: c, Orders: r.Orders, SalesKobo: r.SalesKobo})
			totals[c].Orders += r.Orders
			totals[c].SalesKobo += r.SalesKobo
		}
		days = append(days, day)
	}
	out := make([]ChannelSales, 0, len(channels))
	for _, c := range channels {
		out = append(out, *totals[c])
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].SalesKobo > out[j].SalesKobo })
	return days, out
}

// coverDays is how long the stock lasts at the last 30 days' rate, to one decimal place.
func coverDays(available, sold30 int32) float64 {
	if available <= 0 || sold30 <= 0 {
		return 0
	}
	return math.Round(float64(available)/(float64(sold30)/30)*10) / 10
}

// funnelOf orders the steps and works out each step's share of the one before.
func funnelOf(rows []store.AnalyticsFunnelRow) []FunnelStep {
	counts := map[string]int32{}
	for _, r := range rows {
		counts[r.EventType] = r.Visitors
	}
	out := make([]FunnelStep, 0, len(funnelSteps))
	var prev int32
	for i, step := range funnelSteps {
		n := counts[step]
		rate := 1.0
		if i > 0 {
			rate = 0
			if prev > 0 {
				rate = math.Round(float64(n)/float64(prev)*1000) / 1000
			}
		}
		out = append(out, FunnelStep{Step: step, Visitors: n, Rate: rate})
		prev = n
	}
	return out
}

// Routes implements kit.Module.
func (s *Service) Routes(r *kit.Routes) {
	httpx.Register(r.Public, httpx.Op{ID: "staffAnalytics", Method: http.MethodGet, Path: "/api/v1/staff/analytics",
		Tag: "Staff · Analytics", Auth: []string{auth.AudStaff}, Perm: "analytics.view",
		Summary: "Sales by day and channel, top products, stock cover and the shopping funnel for a date range"},
		func(ctx context.Context, in *struct {
			From string `query:"from" doc:"First day, YYYY-MM-DD (Lagos); default 29 days before to"`
			To   string `query:"to" doc:"Last day, YYYY-MM-DD (Lagos); default today"`
		}) (*struct{ Body Overview }, error) {
			out, err := s.Overview(ctx, in.From, in.To)
			return &struct{ Body Overview }{out}, err
		})
}
