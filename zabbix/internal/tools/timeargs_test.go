package tools

import (
	"testing"
	"time"
)

func TestParseTime(t *testing.T) {
	ist, _ := time.LoadLocation("Europe/Istanbul")
	now := time.Date(2026, 12, 16, 10, 30, 0, 0, ist) // a Wednesday
	cases := map[string]time.Time{
		"now":                  now,
		"now-24h":              now.Add(-24 * time.Hour),
		"now/d":                time.Date(2026, 12, 16, 0, 0, 0, 0, ist),
		"now-3d/d":             time.Date(2026, 12, 13, 0, 0, 0, 0, ist),
		"now/w":                time.Date(2026, 12, 14, 0, 0, 0, 0, ist),
		"2026-12-01":           time.Date(2026, 12, 1, 0, 0, 0, 0, ist),
		"2026-12-01 08:15":     time.Date(2026, 12, 1, 8, 15, 0, 0, ist),
		"2026-12-01T08:15:00Z": time.Date(2026, 12, 1, 8, 15, 0, 0, time.UTC),
		"1765000000":           time.Unix(1765000000, 0),
	}
	for in, want := range cases {
		got, err := ParseTime(in, now, ist)
		if err != nil || got != want.Unix() {
			t.Errorf("ParseTime(%q) = %d, %v; want %d", in, got, err, want.Unix())
		}
	}
	for _, bad := range []string{"yesterday", "now+1h", "now-3x", "now/y"} {
		if _, err := ParseTime(bad, now, ist); err == nil {
			t.Errorf("ParseTime(%q) accepted", bad)
		}
	}
}
