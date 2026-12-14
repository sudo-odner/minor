package gateway

import (
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/gorilla/websocket"
)

type Hub struct {
	clients map[string]map[*Client]struct{}
	mu      sync.RWMutex
	log     *zap.Logger
}

func NewHub(log *zap.Logger) *Hub {
	return &Hub{clients: make(map[string]map[*Client]struct{}), log: log}
}

func (h *Hub) Register(userID string, client *Client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.clients[userID] == nil {
		h.clients[userID] = make(map[*Client]struct{})
	}
	h.clients[userID][client] = struct{}{}
}

func (h *Hub) Unregister(userID string, client *Client) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.clients[userID][client]; ok {
		close(client.Send)
		delete(h.clients[userID], client)
	}
	if len(h.clients[userID]) > 0 {
		return false
	}
	delete(h.clients, userID)
	return true
}

func (h *Hub) Broadcast(data []byte) {
	h.BroadcastWhere(data, func(string) bool { return true })
}

func (h *Hub) BroadcastWhere(data []byte, allowed func(string) bool) {
	h.mu.RLock()
	users := make([]string, 0, len(h.clients))
	for userID := range h.clients {
		users = append(users, userID)
	}
	h.mu.RUnlock()

	for _, userID := range users {
		if !allowed(userID) {
			continue
		}
		h.mu.Lock()
		for client := range h.clients[userID] {
			select {
			case client.Send <- data:
			default:
				close(client.Send)
				delete(h.clients[userID], client)
				if client.Conn != nil {
					_ = client.Conn.Close()
				}
			}
		}
		if len(h.clients[userID]) == 0 {
			delete(h.clients, userID)
		}
		h.mu.Unlock()
	}
}

func (h *Hub) CloseAll() {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.log.Info("closing all active websocket connections", zap.Int("count", len(h.clients)))

	for userID, connections := range h.clients {
		for client := range connections {
			close(client.Send)
			if client.Conn != nil {
				_ = client.Conn.WriteControl(websocket.CloseMessage,
					websocket.FormatCloseMessage(websocket.CloseNormalClosure, "Server shutting down"),
					time.Now().Add(time.Second))
				_ = client.Conn.Close()
			}
		}
		delete(h.clients, userID)
	}
}
