package handlers

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"dental-clinic/internal/auth"
)

type adminApptDTO struct {
	ID       int       `json:"id"`
	Patient  string    `json:"patient"`
	Doctor   string    `json:"doctor"`
	StartsAt time.Time `json:"starts_at"`
	Status   string    `json:"status"`
}

type scheduleDay struct {
	Weekday int    `json:"weekday"`
	Start   string `json:"start"`
	End     string `json:"end"`
}

type serviceInput struct {
	Name             string  `json:"name"`
	Price            float64 `json:"price"`
	DurationMin      int     `json:"duration_min"`
	SpecializationID *int    `json:"specialization_id"`
}

// valid проверяет данные услуги из формы администратора.
func (s serviceInput) valid() bool {
	return strings.TrimSpace(s.Name) != "" && s.Price >= 0 && s.DurationMin > 0
}

// validateDays проверяет график: дни недели 1-7 без повторов и время ЧЧ:ММ, где конец позже начала.
func validateDays(days []scheduleDay) error {
	seen := map[int]bool{}
	for _, d := range days {
		if d.Weekday < 1 || d.Weekday > 7 {
			return errors.New("день недели должен быть от 1 до 7")
		}
		if seen[d.Weekday] {
			return errors.New("день недели указан дважды")
		}
		seen[d.Weekday] = true
		s, err1 := time.Parse("15:04", d.Start)
		e, err2 := time.Parse("15:04", d.End)
		if err1 != nil || err2 != nil {
			return errors.New("время должно быть в формате ЧЧ:ММ")
		}
		if !e.After(s) {
			return errors.New("конец рабочего дня должен быть позже начала")
		}
	}
	return nil
}

// AdminAppointments возвращает все записи клиники на выбранную дату для живого расписания.
func (h *Handler) AdminAppointments(w http.ResponseWriter, r *http.Request) {
	dateStr := r.URL.Query().Get("date")
	if dateStr == "" {
		dateStr = time.Now().Format("2006-01-02")
	}
	day, err := time.ParseInLocation("2006-01-02", dateStr, time.Local)
	if err != nil {
		writeError(w, http.StatusBadRequest, "дата должна быть в формате ГГГГ-ММ-ДД")
		return
	}
	list, err := collect[adminApptDTO](r.Context(), h.DB, `
		SELECT a.id, pu.full_name, du.full_name, a.starts_at, a.status
		FROM appointments a
		JOIN patients p ON p.id = a.patient_id
		JOIN users pu ON pu.id = p.user_id
		JOIN doctors d ON d.id = a.doctor_id
		JOIN users du ON du.id = d.user_id
		WHERE a.starts_at >= $1 AND a.starts_at < $2
		ORDER BY a.starts_at, du.full_name`, day, day.AddDate(0, 0, 1))
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// AdminCreateDoctor создаёт учётную запись врача и его профиль в одной транзакции.
func (h *Handler) AdminCreateDoctor(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email            string `json:"email"`
		Password         string `json:"password"`
		FullName         string `json:"full_name"`
		Phone            string `json:"phone"`
		SpecializationID int    `json:"specialization_id"`
		Experience       int    `json:"experience"`
		Bio              string `json:"bio"`
	}
	if !decode(w, r, &in) {
		return
	}
	in.Email = strings.ToLower(strings.TrimSpace(in.Email))
	in.FullName = strings.TrimSpace(in.FullName)
	if !strings.Contains(in.Email, "@") || len(in.Password) < 6 || in.FullName == "" ||
		in.SpecializationID <= 0 || in.Experience < 0 {
		writeError(w, http.StatusBadRequest, "укажите ФИО, email, пароль от 6 символов, специализацию и стаж")
		return
	}
	hash, err := auth.HashPassword(in.Password)
	if err != nil {
		serverError(w, err)
		return
	}
	ctx := r.Context()
	tx, err := h.DB.Begin(ctx)
	if err != nil {
		serverError(w, err)
		return
	}
	defer tx.Rollback(ctx)
	var uid int
	err = tx.QueryRow(ctx, `INSERT INTO users (email, password_hash, full_name, phone, role)
		VALUES ($1, $2, $3, $4, 'doctor') RETURNING id`, in.Email, hash, in.FullName, in.Phone).Scan(&uid)
	if isUnique(err) {
		writeError(w, http.StatusConflict, "пользователь с таким email уже есть")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	var id int
	err = tx.QueryRow(ctx, `INSERT INTO doctors (user_id, specialization_id, experience_years, bio)
		VALUES ($1, $2, $3, $4) RETURNING id`, uid, in.SpecializationID, in.Experience, in.Bio).Scan(&id)
	if isFK(err) {
		writeError(w, http.StatusBadRequest, "такой специализации нет")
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
	writeJSON(w, http.StatusCreated, map[string]int{"id": id})
}

// AdminUpdateDoctor меняет специализацию, стаж и описание врача.
func (h *Handler) AdminUpdateDoctor(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusBadRequest, "некорректный id врача")
		return
	}
	var in struct {
		SpecializationID int    `json:"specialization_id"`
		Experience       int    `json:"experience"`
		Bio              string `json:"bio"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.SpecializationID <= 0 || in.Experience < 0 {
		writeError(w, http.StatusBadRequest, "укажите специализацию и стаж")
		return
	}
	tag, err := h.DB.Exec(r.Context(), `UPDATE doctors SET specialization_id=$2, experience_years=$3, bio=$4
		WHERE id=$1`, id, in.SpecializationID, in.Experience, in.Bio)
	if isFK(err) {
		writeError(w, http.StatusBadRequest, "такой специализации нет")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, http.StatusNotFound, "врач не найден")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "updated"})
}

// AdminDeleteDoctor удаляет врача; если у него есть записи, база не даст это сделать.
func (h *Handler) AdminDeleteDoctor(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusBadRequest, "некорректный id врача")
		return
	}
	tag, err := h.DB.Exec(r.Context(),
		`DELETE FROM users WHERE id = (SELECT user_id FROM doctors WHERE id = $1)`, id)
	if isFK(err) {
		writeError(w, http.StatusConflict, "у врача есть записи на приём, удалить его нельзя")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, http.StatusNotFound, "врач не найден")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// AdminGetSchedule возвращает рабочие дни и часы врача.
func (h *Handler) AdminGetSchedule(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusBadRequest, "некорректный id врача")
		return
	}
	list, err := collect[scheduleDay](r.Context(), h.DB, `
		SELECT weekday::int, to_char(start_time, 'HH24:MI'), to_char(end_time, 'HH24:MI')
		FROM doctor_schedules WHERE doctor_id = $1 ORDER BY weekday`, id)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// AdminSetSchedule полностью заменяет график врача новым набором рабочих дней.
func (h *Handler) AdminSetSchedule(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusBadRequest, "некорректный id врача")
		return
	}
	var in struct {
		Days []scheduleDay `json:"days"`
	}
	if !decode(w, r, &in) {
		return
	}
	if err := validateDays(in.Days); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx := r.Context()
	tx, err := h.DB.Begin(ctx)
	if err != nil {
		serverError(w, err)
		return
	}
	defer tx.Rollback(ctx)
	if !lockDoctor(w, ctx, tx, id) {
		return
	}
	if _, err = tx.Exec(ctx, `DELETE FROM doctor_schedules WHERE doctor_id=$1`, id); err != nil {
		serverError(w, err)
		return
	}
	for _, d := range in.Days {
		_, err = tx.Exec(ctx, `INSERT INTO doctor_schedules (doctor_id, weekday, start_time, end_time)
			VALUES ($1, $2, $3::text::time, $4::text::time)`, id, d.Weekday, d.Start, d.End)
		if isFK(err) {
			writeError(w, http.StatusNotFound, "врач не найден")
			return
		}
		if err != nil {
			serverError(w, err)
			return
		}
	}
	var conflict bool
	err = tx.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM appointments a
		WHERE a.doctor_id=$1 AND a.status='scheduled' AND a.ends_at > now()
		AND NOT EXISTS (
			SELECT 1 FROM doctor_schedules s WHERE s.doctor_id=a.doctor_id
			AND s.weekday=EXTRACT(ISODOW FROM a.starts_at AT TIME ZONE 'Europe/Samara')
			AND (a.starts_at AT TIME ZONE 'Europe/Samara')::date=(a.ends_at AT TIME ZONE 'Europe/Samara')::date
			AND s.start_time <= (a.starts_at AT TIME ZONE 'Europe/Samara')::time
			AND s.end_time >= (a.ends_at AT TIME ZONE 'Europe/Samara')::time
		))`, id).Scan(&conflict)
	if err != nil {
		serverError(w, err)
		return
	}
	if conflict {
		writeError(w, http.StatusConflict, "новый график конфликтует с существующими записями")
		return
	}
	if err = tx.Commit(ctx); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "saved"})
}

