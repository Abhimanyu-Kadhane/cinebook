package handler

import (
	"encoding/json"
	"net/http"

	"github.com/gorilla/websocket"
	"movie-booking/internal/hall"
	"movie-booking/internal/model"
	"movie-booking/internal/service"
	"movie-booking/internal/ws"
)

// upgrader converts an HTTP connection to a WebSocket connection.
// CheckOrigin: we allow all origins for development simplicity.
// In production, validate the Origin header here.
var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	CheckOrigin: func(r *http.Request) bool {
		return true // allow all in dev
	},
}

// Handlers groups all HTTP handlers with their dependencies.
type Handlers struct {
	seatSvc *service.SeatService
	hub     *ws.Hub
}

// New creates a Handlers instance.
func New(seatSvc *service.SeatService, hub *ws.Hub) *Handlers {
	return &Handlers{seatSvc: seatSvc, hub: hub}
}

// writeJSON is a helper to write a JSON response with a given status code.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// ListHalls handles GET /api/halls
func (h *Handlers) ListHalls(w http.ResponseWriter, r *http.Request) {
	halls := hall.ListHalls()
	writeJSON(w, http.StatusOK, halls)
}

// GetSeats handles GET /api/halls/{hallID}/seats
// It returns the current state of every seat in the hall.
func (h *Handlers) GetSeats(w http.ResponseWriter, r *http.Request) {
	hallID := r.PathValue("hallID") // Go 1.22 built-in path params
	seats, err := h.seatSvc.GetSeats(r.Context(), hallID)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, model.APIResponse{
			OK: false, Error: err.Error(),
		})
		return
	}
	writeJSON(w, http.StatusOK, seats)
}

// HoldSeat handles POST /api/seats/hold
func (h *Handlers) HoldSeat(w http.ResponseWriter, r *http.Request) {
	var req model.HoldRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, model.APIResponse{
			OK: false, Error: "invalid request body",
		})
		return
	}

	ok, err := h.seatSvc.HoldSeat(r.Context(), req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, model.APIResponse{
			OK: false, Error: err.Error(),
		})
		return
	}
	if !ok {
		writeJSON(w, http.StatusConflict, model.APIResponse{
			OK: false, Error: "seat already held or booked",
		})
		return
	}
	writeJSON(w, http.StatusOK, model.APIResponse{
		OK: true, ExpiresIn: 60,
	})
}

// ConfirmSeat handles POST /api/seats/confirm
func (h *Handlers) ConfirmSeat(w http.ResponseWriter, r *http.Request) {
	var req model.ConfirmRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, model.APIResponse{
			OK: false, Error: "invalid request body",
		})
		return
	}

	bookingID, err := h.seatSvc.ConfirmSeat(r.Context(), req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, model.APIResponse{
			OK: false, Error: err.Error(),
		})
		return
	}
	writeJSON(w, http.StatusOK, model.APIResponse{
		OK: true, BookingID: bookingID,
	})
}

// ReleaseSeat handles POST /api/seats/release
func (h *Handlers) ReleaseSeat(w http.ResponseWriter, r *http.Request) {
	var req model.ReleaseRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, model.APIResponse{
			OK: false, Error: "invalid request body",
		})
		return
	}

	ok, err := h.seatSvc.ReleaseSeat(r.Context(), req)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, model.APIResponse{
			OK: false, Error: err.Error(),
		})
		return
	}
	writeJSON(w, http.StatusOK, model.APIResponse{OK: ok})
}

// ServeWS handles GET /ws — upgrades HTTP to WebSocket.
func (h *Handlers) ServeWS(w http.ResponseWriter, r *http.Request) {
	hallID := r.URL.Query().Get("hallID")
	userID := r.URL.Query().Get("userID")

	if hallID == "" || userID == "" {
		http.Error(w, "hallID and userID required", http.StatusBadRequest)
		return
	}

	// Upgrade the HTTP connection to WebSocket.
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		// Upgrade writes an error response internally; we just log.
		return
	}

	// Create the client and register it with the hub.
	client := &ws.Client{
		HallID: hallID,
		UserID: userID,
		Conn:   conn,
		Send:   make(chan []byte, 256),
	}
	h.hub.Register(client)

	// Send a full snapshot of the hall's current seat state immediately.
	// This ensures the new client sees the current state, not a blank board.
	seats, err := h.seatSvc.GetSeats(r.Context(), hallID)
	if err == nil {
		data, _ := json.Marshal(model.WSMessage{
			Type:   "HALL_STATE",
			HallID: hallID,
			Seats:  seats,
		})
		client.Send <- data
	}

	// Launch the read and write goroutines for this connection.
	// go writePump first, then readPump (readPump blocks; writePump needs to run).
	go client.WritePump()
	go client.ReadPump(h.hub)
}