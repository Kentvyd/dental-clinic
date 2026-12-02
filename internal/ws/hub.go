// Package ws рассылает события об изменении расписания подключённым администраторам (по мотивам ЛР 7).
package ws

import (
	"encoding/json"
	"sync"
	"time"
)

// Event — сообщение о событии в расписании, которое получают все подписчики.
type Event struct {
	Type          string `json:"type"`
	AppointmentID int    `json:"appointment_id,omitempty"`
	Message       string    `json:"message"`
	At            time.Time `json:"at"`
	Patient       string    `json:"patient"`
	Doctor        string    `json:"doctor"`
	StartsAt      time.Time `json:"starts_at"`
}

// Hub хранит подписчиков и рассылает им события.
type Hub struct {
	mu   sync.Mutex
	subs map[chan []byte]struct{}
}

// NewHub создаёт пустой хаб без подписчиков.
func NewHub() *Hub { return &Hub{subs: map[chan []byte]struct{}{}} }

// Subscribe регистрирует нового подписчика и возвращает канал, из которого он читает события.
func (h *Hub) Subscribe() chan []byte {
	ch := make(chan []byte, 16)
	h.mu.Lock()
	h.subs[ch] = struct{}{}
	h.mu.Unlock()
	return ch
}

// Unsubscribe удаляет подписчика, чтобы ему больше не отправлялись события.
func (h *Hub) Unsubscribe(ch chan []byte) {
	h.mu.Lock()
	delete(h.subs, ch)
	h.mu.Unlock()
}

// Broadcast отправляет событие всем подписчикам; медленный подписчик не задерживает остальных.
func (h *Hub) Broadcast(e Event) {
	if h == nil {
		return
	}
	data, err := json.Marshal(e)
	if err != nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		select {
		case ch <- data:
		default:
		}
	}
}
