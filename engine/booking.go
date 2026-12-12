// Adapted from Erste-ritter/hotel-booking-system (MIT), models.go and handlers.go.
package main

import (
	"fmt"
	"time"
)

// Room retains the web catalogue's JSON keys. Synthetic prices are whole rubles.
type Room struct {
	Number   int    `json:"room_number"`
	Capacity int    `json:"capacity"`
	Type     string `json:"type"`
	Price    int    `json:"price"`
}

var catalogue = []Room{
	{101, 1, "Эконом", 2800}, {203, 2, "Стандарт", 4200}, {305, 2, "Бизнес", 5400},
	{302, 3, "Полулюкс", 6100}, {204, 4, "Семейный", 7200}, {401, 2, "Люкс", 8600}, {402, 4, "Апартаменты", 9900},
}

type Booking struct {
	ID     int    `json:"id"`
	RoomID int    `json:"room_id"`
	Start  string `json:"start_date"`
	End    string `json:"end_date"`
	Guests int    `json:"guests"`
	Total  int    `json:"total"`
}
type Request struct {
	Action    string    `json:"action"`
	Today     string    `json:"today"`
	Type      string    `json:"type"`
	Selection Booking   `json:"selection"`
	History   []Booking `json:"history"`
}
type Result struct {
	Rooms   []Room    `json:"rooms"`
	History []Booking `json:"history"`
	Nights  int       `json:"nights"`
	Error   string    `json:"error"`
}

func nights(b Booking, today string) (int, string) {
	start, e := time.Parse(time.DateOnly, b.Start)
	end, f := time.Parse(time.DateOnly, b.End)
	if e != nil || f != nil {
		return 0, "Выберите обе даты."
	}
	if b.Start < today {
		return 0, "Заезд не может быть в прошлом."
	}
	if !end.After(start) {
		return 0, "Выезд должен быть позже заезда."
	}
	n := int(end.Sub(start).Hours() / 24)
	if n > 365 {
		return 0, "Выберите период до 365 ночей."
	}
	if b.Guests < 1 || b.Guests > 4 {
		return 0, "Выберите от 1 до 4 гостей."
	}
	return n, ""
}
func available(number int, b Booking, history []Booking) bool {
	for _, old := range history {
		if number == old.RoomID && old.Start < b.End && b.Start < old.End {
			return false
		}
	}
	return true
}
func run(q Request) Result {
	b := q.Selection
	out := Result{History: q.History, Rooms: []Room{}}
	if q.Action == "catalogue" {
		out.Rooms = catalogue
		return out
	}
	if q.Action == "cancel" {
		for i, old := range q.History {
			if old.ID == b.ID && old.Start >= q.Today {
				out.History = append(append([]Booking{}, q.History[:i]...), q.History[i+1:]...)
				return out
			}
		}
		out.Error = "Бронь недоступна для отмены."
		return out
	}
	out.Nights, out.Error = nights(b, q.Today)
	if out.Error != "" {
		return out
	}
	for _, r := range catalogue {
		if r.Capacity < b.Guests || (q.Type != "" && q.Type != r.Type) || !available(r.Number, b, q.History) {
			continue
		}
		out.Rooms = append(out.Rooms, r)
		if q.Action == "book" && b.RoomID == r.Number {
			b.Total = out.Nights * r.Price
			b.ID = 1
			for _, old := range q.History {
				if old.ID >= b.ID {
					b.ID = old.ID + 1
				}
			}
			out.History = append([]Booking{b}, q.History...)
			return out
		}
	}
	if q.Action == "book" {
		out.Error = fmt.Sprintf("Номер №%d недоступен. Измените даты или выберите другой номер.", b.RoomID)
	}
	return out
}
