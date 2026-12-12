package booking

import (
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgxpool"

	"hotel/mobile/internal/auth"
	"hotel/mobile/internal/platform"
	"hotel/mobile/internal/rooms"
)

var (
	keyPattern  = regexp.MustCompile(`^[!-~]{1,128}$`)
	uuidPattern = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
)

func RegisterRoutes(mux *http.ServeMux, pool *pgxpool.Pool, sessions *auth.SessionService, origins []string, now func() time.Time) {
	s := service{pool, now}
	protected := func(fn http.HandlerFunc) http.Handler {
		return platform.Chain(fn, auth.OriginGuard(origins), auth.RequireAuth(sessions), auth.CSRFProtect())
	}
	mux.HandleFunc("GET /api/v1/rooms", s.searchRooms)
	mux.Handle("GET /api/v1/bookings", protected(s.listBookings))
	mux.Handle("POST /api/v1/bookings", protected(s.createBooking))
	mux.Handle("POST /api/v1/bookings/{id}/cancel", protected(s.cancelBooking))
}

func (s service) searchRooms(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	guests, err := strconv.Atoi(q.Get("guests"))
	if !utf8.ValidString(q.Get("type")) || strings.ContainsRune(q.Get("type"), 0) {
		platform.WriteError(w, r, http.StatusUnprocessableEntity, "validation_error", "Некорректная категория номера")
		return
	}
	if err != nil {
		writeError(w, r, rooms.ErrInvalidStay)
		return
	}
	stay := rooms.Stay{Start: q.Get("start_date"), End: q.Get("end_date"), Guests: guests}
	results, err := rooms.Search(r.Context(), s.pool, stay, q.Get("type"), s.now())
	if err != nil {
		writeError(w, r, err)
		return
	}
	platform.WriteJSON(w, http.StatusOK, results)
}

func (s service) listBookings(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.UserFromContext(r.Context())
	list, err := s.list(r.Context(), user.ID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	platform.WriteJSON(w, http.StatusOK, map[string][]booking{"bookings": list})
}

func (s service) createBooking(w http.ResponseWriter, r *http.Request) {
	keys := r.Header.Values("Idempotency-Key")
	if len(keys) != 1 || !keyPattern.MatchString(keys[0]) {
		platform.WriteError(w, r, http.StatusBadRequest, "invalid_key", "Укажите Idempotency-Key длиной от 1 до 128 печатных символов ASCII без пробелов")
		return
	}
	var q request
	if err := platform.DecodeJSON(r, &q); err != nil {
		switch {
		case errors.Is(err, platform.ErrUnsupportedMediaType):
			platform.WriteError(w, r, http.StatusUnsupportedMediaType, "unsupported_media_type", "Используйте application/json")
		case errors.Is(err, platform.ErrBodyTooLarge):
			platform.WriteError(w, r, http.StatusRequestEntityTooLarge, "body_too_large", "Слишком большой запрос")
		default:
			platform.WriteError(w, r, http.StatusBadRequest, "bad_request", "Неверный формат заявки")
		}
		return
	}
	user, _ := auth.UserFromContext(r.Context())
	b, created, err := s.create(r.Context(), user.ID, keys[0], q)
	if err != nil {
		writeError(w, r, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	platform.WriteJSON(w, status, b)
}

func (s service) cancelBooking(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !uuidPattern.MatchString(id) {
		writeError(w, r, errBooking)
		return
	}
	user, _ := auth.UserFromContext(r.Context())
	b, err := s.cancel(r.Context(), user.ID, id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	platform.WriteJSON(w, http.StatusOK, b)
}

func writeError(w http.ResponseWriter, r *http.Request, err error) {
	switch err {
	case rooms.ErrInvalidStay, errCapacity:
		platform.WriteError(w, r, http.StatusUnprocessableEntity, "validation_error", err.Error())
	case errRoom, errBooking:
		platform.WriteError(w, r, http.StatusNotFound, "not_found", err.Error())
	case errOverlap:
		platform.WriteError(w, r, http.StatusConflict, "room_unavailable", err.Error())
	case errKey:
		platform.WriteError(w, r, http.StatusConflict, "idempotency_conflict", err.Error())
	case errCancel:
		platform.WriteError(w, r, http.StatusConflict, "cannot_cancel", err.Error())
	default:
		platform.WriteError(w, r, http.StatusInternalServerError, "internal_error", "Внутренняя ошибка")
	}
}
