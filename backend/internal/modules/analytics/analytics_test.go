package analytics

import (
	"testing"
	"time"

	"github.com/dprince-03/techshop/backend/internal/store"
)

func TestWindow(t *testing.T) {
	// 23:30 UTC on 9 Dec is 00:30 on 10 Dec in Lagos: "today" is the 10th.
	now := time.Date(2026, 12, 9, 23, 30, 0, 0, time.UTC)
	from, to, err := window("", "", now)
	if err != nil {
		t.Fatal(err)
	}
	if got := from.In(lagos).Format(time.DateOnly); got != "2026-11-11" {
		t.Errorf("default from = %s, want 2026-11-11 (30 days ending today)", got)
	}
	if got := to.In(lagos).Format(time.DateOnly); got != "2026-12-11" {
		t.Errorf("to is exclusive: got %s, want 2026-12-11", got)
	}
	for _, c := range []struct{ from, to string }{
		{"2026-12-10", "2026-12-01"}, // reversed
		{"2025-01-01", "2026-12-01"}, // over a year
		{"yesterday", ""},
	} {
		if _, _, err := window(c.from, c.to, now); err == nil {
			t.Errorf("window(%q, %q) should fail", c.from, c.to)
		}
	}
	if _, _, err := window("2026-01-01", "2026-12-31", now); err != nil {
		t.Errorf("a calendar year should be allowed: %v", err)
	}
}

func TestCoverDays(t *testing.T) {
	cases := []struct {
		available, sold int32
		want            float64
	}{
		{30, 30, 30}, {10, 60, 5}, {0, 12, 0}, {5, 0, 0}, {7, 9, 23.3},
	}
	for _, c := range cases {
		if got := coverDays(c.available, c.sold); got != c.want {
			t.Errorf("coverDays(%d, %d) = %v, want %v", c.available, c.sold, got, c.want)
		}
	}
}

func TestFunnel(t *testing.T) {
	got := funnelOf([]store.AnalyticsFunnelRow{
		{EventType: "purchase", Visitors: 5},
		{EventType: "product_view", Visitors: 200},
		{EventType: "add_to_cart", Visitors: 40},
	})
	want := []FunnelStep{{"product_view", 200, 1}, {"add_to_cart", 40, 0.2}, {"begin_checkout", 0, 0}, {"purchase", 5, 0}}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("step %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestSalesSeriesFillsDays(t *testing.T) {
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, lagos)
	end := start.AddDate(0, 0, 3)
	day2 := start.AddDate(0, 0, 1)
	days, chans := salesSeries([]store.AnalyticsSalesByDayRow{
		{Day: day2, Channel: "pos", Orders: 2, SalesKobo: 500},
		{Day: day2, Channel: "market", Orders: 1, SalesKobo: 900},
	}, start, end)
	if len(days) != 3 || days[0].Orders != 0 || days[1].Orders != 3 || days[1].SalesKobo != 1400 {
		t.Fatalf("days: %+v", days)
	}
	if chans[0].Channel != "market" || chans[1].Channel != "pos" || len(chans) != 4 {
		t.Fatalf("channels sorted by sales: %+v", chans)
	}
}
