package handlers

import (
	"context"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"dental-clinic/internal/ws"

	"github.com/gorilla/websocket"
)

var upgrader = websocket.Upgrader{
	// Разрешаем только подключения со страницы того же сайта.
	CheckOrigin: func(r *http.Request) bool {
		o := r.Header.Get("Origin")
		return o == "" || strings.HasSuffix(o, "://"+r.Host)
	},
}

// Events превращает запрос в веб-сокет и пересылает администратору события из хаба.
func (h *Handler) Events(w http.ResponseWriter, r *http.Request) {
	if h.Hub == nil {
		writeError(w, http.StatusServiceUnavailable, "рассылка событий отключена")
		return
	}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	ch := h.Hub.Subscribe()
	defer h.Hub.Unsubscribe(ch)

	closed := make(chan struct{})
	go func() {
		defer close(closed)
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}()
	ping := time.NewTicker(30 * time.Second)
	defer ping.Stop()
	for {
		select {
		case msg := <-ch:
			if conn.WriteMessage(websocket.TextMessage, msg) != nil {
				return
			}
		case <-ping.C:
			if conn.WriteMessage(websocket.PingMessage, nil) != nil {
				return
			}
		case <-closed:
			return
		}
	}
}

type eventDTO struct {
	Type          string    `json:"type"`
	AppointmentID int       `json:"appointment_id"`
	Message       string    `json:"message"`
	At            time.Time `json:"at"`
	Patient       string    `json:"patient"`
	Doctor        string    `json:"doctor"`
	StartsAt      time.Time `json:"starts_at"`
}

// notify сохраняет событие расписания вместе со временем приёма на момент события и рассылает его администраторам.
func (h *Handler) notify(ctx context.Context, typ string, appointmentID int, message string) {
	at := time.Now()
	var patient, doctor string
	var startsAt time.Time
	var startsPtr *time.Time
	err := h.DB.QueryRow(ctx, `SELECT pu.full_name, du.full_name, a.starts_at
		FROM appointments a
		JOIN patients p ON p.id = a.patient_id
		JOIN users pu ON pu.id = p.user_id
		JOIN doctors d ON d.id = a.doctor_id
		JOIN users du ON du.id = d.user_id
		WHERE a.id = $1`, appointmentID).Scan(&patient, &doctor, &startsAt)
	if err != nil {
		log.Printf("не удалось получить данные записи для события: %v", err)
	} else {
		startsPtr = &startsAt
	}
	if _, err := h.DB.Exec(ctx, `INSERT INTO schedule_events (event_type, appointment_id, message, starts_at, created_at)
		VALUES ($1, $2, $3, $4, $5)`, typ, appointmentID, message, startsPtr, at); err != nil {
		log.Printf("не удалось сохранить событие: %v", err)
	}
	h.Hub.Broadcast(ws.Event{Type: typ, AppointmentID: appointmentID, Message: message, At: at,
		Patient: patient, Doctor: doctor, StartsAt: startsAt})
}

// AdminEvents возвращает последние события расписания (параметр limit, по умолчанию 50), новые сверху.
func (h *Handler) AdminEvents(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	list, err := collect[eventDTO](r.Context(), h.DB, `
		SELECT e.event_type, COALESCE(e.appointment_id, 0), e.message, e.created_at,
		       COALESCE(pu.full_name, ''), COALESCE(du.full_name, ''), COALESCE(e.starts_at, a.starts_at, e.created_at)
		FROM schedule_events e
		LEFT JOIN appointments a ON a.id = e.appointment_id
		LEFT JOIN patients p ON p.id = a.patient_id
		LEFT JOIN users pu ON pu.id = p.user_id
		LEFT JOIN doctors d ON d.id = a.doctor_id
		LEFT JOIN users du ON du.id = d.user_id
		ORDER BY e.created_at DESC, e.id DESC LIMIT $1`, limit)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}
