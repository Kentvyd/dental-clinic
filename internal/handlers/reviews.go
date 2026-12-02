package handlers

import (
	"net/http"
	"strings"

	"dental-clinic/internal/auth"
)

// CreateReview сохраняет отзыв, но только на завершённый приём самого пациента.
func (h *Handler) CreateReview(w http.ResponseWriter, r *http.Request) {
	var in struct {
		AppointmentID int    `json:"appointment_id"`
		Rating        int    `json:"rating"`
		Comment       string `json:"comment"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Rating < 1 || in.Rating > 5 || in.AppointmentID <= 0 {
		writeError(w, http.StatusBadRequest, "оценка должна быть от 1 до 5")
		return
	}
	ctx := r.Context()
	pid, err := h.patientID(ctx, auth.User(r).UserID)
	if err != nil {
		serverError(w, err)
		return
	}
	tag, err := h.DB.Exec(ctx, `INSERT INTO reviews (appointment_id, patient_id, doctor_id, rating, comment)
		SELECT id, patient_id, doctor_id, $3::smallint, $4::text FROM appointments
		WHERE id = $1 AND patient_id = $2 AND status = 'completed'`,
		in.AppointmentID, pid, in.Rating, strings.TrimSpace(in.Comment))
	if isUnique(err) {
		writeError(w, http.StatusConflict, "отзыв на этот приём уже оставлен")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, http.StatusForbidden, "отзыв можно оставить только после завершённого приёма")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"status": "ok"})
}

// HideReview скрывает отзыв с сайта (действие администратора).
func (h *Handler) HideReview(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusBadRequest, "некорректный id отзыва")
		return
	}
	tag, err := h.DB.Exec(r.Context(), `UPDATE reviews SET is_hidden = true WHERE id = $1`, id)
	if err != nil {
		serverError(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, http.StatusNotFound, "отзыв не найден")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "hidden"})
}

// Stats возвращает простую статистику клиники для панели администратора.
func (h *Handler) Stats(w http.ResponseWriter, r *http.Request) {
	type byStatus struct {
		Status string `json:"status"`
		Count  int    `json:"count"`
	}
	ctx := r.Context()
	var patients, doctors int
	var revenue float64
	if err := h.DB.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM patients)::int,
		(SELECT count(*) FROM doctors)::int,
		(SELECT COALESCE(sum(price_at_time), 0) FROM visit_services)::float8`).Scan(&patients, &doctors, &revenue); err != nil {
		serverError(w, err)
		return
	}
	statuses, err := collect[byStatus](ctx, h.DB,
		`SELECT status, count(*)::int FROM appointments GROUP BY status ORDER BY status`)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"patients": patients, "doctors": doctors, "revenue": revenue, "appointments": statuses,
	})
}
