package handlers

import (
	"context"
	"errors"
	"net/http"
	"time"

	"dental-clinic/internal/auth"

	"github.com/jackc/pgx/v5"
)

type myApptDTO struct {
	ID             int       `json:"id"`
	DoctorID       int       `json:"doctor_id"`
	Doctor         string    `json:"doctor"`
	Specialization string    `json:"specialization"`
	StartsAt       time.Time `json:"starts_at"`
	EndsAt         time.Time `json:"ends_at"`
	Status         string    `json:"status"`
	HasReview      bool      `json:"has_review"`
}

type dayApptDTO struct {
	ID        int       `json:"id"`
	PatientID int       `json:"patient_id"`
	Patient   string    `json:"patient"`
	StartsAt  time.Time `json:"starts_at"`
	Status    string    `json:"status"`
}

type recordItem struct {
	ServiceID   int  `json:"service_id"`
	ToothNumber *int `json:"tooth_number"`
}

// CreateAppointment записывает пациента к врачу, если выбранное время действительно свободно.
func (h *Handler) CreateAppointment(w http.ResponseWriter, r *http.Request) {
	var in struct {
		DoctorID int       `json:"doctor_id"`
		StartsAt time.Time `json:"starts_at"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.DoctorID <= 0 || in.StartsAt.IsZero() {
		writeError(w, http.StatusBadRequest, "укажите врача и время")
		return
	}
	ctx := r.Context()
	tx, err := h.DB.Begin(ctx)
	if err != nil {
		serverError(w, err)
		return
	}
	defer tx.Rollback(ctx)
	if !lockDoctor(w, ctx, tx, in.DoctorID) {
		return
	}
	free, err := slotFree(ctx, tx, in.DoctorID, in.StartsAt, slotMinutes*time.Minute, 0)
	if err != nil {
		serverError(w, err)
		return
	}
	if !free {
		writeError(w, http.StatusConflict, "это время недоступно")
		return
	}
	pid, err := h.patientID(ctx, auth.User(r).UserID)
	if err != nil {
		serverError(w, err)
		return
	}
	var id int
	err = tx.QueryRow(ctx, `INSERT INTO appointments (patient_id, doctor_id, starts_at, ends_at)
		VALUES ($1, $2, $3, $4) RETURNING id`, pid, in.DoctorID, in.StartsAt,
		in.StartsAt.Add(slotMinutes*time.Minute)).Scan(&id)
	if isBookingConflict(err) {
		writeError(w, http.StatusConflict, "это время уже занято")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	if err = tx.Commit(ctx); err != nil {
		serverError(w, err)
		return
	}
	h.notify(r.Context(), "created", id, "Новая запись на приём")
	writeJSON(w, http.StatusCreated, map[string]int{"id": id})
}

// MyAppointments возвращает записи текущего пациента с пагинацией (limit, offset).
func (h *Handler) MyAppointments(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	pid, err := h.patientID(ctx, auth.User(r).UserID)
	if err != nil {
		serverError(w, err)
		return
	}
	limit, offset := paging(r)
	list, err := collect[myApptDTO](ctx, h.DB, `
		SELECT a.id, a.doctor_id, du.full_name, s.name, a.starts_at, a.ends_at, a.status,
		       EXISTS (SELECT 1 FROM reviews rv WHERE rv.appointment_id = a.id)
		FROM appointments a
		JOIN doctors d ON d.id = a.doctor_id
		JOIN users du ON du.id = d.user_id
		JOIN specializations s ON s.id = d.specialization_id
		WHERE a.patient_id = $1
		ORDER BY a.starts_at DESC LIMIT $2 OFFSET $3`, pid, limit, offset)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// DoctorDay возвращает записи текущего врача на выбранную дату (параметр date, по умолчанию сегодня).
func (h *Handler) DoctorDay(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	dateStr := r.URL.Query().Get("date")
	if dateStr == "" {
		dateStr = time.Now().Format("2006-01-02")
	}
	day, err := time.ParseInLocation("2006-01-02", dateStr, time.Local)
	if err != nil {
		writeError(w, http.StatusBadRequest, "дата должна быть в формате ГГГГ-ММ-ДД")
		return
	}
	did, err := h.doctorID(ctx, auth.User(r).UserID)
	if err != nil {
		serverError(w, err)
		return
	}
	list, err := collect[dayApptDTO](ctx, h.DB, `
		SELECT a.id, a.patient_id, pu.full_name, a.starts_at, a.status
		FROM appointments a
		JOIN patients p ON p.id = a.patient_id
		JOIN users pu ON pu.id = p.user_id
		WHERE a.doctor_id = $1 AND a.starts_at >= $2 AND a.starts_at < $3
		ORDER BY a.starts_at`, did, day, day.AddDate(0, 0, 1))
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// CancelAppointment отменяет запись: пациент — только свою, администратор — любую.
func (h *Handler) CancelAppointment(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusBadRequest, "некорректный id записи")
		return
	}
	u := auth.User(r)
	q := `UPDATE appointments SET status='cancelled' WHERE id=$1 AND status='scheduled'`
	args := []any{id}
	if u.Role == "patient" {
		pid, err := h.patientID(r.Context(), u.UserID)
		if err != nil {
			serverError(w, err)
			return
		}
		q += ` AND patient_id=$2`
		args = append(args, pid)
	}
	tag, err := h.DB.Exec(r.Context(), q, args...)
	if err != nil {
		serverError(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, http.StatusNotFound, "запись не найдена или её уже нельзя отменить")
		return
	}
	h.notify(r.Context(), "cancelled", id, "Запись отменена")
	writeJSON(w, http.StatusOK, map[string]string{"status": "cancelled"})
}

// SaveRecord сохраняет карту приёма: жалобы, диагноз и услуги из прайса (с номерами зубов), и завершает приём.
func (h *Handler) SaveRecord(w http.ResponseWriter, r *http.Request) {
	apptID, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusBadRequest, "некорректный id записи")
		return
	}
	var in struct {
		Complaints string       `json:"complaints"`
		Diagnosis  string       `json:"diagnosis"`
		Notes      string       `json:"notes"`
		Items      []recordItem `json:"items"`
	}
	if !decode(w, r, &in) {
		return
	}
	for _, it := range in.Items {
		if it.ToothNumber != nil && !validTooth(*it.ToothNumber) {
			writeError(w, http.StatusBadRequest, "номер зуба должен быть в системе FDI (11-18, 21-28, 31-38, 41-48)")
			return
		}
	}
	ctx := r.Context()
	did, err := h.doctorID(ctx, auth.User(r).UserID)
	if err != nil {
		serverError(w, err)
		return
	}
	tx, err := h.DB.Begin(ctx)
	if err != nil {
		serverError(w, err)
		return
	}
	defer tx.Rollback(ctx)

	var status string
	err = tx.QueryRow(ctx, `SELECT status FROM appointments WHERE id=$1 AND doctor_id=$2 FOR UPDATE`,
		apptID, did).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "запись не найдена")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	if status != "scheduled" {
		writeError(w, http.StatusConflict, "завершить можно только запланированный приём")
		return
	}
	var recID int
	err = tx.QueryRow(ctx, `INSERT INTO visit_records (appointment_id, complaints, diagnosis, notes)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (appointment_id) DO UPDATE
		SET complaints = EXCLUDED.complaints, diagnosis = EXCLUDED.diagnosis, notes = EXCLUDED.notes
		RETURNING id`, apptID, in.Complaints, in.Diagnosis, in.Notes).Scan(&recID)
	if err != nil {
		serverError(w, err)
		return
	}
	for _, it := range in.Items {
		tag, err := tx.Exec(ctx, `INSERT INTO visit_services (visit_record_id, service_id, tooth_number, price_at_time)
			SELECT $1::int, id, $3::smallint, price FROM services WHERE id = $2`,
			recID, it.ServiceID, it.ToothNumber)
		if err != nil {
			serverError(w, err)
			return
		}
		if tag.RowsAffected() == 0 {
			writeError(w, http.StatusBadRequest, "услуга не найдена в прайсе")
			return
		}
	}
	if _, err = tx.Exec(ctx, `UPDATE appointments SET status='completed' WHERE id=$1`, apptID); err != nil {
		serverError(w, err)
		return
	}
	if err = tx.Commit(ctx); err != nil {
		serverError(w, err)
		return
	}
	h.notify(r.Context(), "completed", apptID, "Приём завершён")
	writeJSON(w, http.StatusOK, map[string]string{"status": "completed"})
}

// slotFree проверяет, что время t входит в список свободных слотов врача.
func slotFree(ctx context.Context, db slotQuerier, doctorID int, t time.Time, duration time.Duration, excludeID int) (bool, error) {
	local := t.In(time.Local)
	day := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.Local)
	slots, err := freeSlots(ctx, db, doctorID, day, duration, excludeID)
	if err != nil {
		return false, err
	}
	for _, s := range slots {
		if s.Equal(t) {
			return true, nil
		}
	}
	return false, nil
}

// RescheduleAppointment переносит запись на другое свободное время: пациент — свою, администратор — любую.
func (h *Handler) RescheduleAppointment(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusBadRequest, "некорректный id записи")
		return
	}
	var in struct {
		StartsAt time.Time `json:"starts_at"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.StartsAt.IsZero() {
		writeError(w, http.StatusBadRequest, "укажите новое время")
		return
	}
	ctx := r.Context()
	var doctorID, patientID int
	var status string
	var startsAt, endsAt time.Time
	tx, err := h.DB.Begin(ctx)
	if err != nil {
		serverError(w, err)
		return
	}
	defer tx.Rollback(ctx)
	err = tx.QueryRow(ctx, `SELECT doctor_id, patient_id, status, starts_at, ends_at FROM appointments WHERE id=$1`, id).
		Scan(&doctorID, &patientID, &status, &startsAt, &endsAt)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "запись не найдена")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	if u := auth.User(r); u.Role == "patient" {
		pid, err := h.patientID(ctx, u.UserID)
		if err != nil || pid != patientID {
			writeError(w, http.StatusNotFound, "запись не найдена")
			return
		}
	}
	if status != "scheduled" {
		writeError(w, http.StatusConflict, "перенести можно только запланированную запись")
		return
	}
	if !lockDoctor(w, ctx, tx, doctorID) {
		return
	}
	// Повторно читаем запись после блокировки врача: параллельный перенос мог изменить её.
	err = tx.QueryRow(ctx, `SELECT status, starts_at, ends_at FROM appointments WHERE id=$1 FOR UPDATE`, id).
		Scan(&status, &startsAt, &endsAt)
	if err != nil {
		serverError(w, err)
		return
	}
	if status != "scheduled" {
		writeError(w, http.StatusConflict, "запись уже изменилась")
		return
	}
	duration := endsAt.Sub(startsAt)
	free, err := slotFree(ctx, tx, doctorID, in.StartsAt, duration, id)
	if err != nil {
		serverError(w, err)
		return
	}
	if !free {
		writeError(w, http.StatusConflict, "это время недоступно")
		return
	}
	tag, err := tx.Exec(ctx, `UPDATE appointments SET starts_at=$2, ends_at=$3
		WHERE id=$1 AND status='scheduled'`, id, in.StartsAt, in.StartsAt.Add(duration))
	if isBookingConflict(err) {
		writeError(w, http.StatusConflict, "это время уже занято")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	if tag.RowsAffected() != 1 {
		writeError(w, http.StatusConflict, "запись уже изменилась")
		return
	}
	if err = tx.Commit(ctx); err != nil {
		serverError(w, err)
		return
	}
	h.notify(r.Context(), "rescheduled", id, "Запись перенесена")
	writeJSON(w, http.StatusOK, map[string]string{"status": "rescheduled"})
}

// lockDoctor сериализует запись, перенос и изменение графика одного врача.
func lockDoctor(w http.ResponseWriter, ctx context.Context, tx pgx.Tx, doctorID int) bool {
	var id int
	err := tx.QueryRow(ctx, `SELECT id FROM doctors WHERE id=$1 FOR UPDATE`, doctorID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "врач не найден")
		return false
	}
	if err != nil {
		serverError(w, err)
		return false
	}
	return true
}
