package rooms

import (
	"testing"
	"time"
)

func TestStayNights(t *testing.T) {
	now := time.Date(2030, 1, 2, 1, 0, 0, 0, time.FixedZone("UTC+3", 3*3600))
	for _, tc := range []struct {
		name, start, end string
		guests, want     int
	}{
		{"today UTC", "2030-01-01", "2030-01-02", 1, 1},
		{"upper bounds", "2030-01-01", "2031-01-01", 4, 365},
		{"366 nights", "2030-01-01", "2031-01-02", 4, 0},
		{"zero guests", "2030-01-01", "2030-01-02", 0, 0},
		{"five guests", "2030-01-01", "2030-01-02", 5, 0},
		{"past", "2029-12-31", "2030-01-02", 1, 0},
		{"empty interval", "2030-01-01", "2030-01-01", 1, 0},
		{"backwards", "2030-01-02", "2030-01-01", 1, 0},
		{"bad date", "2030-02-29", "2030-03-01", 1, 0},
		{"leap day", "2032-02-28", "2032-03-01", 2, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := (Stay{Start: tc.start, End: tc.end, Guests: tc.guests}).Nights(now)
			if got != tc.want || (err != nil) != (tc.want == 0) {
				t.Fatalf("got (%d,%v), want %d nights", got, err, tc.want)
			}
		})
	}
}
