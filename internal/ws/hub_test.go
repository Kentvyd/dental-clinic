package ws

import (
	"strings"
	"testing"
	"time"
)

// TestBroadcastDelivers проверяет, что подписчик получает отправленное событие.
func TestBroadcastDelivers(t *testing.T) {
	h := NewHub()
	ch := h.Subscribe()
	h.Broadcast(Event{Type: "created", AppointmentID: 5, Message: "Новая запись"})
	select {
	case msg := <-ch:
		if !strings.Contains(string(msg), `"appointment_id":5`) {
			t.Fatalf("неожиданное сообщение: %s", msg)
		}
	case <-time.After(time.Second):
		t.Fatal("событие не доставлено")
	}
}

// TestUnsubscribe проверяет, что после отписки события больше не приходят.
func TestUnsubscribe(t *testing.T) {
	h := NewHub()
	ch := h.Subscribe()
	h.Unsubscribe(ch)
	h.Broadcast(Event{Type: "created"})
	select {
	case <-ch:
		t.Fatal("отписанный подписчик получил событие")
	default:
	}
}

// TestNilHub проверяет, что рассылка через пустой хаб не приводит к панике.
func TestNilHub(t *testing.T) {
	var h *Hub
	h.Broadcast(Event{Type: "created"})
}
