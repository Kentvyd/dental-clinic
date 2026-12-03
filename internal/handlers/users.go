package handlers

import (
	"context"
	"errors"
	"net/http"
	"net/mail"
	"unicode/utf8"
	"strings"
	"time"

	"dental-clinic/internal/auth"

	"github.com/jackc/pgx/v5"
)

type userDTO struct {
	ID        int    `json:"id"`
	Email     string `json:"email"`
	FullName  string `json:"full_name"`
	Role      string `json:"role"`
	PatientID int    `json:"patient_id,omitempty"`
	DoctorID  int    `json:"doctor_id,omitempty"`
}

// userInfo собирает данные пользователя вместе с id пациента или врача.
func (h *Handler) userInfo(ctx context.Context, id int) (userDTO, error) {
	var u userDTO
	err := h.DB.QueryRow(ctx, `
		SELECT u.id, u.email, u.full_name, u.role, COALESCE(p.id, 0), COALESCE(d.id, 0)
		FROM users u
		LEFT JOIN patients p ON p.user_id = u.id
		LEFT JOIN doctors d ON d.user_id = u.id
		WHERE u.id = $1`, id).Scan(&u.ID, &u.Email, &u.FullName, &u.Role, &u.PatientID, &u.DoctorID)
	return u, err
}

// Register регистрирует нового пациента, проверяет данные и сразу выполняет вход.
func (h *Handler) Register(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email     string `json:"email"`
		Password  string `json:"password"`
		FullName  string `json:"full_name"`
		Phone     string `json:"phone"`
		BirthDate string `json:"birth_date"`
		Gender    string `json:"gender"`
	}
	if !decode(w, r, &in) {
		return
	}
	in.Email = strings.ToLower(strings.TrimSpace(in.Email))
	in.FullName = strings.TrimSpace(in.FullName)
	if !validRegistration(in.Email, in.Password, in.FullName, in.Phone) {
		writeError(w, http.StatusBadRequest, "проверьте email, ФИО (до 150 символов), телефон (до 20) и пароль (от 8 символов, до 72 байт)")
		return
	}
	birth, err := time.Parse("2006-01-02", in.BirthDate)
	if err != nil || birth.After(time.Now().UTC().Truncate(24*time.Hour)) || birth.Year() < 1 {
		writeError(w, http.StatusBadRequest, "укажите корректную дату рождения")
		return
	}
	if in.Gender != "M" && in.Gender != "F" {
		writeError(w, http.StatusBadRequest, "укажите пол пациента")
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
		VALUES ($1, $2, $3, $4, 'patient') RETURNING id`, in.Email, hash, in.FullName, in.Phone).Scan(&uid)
	if isUnique(err) {
		writeError(w, http.StatusConflict, "пользователь с таким email уже есть")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	if _, err = tx.Exec(ctx, `INSERT INTO patients (user_id, birth_date, gender) VALUES ($1, $2, $3)`, uid, birth, in.Gender); err != nil {
		serverError(w, err)
		return
	}
	if err = tx.Commit(ctx); err != nil {
		serverError(w, err)
		return
	}
	u, err := h.userInfo(ctx, uid)
	if err != nil {
		serverError(w, err)
		return
	}
	if err = auth.StartSession(w, u.ID, u.Role); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, u)
}

// Login проверяет email и пароль и выдаёт сессию с JWT в cookie.
func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !decode(w, r, &in) {
		return
	}
	var id int
	var hash string
	err := h.DB.QueryRow(r.Context(), `SELECT id, password_hash FROM users WHERE email=$1`,
		strings.ToLower(strings.TrimSpace(in.Email))).Scan(&id, &hash)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !auth.CheckPassword(hash, in.Password)) {
		writeError(w, http.StatusUnauthorized, "неверный email или пароль")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	u, err := h.userInfo(r.Context(), id)
	if err != nil {
		serverError(w, err)
		return
	}
	if err = auth.StartSession(w, u.ID, u.Role); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, u)
}

// Logout завершает сессию, удаляя cookie.
func (h *Handler) Logout(w http.ResponseWriter, r *http.Request) {
	auth.EndSession(w)
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// Me возвращает данные текущего вошедшего пользователя.
func (h *Handler) Me(w http.ResponseWriter, r *http.Request) {
	u, err := h.userInfo(r.Context(), auth.User(r).UserID)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, u)
}

func validRegistration(email, password, name, phone string) bool {
	address, err := mail.ParseAddress(email)
	return err == nil && address.Address == email && strings.Contains(email, "@") &&
		utf8.RuneCountInString(email) <= 255 &&
		utf8.RuneCountInString(password) >= 8 && len(password) <= 72 &&
		name != "" && utf8.RuneCountInString(name) <= 150 && utf8.RuneCountInString(phone) <= 20
}
