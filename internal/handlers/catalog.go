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
func (h *Handler) freeSlots(ctx context.Context, doctorID int, day time.Time) ([]time.Time, error) {
	wd := int(day.Weekday())
	if wd == 0 {
		wd = 7
	}
	var from, to string
	err := h.DB.QueryRow(ctx, `SELECT to_char(start_time, 'HH24:MI'), to_char(end_time, 'HH24:MI')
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

	rows, err := h.DB.Query(ctx, `SELECT starts_at FROM appointments
		WHERE doctor_id=$1 AND status IN ('scheduled','completed') AND starts_at >= $2 AND starts_at < $3`,
		doctorID, day, day.AddDate(0, 0, 1))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	booked := map[int64]bool{}
	for rows.Next() {
		var t time.Time
		if err := rows.Scan(&t); err != nil {
			return nil, err
		}
		booked[t.Unix()] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	slots := []time.Time{}
	step := slotMinutes * time.Minute
	for t := begin; !t.Add(step).After(end); t = t.Add(step) {
		if t.After(time.Now()) && !booked[t.Unix()] {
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
	slots, err := h.freeSlots(r.Context(), id, day)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, slots)
}
