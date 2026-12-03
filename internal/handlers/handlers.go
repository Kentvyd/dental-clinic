// Package handlers содержит HTTP-обработчики REST API клиники (по образцу ЛР 8).
package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"

	"dental-clinic/internal/ws"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Handler хранит подключение к базе и хаб событий, общие для всех обработчиков.
type Handler struct {
	DB  *pgxpool.Pool
	Hub *ws.Hub
}

// writeJSON отправляет ответ в формате JSON с нужным статусом.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// writeError — единое место для ответов с ошибкой (централизованная обработка ошибок).
func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// serverError пишет подробности ошибки в лог, а клиенту отдаёт общее сообщение.
func serverError(w http.ResponseWriter, err error) {
	log.Printf("ошибка: %v", err)
	writeError(w, http.StatusInternalServerError, "внутренняя ошибка сервера")
}

// decode читает тело запроса как JSON (не больше 1 МБ) и сообщает клиенту об ошибке формата.
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "некорректный JSON")
		return false
	}
	return true
}

// isUnique проверяет, что ошибка базы — нарушение уникальности (например, занятый слот).
func isUnique(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "23505"
}

// isBookingConflict распознаёт конфликт уникальности или пересечение интервалов.
func isBookingConflict(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && (pe.Code == "23505" || pe.Code == "23P01")
}

// isFK проверяет, что ошибка базы — нарушение внешнего ключа (например, удаление связанной записи).
func isFK(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "23503"
}

// pathID достаёт числовой id из адреса вида /api/.../{name}.
func pathID(r *http.Request, name string) (int, bool) {
	id, err := strconv.Atoi(r.PathValue(name))
	return id, err == nil && id > 0
}

// paging читает параметры пагинации limit и offset (по умолчанию 20 и 0, максимум 100).
func paging(r *http.Request) (limit, offset int) {
	limit, _ = strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ = strconv.Atoi(r.URL.Query().Get("offset"))
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}
	return
}

// validTooth проверяет номер зуба по системе FDI: четверть 1-4 и номер в четверти 1-8.
func validTooth(n int) bool {
	return n/10 >= 1 && n/10 <= 4 && n%10 >= 1 && n%10 <= 8
}

// collect выполняет запрос и собирает строки в срез структур (пустой срез, если строк нет).
func collect[T any](ctx context.Context, db *pgxpool.Pool, sql string, args ...any) ([]T, error) {
	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[T])
	if out == nil {
		out = []T{}
	}
	return out, err
}

// patientID находит id пациента по id пользователя.
func (h *Handler) patientID(ctx context.Context, userID int) (int, error) {
	var id int
	err := h.DB.QueryRow(ctx, `SELECT id FROM patients WHERE user_id=$1`, userID).Scan(&id)
	return id, err
}

// doctorID находит id врача по id пользователя.
func (h *Handler) doctorID(ctx context.Context, userID int) (int, error) {
	var id int
	err := h.DB.QueryRow(ctx, `SELECT id FROM doctors WHERE user_id=$1`, userID).Scan(&id)
	return id, err
}
