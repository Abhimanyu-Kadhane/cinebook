package service

import (
	"context"
	"fmt"
	"math/rand"
	"time"

	"github.com/redis/go-redis/v9"
	redisClient "movie-booking/internal/redis"
	"movie-booking/internal/hall"
	"movie-booking/internal/model"
	"movie-booking/internal/ws"
)

// SeatService handles all seat-related operations.
type SeatService struct {
	rdb *redis.Client
	hub *ws.Hub
}

// New creates a SeatService.
func New(rdb *redis.Client, hub *ws.Hub) *SeatService {
	return &SeatService{rdb: rdb, hub: hub}
}

// GetSeats returns the current state of all seats in a hall.
// This reads from Redis — no in-memory state.
func (s *SeatService) GetSeats(ctx context.Context, hallID string) ([]model.Seat, error) {
	h, ok := hall.GetHall(hallID)
	if !ok {
		return nil, fmt.Errorf("hall not found: %s", hallID)
	}

	seatIDs := hall.GenerateSeatIDs(h)
	seats := make([]model.Seat, 0, len(seatIDs))

	for _, seatID := range seatIDs {
		key := redisClient.SeatKey(hallID, seatID)
		val, err := s.rdb.Get(ctx, key).Result()

		var state model.SeatState
		if err == redis.Nil {
			// Key doesn't exist in Redis = EMPTY seat
			state = model.StateEmpty
		} else if err != nil {
			return nil, fmt.Errorf("redis get error: %w", err)
		} else if val == "BOOKED" {
			state = model.StateBooked
		} else {
			// val is "HOLD:userID" — we expose it as just HOLD to clients
			state = model.StateHold
		}

		seats = append(seats, model.Seat{ID: seatID, State: state})
	}

	return seats, nil
}

// HoldSeat atomically holds a seat using a Lua script.
// Returns true if the hold succeeded, false if the seat was taken.
func (s *SeatService) HoldSeat(ctx context.Context, req model.HoldRequest) (bool, error) {
	h, ok := hall.GetHall(req.HallID)
	if !ok {
		return false, fmt.Errorf("hall not found: %s", req.HallID)
	}
	if !hall.ValidateSeatID(h, req.SeatID) {
		return false, fmt.Errorf("invalid seat: %s", req.SeatID)
	}

	key := redisClient.SeatKey(req.HallID, req.SeatID)
	holdVal := redisClient.HoldValue(req.UserID)

	// Run the Lua script. KEYS and ARGV are the two slices passed to the script.
	result, err := s.rdb.Eval(
		ctx,
		redisClient.LuaHoldSeat,
		[]string{key},                                      // KEYS
		holdVal, fmt.Sprintf("%d", redisClient.HoldTTL),   // ARGV
	).Int()

	if err != nil {
		return false, fmt.Errorf("lua hold error: %w", err)
	}

	if result == 1 {
		// Hold succeeded — broadcast to all clients in this hall.
		s.hub.Broadcast(req.HallID, model.WSMessage{
			Type:   "SEAT_UPDATE",
			HallID: req.HallID,
			SeatID: req.SeatID,
			State:  model.StateHold,
		})
	}

	return result == 1, nil
}

// ConfirmSeat confirms a booking after the user fills the form.
// It atomically transitions HOLD → BOOKED using a Lua script.
// Simulates a fake payment with occasional random failure.
func (s *SeatService) ConfirmSeat(ctx context.Context, req model.ConfirmRequest) (string, error) {
	h, ok := hall.GetHall(req.HallID)
	if !ok {
		return "", fmt.Errorf("hall not found: %s", req.HallID)
	}
	if !hall.ValidateSeatID(h, req.SeatID) {
		return "", fmt.Errorf("invalid seat: %s", req.SeatID)
	}

	// Fake payment simulation: 10% random failure rate.
	// In a real system, you'd call a payment gateway here.
	if rand.Intn(10) == 0 {
		return "", fmt.Errorf("payment failed: try again")
	}

	key := redisClient.SeatKey(req.HallID, req.SeatID)
	holdVal := redisClient.HoldValue(req.UserID)

	result, err := s.rdb.Eval(
		ctx,
		redisClient.LuaConfirmSeat,
		[]string{key},
		holdVal, // ARGV[1]: expected current value
	).Int()

	if err != nil {
		return "", fmt.Errorf("lua confirm error: %w", err)
	}

	if result == 0 {
		// Hold was expired or belonged to someone else.
		return "", fmt.Errorf("hold expired or not yours")
	}

	// Generate a simple booking ID.
	bookingID := fmt.Sprintf("bk-%d", time.Now().UnixNano())

	// Store booking details in Redis as a hash.
	bookingKey := redisClient.BookingKey(bookingID)
	s.rdb.HSet(ctx, bookingKey, map[string]interface{}{
		"name":   req.Name,
		"email":  req.Email,
		"phone":  req.Phone,
		"hallID": req.HallID,
		"seatID": req.SeatID,
		"status": "CONFIRMED",
	})

	// Broadcast the BOOKED state to all clients in the hall.
	s.hub.Broadcast(req.HallID, model.WSMessage{
		Type:   "SEAT_UPDATE",
		HallID: req.HallID,
		SeatID: req.SeatID,
		State:  model.StateBooked,
	})

	return bookingID, nil
}

// ReleaseSeat manually releases a hold (e.g., user clicks "Cancel").
func (s *SeatService) ReleaseSeat(ctx context.Context, req model.ReleaseRequest) (bool, error) {
	key := redisClient.SeatKey(req.HallID, req.SeatID)
	holdVal := redisClient.HoldValue(req.UserID)

	result, err := s.rdb.Eval(
		ctx,
		redisClient.LuaReleaseSeat,
		[]string{key},
		holdVal,
	).Int()

	if err != nil {
		return false, fmt.Errorf("lua release error: %w", err)
	}

	if result == 1 {
		// Broadcast EMPTY so all clients see the seat is free again.
		s.hub.Broadcast(req.HallID, model.WSMessage{
			Type:   "SEAT_UPDATE",
			HallID: req.HallID,
			SeatID: req.SeatID,
			State:  model.StateEmpty,
		})
	}

	return result == 1, nil
}