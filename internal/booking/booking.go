// Package booking owns reservations, including their ownership and lifecycle.
package booking

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"hotel/mobile/internal/rooms"
)

type request struct {
	RoomID int `json:"room_id"`
	rooms.Stay
}

type booking struct {
	ID string `json:"id"`
	request
	Total  int64  `json:"total"`
	Status string `json:"status"`
}

type service struct {
	pool *pgxpool.Pool
	now  func() time.Time
}

var (
	errRoom     = errors.New("Номер не найден")
	errCapacity = errors.New("Число гостей превышает вместимость номера")
	errOverlap  = errors.New("Номер уже занят. Измените даты или выберите другой номер")
	errKey      = errors.New("Этот Idempotency-Key уже использован для другой заявки")
	errBooking  = errors.New("Бронь не найдена")
	errCancel   = errors.New("Отменить можно только активную бронь до дня заезда")
)

const columns = `id::text, room_id, to_char(start_date,'YYYY-MM-DD'),
    to_char(end_date,'YYYY-MM-DD'), guests, total, status`

func scanBooking(row pgx.Row) (booking, error) {
	var b booking
	err := row.Scan(&b.ID, &b.RoomID, &b.Start, &b.End, &b.Guests, &b.Total, &b.Status)
	return b, err
}

func (s service) list(ctx context.Context, user string) ([]booking, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+columns+` FROM bookings WHERE user_id=$1
        ORDER BY created_at DESC, id DESC`, user)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (booking, error) { return scanBooking(row) })
}

// create returns the persisted booking and whether it was newly created.
func (s service) create(ctx context.Context, user, key string, q request) (booking, bool, error) {
	if q.RoomID < 1 || q.RoomID > math.MaxInt32 {
		return booking{}, false, errRoom
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return booking{}, false, err
	}
	defer tx.Rollback(ctx)

	// Serialize retries for the same user and key, even across API replicas.
	// Hash collisions merely delay unrelated requests. The UNIQUE constraint
	// and lookup always use the full key and authenticated user.
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1),hashtext($2))`, user, key); err != nil {
		return booking{}, false, err
	}
	prior, err := scanBooking(tx.QueryRow(ctx, `SELECT `+columns+` FROM bookings
        WHERE user_id=$1 AND idempotency_key=$2`, user, key))
	if err == nil {
		if prior.request != q {
			return booking{}, false, errKey
		}
		return prior, false, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return booking{}, false, err
	}
	if _, err := q.Nights(s.now()); err != nil {
		return booking{}, false, err
	}

	// Stabilize price/capacity and order concurrent inserts for one room to
	// avoid deadlocks on the GiST index. Only EXCLUDE decides availability.
	var capacity, price int
	err = tx.QueryRow(ctx, `SELECT capacity,price FROM rooms WHERE id=$1 FOR UPDATE`, q.RoomID).Scan(&capacity, &price)
	if errors.Is(err, pgx.ErrNoRows) {
		return booking{}, false, errRoom
	}
	if err != nil {
		return booking{}, false, err
	}
	if q.Guests > capacity {
		return booking{}, false, errCapacity
	}

	b, err := scanBooking(tx.QueryRow(ctx, `INSERT INTO bookings
        (user_id,idempotency_key,room_id,capacity,nightly_price,start_date,end_date,guests)
        VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING `+columns,
		user, key, q.RoomID, capacity, price, q.Start, q.End, q.Guests))
	var dbErr *pgconn.PgError
	if errors.As(err, &dbErr) && dbErr.Code == "23P01" && dbErr.ConstraintName == "bookings_no_overlap" {
		return booking{}, false, errOverlap
	}
	if err != nil {
		return booking{}, false, err
	}
	if err = tx.Commit(ctx); err != nil {
		return booking{}, false, err
	}
	return b, true, nil
}

func (s service) cancel(ctx context.Context, user, id string) (booking, error) {
	b, err := scanBooking(s.pool.QueryRow(ctx, `UPDATE bookings SET status='cancelled'
        WHERE user_id=$1 AND id=$2 AND status='active' AND start_date > $3
        RETURNING `+columns, user, id, s.now().UTC().Format(time.DateOnly)))
	if !errors.Is(err, pgx.ErrNoRows) {
		return b, err
	}

	// The fallback must also be owner-scoped to avoid disclosing other bookings.
	var own bool
	err = s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM bookings WHERE user_id=$1 AND id=$2)`, user, id).Scan(&own)
	if err != nil {
		return booking{}, err
	}
	if !own {
		return booking{}, errBooking
	}
	return booking{}, errCancel
}
