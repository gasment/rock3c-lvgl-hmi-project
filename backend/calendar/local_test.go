package calendar

import (
	"crypto/sha256"
	"fmt"
	"testing"
	"time"
)

func localRecord(a map[string]any) string {
	return fmt.Sprint(a["lunar_year"], a["zodiac"], a["lunar_month"], a["lunar_day"], a["solar_term"])
}

func TestLocalDates(t *testing.T) {
	for _, tc := range []struct{ date, want string }{
		{"1900-12-31", ""},
		{"1901-01-01", "庚子鼠冬月十一"},
		{"2025-07-25", "乙巳蛇闰六月初一"},
		{"2026-02-16", "乙巳蛇腊月廿九"},
		{"2026-02-17", "丙午马正月初一"},
		{"2026-11-22", "丙午马十月十四小雪"},
		{"2026-11-29", "丙午马十月廿一"},
		{"2033-12-22", "癸丑牛闰冬月初一"},
		{"2100-12-31", "庚申猴腊月初一"},
		{"2101-01-01", ""},
	} {
		d, err := time.ParseInLocation(time.DateOnly, tc.date, time.FixedZone("CST", 8*3600))
		if err != nil {
			t.Fatal(err)
		}
		a, ok := Local(d)
		if tc.want == "" {
			if ok || a != nil {
				t.Errorf("expected no data for %s", tc.date)
			}
		} else if !ok || localRecord(a) != tc.want {
			t.Errorf("%s got %v, want %s", tc.date, a, tc.want)
		}
	}
}

// Compare all 73,049 days with the digest generated directly from the
// Observatory's year headings and daily labels by tools/calendar/generate.py.
func TestLocalAlmanac(t *testing.T) {
	h := sha256.New()
	terms := 0
	for d := time.Date(1901, 1, 1, 0, 0, 0, 0, time.UTC); d.Year() <= 2100; d = d.AddDate(0, 0, 1) {
		a, ok := Local(d)
		if !ok {
			t.Fatalf("missing %s", d)
		}
		if a["solar_term"] != "" {
			terms++
		}
		fmt.Fprintln(h, localRecord(a))
	}
	const want = "8e5951e212d8c88d420ceeb732a91cae47790477cf2823b49a1997ed6c8e4797"
	if got := fmt.Sprintf("%x", h.Sum(nil)); got != want || terms != 4800 {
		t.Fatalf("got %d terms, daily digest %s", terms, got)
	}
}
