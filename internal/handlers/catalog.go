package handlers

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

// slotMinutes — длительность одной записи к врачу.
const slotMinutes = 30

type specDTO struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type serviceDTO struct {
	ID          int     `json:"id"`
	Name        string  `json:"name"`
	Price       float64 `json:"price"`
	DurationMin int     `json:"duration_min"`
}

type doctorDTO struct {
	ID               int     `json:"id"`
	Name             string  `json:"name"`
	SpecializationID int     `json:"specialization_id"`
	Specialization   string  `json:"specialization"`
	Experience       int     `json:"experience"`
	Bio              string  `json:"bio"`
	Rating           float64 `json:"rating"`
	Reviews          int     `json:"reviews"`
}

type reviewDTO struct {
	ID        int       `json:"id"`
	Patient   string    `json:"patient"`
	Rating    int       `json:"rating"`
	Comment   string    `json:"comment"`
	CreatedAt time.Time `json:"created_at"`
}

// Specializations возвращает список специализаций врачей.
func (h *Handler) Specializations(w http.ResponseWriter, r *http.Request) {
	list, err := collect[specDTO](r.Context(), h.DB, `SELECT id, name FROM specializations ORDER BY name`)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// Services возвращает прайс-лист услуг.
func (h *Handler) Services(w http.ResponseWriter, r *http.Request) {
	list, err := collect[serviceDTO](r.Context(), h.DB,
		`SELECT id, name, price::float8, duration_min FROM services ORDER BY name`)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// Doctors возвращает врачей со средним рейтингом; можно фильтровать по specialization_id.
func (h *Handler) Doctors(w http.ResponseWriter, r *http.Request) {
	spec, _ := strconv.Atoi(r.URL.Query().Get("specialization_id"))
	list, err := collect[doctorDTO](r.Context(), h.DB, `
		SELECT d.id, u.full_name, d.specialization_id, s.name, d.experience_years::int, COALESCE(d.bio, ''),
		       COALESCE(ROUND(AVG(r.rating) FILTER (WHERE NOT r.is_hidden), 1), 0)::float8,
		       (COUNT(r.id) FILTER (WHERE NOT r.is_hidden))::int
		FROM doctors d
		JOIN users u ON u.id = d.user_id
		JOIN specializations s ON s.id = d.specialization_id
		LEFT JOIN reviews r ON r.doctor_id = d.id
		WHERE ($1 = 0 OR d.specialization_id = $1)
		GROUP BY d.id, u.full_name, s.name
		ORDER BY u.full_name`, spec)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// DoctorReviews возвращает видимые отзывы о враче.
func (h *Handler) DoctorReviews(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusBadRequest, "некорректный id врача")
		return
	}
	list, err := collect[reviewDTO](r.Context(), h.DB, `
		SELECT r.id, u.full_name, r.rating::int, COALESCE(r.comment, ''), r.created_at
		FROM reviews r
		JOIN patients p ON p.id = r.patient_id
		JOIN users u ON u.id = p.user_id
		WHERE r.doctor_id = $1 AND NOT r.is_hidden
		ORDER BY r.created_at DESC`, id)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// freeSlots считает свободное время врача на день: рабочие часы минус занятые и прошедшие слоты.
type slotQuerier interface {
	QueryRow(context.Context, string, ...any) pgx.Row
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

type bookingInterval struct { start, end time.Time }

func overlaps(start, end, otherStart, otherEnd time.Time) bool {
	return start.Before(otherEnd) && otherStart.Before(end)
}

func freeSlots(ctx context.Context, db slotQuerier, doctorID int, day time.Time, duration time.Duration, excludeID int) ([]time.Time, error) {
	wd := int(day.Weekday())
	if wd == 0 {
		wd = 7
	}
	var from, to string
	err := db.QueryRow(ctx, `SELECT to_char(start_time, 'HH24:MI'), to_char(end_time, 'HH24:MI')
		FROM doctor_schedules WHERE doctor_id=$1 AND weekday=$2`, doctorID, wd).Scan(&from, &to)
	if errors.Is(err, pgx.ErrNoRows) {
		return []time.Time{}, nil
	}
	if err != nil {
		return nil, err
	}
	var sh, sm, eh, em int
	fmt.Sscanf(from, "%d:%d", &sh, &sm)
	fmt.Sscanf(to, "%d:%d", &eh, &em)
	begin := time.Date(day.Year(), day.Month(), day.Day(), sh, sm, 0, 0, day.Location())
	end := time.Date(day.Year(), day.Month(), day.Day(), eh, em, 0, 0, day.Location())

	rows, err := db.Query(ctx, `SELECT starts_at, ends_at FROM appointments
		WHERE doctor_id=$1 AND status IN ('scheduled','completed') AND starts_at < $3 AND ends_at > $2 AND id <> $4`,
		doctorID, day, day.AddDate(0, 0, 1), excludeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var booked []bookingInterval
	for rows.Next() {
		var b bookingInterval
		if err := rows.Scan(&b.start, &b.end); err != nil {
			return nil, err
		}
		booked = append(booked, b)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	slots := []time.Time{}
	step := slotMinutes * time.Minute
	now := time.Now()
	for t := begin; !t.Add(duration).After(end); t = t.Add(step) {
		if !t.After(now) {
			continue
		}
		free := true
		for _, b := range booked {
			if overlaps(t, t.Add(duration), b.start, b.end) {
				free = false
				break
			}
		}
		if free {
			slots = append(slots, t)
		}
	}
	return slots, nil
}

// Slots возвращает свободные слоты врача на дату из параметра date (ГГГГ-ММ-ДД).
func (h *Handler) Slots(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusBadRequest, "некорректный id врача")
		return
	}
	day, err := time.ParseInLocation("2006-01-02", r.URL.Query().Get("date"), time.Local)
	if err != nil {
		writeError(w, http.StatusBadRequest, "дата должна быть в формате ГГГГ-ММ-ДД")
		return
	}
	minutes := slotMinutes
	if raw := r.URL.Query().Get("minutes"); raw != "" {
		minutes, err = strconv.Atoi(raw)
		if err != nil || minutes < 1 || minutes > 1440 {
			writeError(w, http.StatusBadRequest, "некорректная длительность")
			return
		}
	}
	slots, err := freeSlots(r.Context(), h.DB, id, day, time.Duration(minutes)*time.Minute, 0)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, slots)
}
