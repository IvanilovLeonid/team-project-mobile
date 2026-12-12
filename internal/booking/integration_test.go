//go:build integration

package booking

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"hotel/mobile/internal/auth"
	"hotel/mobile/internal/platform"
	"hotel/mobile/internal/rooms"
	"hotel/mobile/migrations"
)

type fixture struct {
	pool     *pgxpool.Pool
	api      http.Handler
	sessions *auth.SessionService
}

func setup(t *testing.T) fixture {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		dsn = os.Getenv("DATABASE_URL")
	}
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL or DATABASE_URL to a test database")
	}
	pool, err := pgxpool.New(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err := platform.RunMigrations(t.Context(), pool, migrations.FS, nil); err != nil {
		t.Fatal(err)
	}
	now := func() time.Time { return time.Date(2070, 1, 1, 12, 0, 0, 0, time.UTC) }
	sessions := auth.NewSessionService(auth.NewPostgres(pool), time.Hour, now)
	mux := http.NewServeMux()
	RegisterRoutes(mux, pool, sessions, []string{"https://hotel.example.org"}, now)
	return fixture{pool, platform.RequestIDMiddleware(mux), sessions}
}

type guest struct {
	id, sid, csrf string
}

func (f fixture) guest(t *testing.T) guest {
	t.Helper()
	id, err := auth.NewID()
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.pool.Exec(t.Context(), `INSERT INTO users (id,email,password_hash) VALUES ($1,$2,'test-only')`, id, id+"@example.org")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		for _, sql := range []string{"DELETE FROM bookings WHERE user_id=$1", "DELETE FROM users WHERE id=$1"} {
			if _, err := f.pool.Exec(ctx, sql, id); err != nil {
				t.Error(err)
			}
		}
	})
	_, sid, csrf, err := f.sessions.Create(t.Context(), id, "", "integration-test")
	if err != nil {
		t.Fatal(err)
	}
	return guest{id, sid, csrf}
}

func (f fixture) call(ctx context.Context, g guest, method, path, key, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequestWithContext(ctx, method, "/api/v1/"+path, strings.NewReader(body))
	r.AddCookie(&http.Cookie{Name: "sid", Value: g.sid})
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Idempotency-Key", key)
	r.Header.Set("X-CSRF-Token", g.csrf)
	w := httptest.NewRecorder()
	f.api.ServeHTTP(w, r)
	return w
}

func TestBookingLifecycle(t *testing.T) {
	f := setup(t)
	a, b := f.guest(t), f.guest(t)
	check := func(g guest, method, path, key, body string, status int, result any) {
		t.Helper()
		w := f.call(t.Context(), g, method, path, key, body)
		if w.Code != status {
			t.Fatalf("%s %s: got %d %s, want %d", method, path, w.Code, w.Body, status)
		}
		if result != nil {
			if err := json.Unmarshal(w.Body.Bytes(), result); err != nil {
				t.Fatal(err)
			}
		}
	}
	search := func(filter string, count int) {
		t.Helper()
		var results rooms.Results
		check(guest{}, "GET", "rooms?start_date=2070-01-02&end_date=2070-01-04&"+filter, "", "", 200, &results)
		if results.Rooms == nil || len(results.Rooms) != count || results.Nights != 2 {
			t.Fatalf("filter %s: %+v", filter, results)
		}
		if count == 1 && (results.Rooms[0].Number != 203 || results.Rooms[0].Price != 4200) {
			t.Fatal(results)
		}
	}
	standard := "&type=" + url.QueryEscape("Стандарт")
	search("guests=1", 7)
	search("guests=3"+standard, 0)
	search("guests=2"+standard, 1)

	const body = `{"room_id":203,"start_date":"2070-01-02","end_date":"2070-01-04","guests":2}`
	const adjacent = `{"room_id":203,"start_date":"2070-01-04","end_date":"2070-01-05","guests":2}`
	var first, again booking
	noCSRF := a
	noCSRF.csrf = ""
	check(noCSRF, "POST", "bookings", "a", body, 403, nil)
	check(a, "POST", "bookings", "", body, 400, nil)
	check(a, "POST", "bookings", "a", strings.Replace(body, "}", `,"total":1}`, 1), 400, nil)
	check(a, "POST", "bookings", "a", strings.Replace(body, "203", "101", 1), 422, nil)
	check(a, "POST", "bookings", "a", strings.Replace(body, "203", "999", 1), 404, nil)
	check(a, "POST", "bookings", "a", body, 201, &first)
	if first.ID == "" || first.Total != 8400 || first.Status != "active" {
		t.Fatal(first)
	}
	check(a, "POST", "bookings", "a", body, 200, &again)
	if again != first {
		t.Fatal(again)
	}
	check(a, "POST", "bookings", "a", adjacent, 409, nil)
	search("guests=2"+standard, 0)
	var history struct {
		Bookings []booking `json:"bookings"`
	}
	check(b, "GET", "bookings", "", "", 200, &history)
	if history.Bookings == nil || len(history.Bookings) != 0 {
		t.Fatal(history)
	}
	check(a, "GET", "bookings", "", "", 200, &history)
	if len(history.Bookings) != 1 || history.Bookings[0] != first {
		t.Fatal(history)
	}
	cancel := "bookings/" + first.ID + "/cancel"
	check(b, "POST", cancel, "", "", 404, nil)
	check(b, "POST", "bookings", "a", strings.Replace(body, "01-02", "01-03", 1), 409, nil)
	check(b, "POST", "bookings", "a", adjacent, 201, nil)
	check(a, "POST", cancel, "", "", 200, &again)
	if again.Status != "cancelled" {
		t.Fatal(again)
	}
	check(a, "POST", cancel, "", "", 409, nil)
	search("guests=2"+standard, 1)
	check(b, "POST", "bookings", "b", body, 201, nil)
	check(a, "POST", "bookings", "today", `{"room_id":101,"start_date":"2070-01-01","end_date":"2070-01-02","guests":1}`, 201, &again)
	check(a, "POST", "bookings/"+again.ID+"/cancel", "", "", 409, nil)
}

