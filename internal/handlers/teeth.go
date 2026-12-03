package handlers

import (
	"net/http"
	"time"

	"dental-clinic/internal/auth"
)

var toothStatuses = map[string]bool{"healthy": true, "caries": true, "filling": true, "crown": true, "removed": true}

type toothDTO struct {
	Tooth  int    `json:"tooth_number"`
	Status string `json:"status"`
}

type historyDTO struct {
	Date      time.Time `json:"date"`
	Service   string    `json:"service"`
	Price     float64   `json:"price"`
	Doctor    string    `json:"doctor"`
	Diagnosis string    `json:"diagnosis"`
}

// canView: пациент видит свою карту, врач — карту пациента со своим действующим или завершённым приёмом.
func (h *Handler) canView(w http.ResponseWriter, r *http.Request, patientID int) bool {
	u := auth.User(r)
	var allowed bool
	var err error
	switch u.Role {
	case "patient":
		err = h.DB.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM patients WHERE id=$1 AND user_id=$2)`, patientID, u.UserID).Scan(&allowed)
	case "doctor":
		err = h.DB.QueryRow(r.Context(), `SELECT EXISTS (
			SELECT 1 FROM appointments a JOIN doctors d ON d.id=a.doctor_id
			WHERE a.patient_id=$1 AND d.user_id=$2 AND a.status IN ('scheduled','completed'))`, patientID, u.UserID).Scan(&allowed)
	}
	if err != nil {
		serverError(w, err)
		return false
	}
	if !allowed {
		writeError(w, http.StatusForbidden, "нет доступа к медицинской карте")
		return false
	}
	return true
}

// GetTeeth возвращает состояние зубов пациента для зубной формулы (зубы без записи считаются здоровыми).
func (h *Handler) GetTeeth(w http.ResponseWriter, r *http.Request) {
	pid, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusBadRequest, "некорректный id пациента")
		return
	}
	if !h.canView(w, r, pid) {
		return
	}
	list, err := collect[toothDTO](r.Context(), h.DB,
		`SELECT tooth_number::int, status FROM tooth_states WHERE patient_id=$1 ORDER BY tooth_number`, pid)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// SetTooth меняет статус зуба пациента (только врач) и проверяет номер по FDI.
func (h *Handler) SetTooth(w http.ResponseWriter, r *http.Request) {
	pid, ok1 := pathID(r, "id")
	n, ok2 := pathID(r, "n")
	if !ok1 || !ok2 || !validTooth(n) {
		writeError(w, http.StatusBadRequest, "некорректный пациент или номер зуба (FDI 11-48)")
		return
	}
	var in struct {
		Status string `json:"status"`
	}
	if !decode(w, r, &in) {
		return
	}
	if !toothStatuses[in.Status] {
		writeError(w, http.StatusBadRequest, "статус: healthy, caries, filling, crown или removed")
		return
	}
	// Проверка принадлежности и запись выполняются одним SQL-выражением.
	tag, err := h.DB.Exec(r.Context(), `INSERT INTO tooth_states (patient_id, tooth_number, status)
		SELECT $1, $2, $3 WHERE EXISTS (
			SELECT 1 FROM appointments a JOIN doctors d ON d.id=a.doctor_id
			WHERE a.patient_id=$1 AND d.user_id=$4 AND a.status='scheduled'
			FOR UPDATE OF a)
		ON CONFLICT (patient_id, tooth_number) DO UPDATE SET status = EXCLUDED.status, updated_at = now()`,
		pid, n, in.Status, auth.User(r).UserID)
	if err != nil {
		serverError(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, http.StatusForbidden, "изменение доступно только врачу с запланированным приёмом пациента")
		return
	}
	writeJSON(w, http.StatusOK, toothDTO{Tooth: n, Status: in.Status})
}

// ToothHistory возвращает историю лечения одного зуба: когда, что сделано и какой врач.
func (h *Handler) ToothHistory(w http.ResponseWriter, r *http.Request) {
	pid, ok1 := pathID(r, "id")
	n, ok2 := pathID(r, "n")
	if !ok1 || !ok2 || !validTooth(n) {
		writeError(w, http.StatusBadRequest, "некорректный пациент или номер зуба (FDI 11-48)")
		return
	}
	if !h.canView(w, r, pid) {
		return
	}
	list, err := collect[historyDTO](r.Context(), h.DB, `
		SELECT a.starts_at, s.name, vs.price_at_time::float8, du.full_name, COALESCE(vr.diagnosis, '')
		FROM visit_services vs
		JOIN visit_records vr ON vr.id = vs.visit_record_id
		JOIN appointments a ON a.id = vr.appointment_id
		JOIN doctors d ON d.id = a.doctor_id
		JOIN users du ON du.id = d.user_id
		JOIN services s ON s.id = vs.service_id
		WHERE a.patient_id = $1 AND vs.tooth_number = $2
		ORDER BY a.starts_at DESC`, pid, n)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}
