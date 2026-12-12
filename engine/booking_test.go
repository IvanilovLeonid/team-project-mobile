package main

import "testing"

func sample() Request {
	return Request{Action: "book", Today: "2026-12-01", Selection: Booking{Start: "2026-12-12", End: "2026-12-14", Guests: 2, RoomID: 203}}
}
func TestPriceAndGuests(t *testing.T) {
	q := sample()
	q.Selection.Total = 1
	r := run(q)
	if r.Error != "" || r.History[0].Total != 8400 || r.Nights != 2 {
		t.Fatal(r)
	}
	q.Selection.Guests = 3
	if run(q).Error == "" {
		t.Fatal("capacity")
	}
}
func TestDates(t *testing.T) {
	for _, pair := range [][2]string{{"", ""}, {"2026-12-01", "2026-12-01"}, {"2026-12-03", "2026-12-02"}, {"2026-11-30", "2026-12-02"}, {"2026-12-01", "2028-01-01"}, {"2026-12-32", "2027-01-03"}} {
		q := sample()
		q.Selection.Start = pair[0]
		q.Selection.End = pair[1]
		r := run(q)
		if r.Error == "" || len(r.History) > 0 {
			t.Fatal(pair)
		}
	}
}
func TestOverlap(t *testing.T) {
	q := sample()
	q.History = run(q).History
	for _, c := range []struct {
		a, b string
		ok   bool
	}{{"10", "12", true}, {"14", "16", true}, {"11", "13", false}, {"12", "14", false}, {"13", "15", false}, {"10", "17", false}} {
		q.Selection.Start = "2026-12-" + c.a
		q.Selection.End = "2026-12-" + c.b
		if (run(q).Error == "") != c.ok {
			t.Fatal(c)
		}
	}
	q.Selection.RoomID = 305
	if run(q).Error != "" {
		t.Fatal("other room")
	}
}
func TestFilterAndCancel(t *testing.T) {
	q := sample()
	q.History = run(q).History
	q.Type = "Стандарт"
	q.Action = "search"
	if len(run(q).Rooms) != 0 {
		t.Fatal("sold out")
	}
	q.Action = "cancel"
	q.Selection.ID = 1
	q.History = run(q).History
	q.Action = "search"
	if len(run(q).Rooms) != 1 {
		t.Fatal("not released")
	}
}
