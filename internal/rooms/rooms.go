// Package rooms validates stays and searches the shared catalogue.
package rooms

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Room struct {
	Number   int    `json:"room_number"`
	Capacity int    `json:"capacity"`
	Type     string `json:"type"`
	Price    int    `json:"price"`
}

type Stay struct {
	Start  string `json:"start_date"`
	End    string `json:"end_date"`
	Guests int    `json:"guests"`
}

var ErrInvalidStay = errors.New("Укажите 1–4 гостей и 1–365 ночей с заездом не раньше сегодняшнего дня")

// Nights counts calendar days in UTC, independent of DST or the host's zone.
func (s Stay) Nights(now time.Time) (int, error) {
	start, err := time.Parse(time.DateOnly, s.Start)
	if err != nil || start.Before(now.UTC().Truncate(24*time.Hour)) {
		return 0, ErrInvalidStay
	}
	end, err := time.Parse(time.DateOnly, s.End)
	if err != nil || !end.After(start) || s.Guests < 1 || s.Guests > 4 {
		return 0, ErrInvalidStay
	}
	nights := int(end.Sub(start) / (24 * time.Hour))
	if nights > 365 {
		return 0, ErrInvalidStay
	}
	return nights, nil
}

type Results struct {
	Rooms  []Room `json:"rooms"`
	Nights int    `json:"nights"`
}

func Search(ctx context.Context, pool *pgxpool.Pool, stay Stay, category string, now time.Time) (Results, error) {
	nights, err := stay.Nights(now)
	if err != nil {
		return Results{}, err
	}
	rows, err := pool.Query(ctx, `
        SELECT r.id, r.capacity, r.type, r.price
        FROM rooms r
        WHERE r.capacity >= $1 AND ($2::text = '' OR r.type = $2)
          AND NOT EXISTS (
              SELECT 1 FROM bookings b
              WHERE b.room_id = r.id AND b.status = 'active'
                AND daterange(b.start_date,b.end_date,'[)') && daterange($3::date,$4::date,'[)')
          )
        ORDER BY r.price, r.id`, stay.Guests, category, stay.Start, stay.End)
	if err != nil {
		return Results{}, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Room])
	return Results{Rooms: list, Nights: nights}, err
}
