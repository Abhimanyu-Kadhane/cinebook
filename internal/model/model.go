package model

// SeatState represents the three possible states of a seat.
// Using typed constants prevents typos like "hold" vs "HOLD".
type SeatState string

const (
	StateEmpty  SeatState = "EMPTY"
	StateHold   SeatState = "HOLD"
	StateBooked SeatState = "BOOKED"
)

// Seat represents a single seat in a hall.
type Seat struct {
	ID    string    `json:"id"`    // e.g. "A5"
	State SeatState `json:"state"` // EMPTY, HOLD, or BOOKED
}

// Hall represents a movie hall and its seat grid.
type Hall struct {
	ID    string `json:"id"`    // e.g. "hall-1"
	Name  string `json:"name"`  // e.g. "Rajkamal Hall"
	Rows  int    `json:"rows"`  // number of rows
	Cols  int    `json:"cols"`  // seats per row
}

// HoldRequest is the JSON body for POST /api/seats/hold
type HoldRequest struct {
	HallID string `json:"hallID"`
	SeatID string `json:"seatID"`
	UserID string `json:"userID"`
}

// ConfirmRequest is the JSON body for POST /api/seats/confirm
type ConfirmRequest struct {
	HallID string `json:"hallID"`
	SeatID string `json:"seatID"`
	UserID string `json:"userID"`
	Name   string `json:"name"`
	Email  string `json:"email"`
	Phone  string `json:"phone"`
}

// ReleaseRequest is the JSON body for POST /api/seats/release
type ReleaseRequest struct {
	HallID string `json:"hallID"`
	SeatID string `json:"seatID"`
	UserID string `json:"userID"`
}

// WSMessage is the shape of every WebSocket message (both directions).
type WSMessage struct {
	Type   string    `json:"type"`             // SEAT_UPDATE, HALL_STATE, ERROR
	HallID string    `json:"hallID,omitempty"` // which hall this is about
	SeatID string    `json:"seatID,omitempty"` // which seat (for SEAT_UPDATE)
	State  SeatState `json:"state,omitempty"`  // new state (for SEAT_UPDATE)
	Seats  []Seat    `json:"seats,omitempty"`  // full snapshot (for HALL_STATE)
	Error  string    `json:"error,omitempty"`  // message (for ERROR)
}

// Booking represents a confirmed booking stored in Redis.
type Booking struct {
	ID     string `json:"id"`
	HallID string `json:"hallID"`
	SeatID string `json:"seatID"`
	Name   string `json:"name"`
	Email  string `json:"email"`
	Phone  string `json:"phone"`
	Status string `json:"status"` // "CONFIRMED"
}

// APIResponse is the standard JSON response shape for all HTTP endpoints.
type APIResponse struct {
	OK        bool   `json:"ok"`
	Error     string `json:"error,omitempty"`
	BookingID string `json:"bookingID,omitempty"`
	ExpiresIn int    `json:"expiresIn,omitempty"`
}