// AdminCreateService добавляет услугу в прайс.
func (h *Handler) AdminCreateService(w http.ResponseWriter, r *http.Request) {
	var in serviceInput
	if !decode(w, r, &in) {
		return
	}
	if !in.valid() {
		writeError(w, http.StatusBadRequest, "укажите название, цену не меньше 0 и длительность больше 0")
		return
	}
	var id int
	err := h.DB.QueryRow(r.Context(), `INSERT INTO services (name, price, duration_min, specialization_id)
		VALUES ($1, $2::float8::numeric, $3::int, $4::int) RETURNING id`,
		strings.TrimSpace(in.Name), in.Price, in.DurationMin, in.SpecializationID).Scan(&id)
	if isFK(err) {
		writeError(w, http.StatusBadRequest, "такой специализации нет")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]int{"id": id})
}

// AdminUpdateService меняет название, цену и длительность услуги.
func (h *Handler) AdminUpdateService(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusBadRequest, "некорректный id услуги")
		return
	}
	var in serviceInput
	if !decode(w, r, &in) {
		return
	}
	if !in.valid() {
		writeError(w, http.StatusBadRequest, "укажите название, цену не меньше 0 и длительность больше 0")
		return
	}
	tag, err := h.DB.Exec(r.Context(), `UPDATE services SET name=$2, price=$3::float8::numeric,
		duration_min=$4::int, specialization_id=$5::int WHERE id=$1`,
		id, strings.TrimSpace(in.Name), in.Price, in.DurationMin, in.SpecializationID)
	if isFK(err) {
		writeError(w, http.StatusBadRequest, "такой специализации нет")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, http.StatusNotFound, "услуга не найдена")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "updated"})
}

// AdminDeleteService удаляет услугу; если она уже использована в приёмах, удаление запрещено.
func (h *Handler) AdminDeleteService(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusBadRequest, "некорректный id услуги")
		return
	}
	tag, err := h.DB.Exec(r.Context(), `DELETE FROM services WHERE id=$1`, id)
	if isFK(err) {
		writeError(w, http.StatusConflict, "услуга использована в приёмах, удалить её нельзя")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, http.StatusNotFound, "услуга не найдена")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}