func TestConcurrentBooking(t *testing.T) {
	f := setup(t)
	a, b := f.guest(t), f.guest(t)
	const body = `{"room_id":204,"start_date":"2070-03-01","end_date":"2070-03-05","guests":4}`
	start := make(chan struct{})
	results := make(chan *httptest.ResponseRecorder, 20)
	for i := range cap(results) {
		go func() {
			<-start
			results <- f.call(t.Context(), []guest{a, b}[i%2], "POST", "bookings", fmt.Sprintf("try-%d", i), body)
		}()
	}
	close(start)
	counts := map[int]int{}
	for range cap(results) {
		w := <-results
		counts[w.Code]++
		if w.Code == 409 {
			var e platform.ErrorBody
			if json.Unmarshal(w.Body.Bytes(), &e) != nil || e.Code != "room_unavailable" || e.RequestID == "" {
				t.Error(w.Body)
			}
		}
	}
	if counts[201] != 1 || counts[409] != 19 {
		t.Fatalf("HTTP responses: %v", counts)
	}
	var count int
	err := f.pool.QueryRow(t.Context(), `SELECT count(*) FROM bookings WHERE user_id IN ($1,$2) AND status='active'`, a.id, b.id).Scan(&count)
	if err != nil || count != 1 {
		t.Fatalf("active bookings: %d, err=%v", count, err)
	}
}

func TestBookingConstraints(t *testing.T) {
	f := setup(t)
	g := f.guest(t)
	for _, tc := range []struct {
		nights, guests, capacity int
		code                     string
	}{
		{0, 1, 2, "23514"}, {366, 1, 2, "23514"}, {1, 0, 2, "23514"}, {1, 3, 2, "23514"}, {1, 3, 4, "23503"},
	} {
		_, err := f.pool.Exec(t.Context(), `INSERT INTO bookings
            (user_id,idempotency_key,room_id,capacity,nightly_price,start_date,end_date,guests)
            VALUES ($1,'invalid',203,$2,4200,'2070-06-01',date '2070-06-01'+$3::integer,$4)`,
			g.id, tc.capacity, tc.nights, tc.guests)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != tc.code {
			t.Fatalf("%+v: %v", tc, err)
		}
	}
}
func TestConcurrentRetries(t *testing.T) {
	f := setup(t)
	g := f.guest(t)
	const body = `{"room_id":402,"start_date":"2070-05-01","end_date":"2071-05-01","guests":4}`
	start := make(chan struct{})
	results := make(chan *httptest.ResponseRecorder, 8)
	for range cap(results) {
		go func() {
			<-start
			results <- f.call(t.Context(), g, "POST", "bookings", "retry", body)
		}()
	}
	close(start)
	created := 0
	var id string
	for range cap(results) {
		w := <-results
		if w.Code == 201 {
			created++
		} else if w.Code != 200 {
			t.Errorf("retry: %d %s", w.Code, w.Body)
		}
		var b booking
		if err := json.Unmarshal(w.Body.Bytes(), &b); err != nil || b.ID == "" || b.Total != 365*9900 || id != "" && b.ID != id {
			t.Errorf("retry: %+v (err=%v), expected a single id and 365 nights at 9900", b, err)
		}
		id = b.ID
	}
	if created != 1 {
		t.Errorf("%d new bookings, want one", created)
	}
}
