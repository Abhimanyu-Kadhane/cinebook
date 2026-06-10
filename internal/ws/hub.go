package ws

import (
	"encoding/json"
	"log"
	"sync"

	"github.com/gorilla/websocket"
	"movie-booking/internal/model"
)

// Client represents a single WebSocket connection.
type Client struct {
	HallID string          // which hall this client is watching
	UserID string          // who this client is
	Conn   *websocket.Conn // the actual WebSocket connection
	Send   chan []byte      // buffered channel of outbound messages
}

// Hub maintains the set of active clients and broadcasts messages to halls.
type Hub struct {
	// halls maps hallID → set of clients in that hall.
	// We use map[*Client]bool as a "set" (Go has no built-in set type).
	halls map[string]map[*Client]bool

	// mu protects the halls map from concurrent reads/writes.
	// The hub's Run() goroutine is the ONLY writer; readers (like Broadcast)
	// also need the lock.
	mu sync.RWMutex

	// register receives clients that want to join a hall.
	register chan *Client

	// unregister receives clients that are leaving.
	unregister chan *Client

	// broadcast receives messages to send to all clients in a specific hall.
	broadcast chan BroadcastMsg
}

// BroadcastMsg pairs a message with its target hall.
type BroadcastMsg struct {
	HallID  string
	Payload []byte
}

// NewHub creates and returns a new Hub.
// Call hub.Run() in a goroutine after this.
func NewHub() *Hub {
	return &Hub{
		halls:      make(map[string]map[*Client]bool),
		register:   make(chan *Client, 16),
		unregister: make(chan *Client, 16),
		broadcast:  make(chan BroadcastMsg, 256),
	}
}

// Run starts the hub's event loop. Call this in a goroutine: go hub.Run()
// This is the ONLY goroutine that mutates hub.halls.
// By funneling all mutations through channels into one goroutine,
// we avoid needing a mutex for the halls map itself.
func (h *Hub) Run() {
	for {
		select {

		case client := <-h.register:
			// A new client connected to a hall.
			h.mu.Lock()
			if h.halls[client.HallID] == nil {
				// First client in this hall — create the inner map.
				h.halls[client.HallID] = make(map[*Client]bool)
			}
			h.halls[client.HallID][client] = true
			h.mu.Unlock()
			log.Printf("client %s joined hall %s", client.UserID, client.HallID)

		case client := <-h.unregister:
			// A client disconnected.
			h.mu.Lock()
			if clients, ok := h.halls[client.HallID]; ok {
				if _, exists := clients[client]; exists {
					delete(clients, client)
					close(client.Send) // signal writePump to exit
				}
				// Clean up empty hall entry
				if len(clients) == 0 {
					delete(h.halls, client.HallID)
				}
			}
			h.mu.Unlock()
			log.Printf("client %s left hall %s", client.UserID, client.HallID)

		case msg := <-h.broadcast:
			// Send msg.Payload to every client in msg.HallID.
			h.mu.RLock()
			clients := h.halls[msg.HallID]
			h.mu.RUnlock()

			for client := range clients {
				select {
				case client.Send <- msg.Payload:
					// Message queued successfully.
				default:
					// Client's send buffer is full — they're too slow.
					// Drop this client to prevent one slow client from
					// blocking the entire broadcast.
					h.unregister <- client
				}
			}
		}
	}
}

// Broadcast sends a WSMessage to all clients in a hall.
// This is safe to call from any goroutine — it just writes to a channel.
func (h *Hub) Broadcast(hallID string, msg model.WSMessage) {
	data, err := json.Marshal(msg)
	if err != nil {
		log.Printf("broadcast marshal error: %v", err)
		return
	}
	h.broadcast <- BroadcastMsg{HallID: hallID, Payload: data}
}

// Register adds a client to the hub.
func (h *Hub) Register(c *Client) {
	h.register <- c
}

// Unregister removes a client from the hub.
func (h *Hub) Unregister(c *Client) {
	h.unregister <- c
}