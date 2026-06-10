package redisClient

import (
	"context"
	"fmt"

	"github.com/redis/go-redis/v9"
)

// HoldTTL is how many seconds a HOLD lasts before auto-expiring.
const HoldTTL = 60

// These are our Redis key patterns. Using functions ensures consistency.
func SeatKey(hallID, seatID string) string {
	return fmt.Sprintf("seat:%s:%s", hallID, seatID)
}

func BookingKey(bookingID string) string {
	return fmt.Sprintf("booking:%s", bookingID)
}

// HoldValue creates the value stored when a seat is held.
// We embed userID so we can verify ownership during confirmation.
func HoldValue(userID string) string {
	return fmt.Sprintf("HOLD:%s", userID)
}

// --- Lua Scripts ---
// These are stored as Go string constants.
// go-redis will cache them on the Redis server via EVALSHA after first run.

// LuaHoldSeat atomically holds a seat if and only if it is EMPTY.
// Returns 1 on success, 0 if the seat was already taken.
const LuaHoldSeat = `
local current = redis.call('GET', KEYS[1])
if current ~= false then
    return 0
end
redis.call('SET', KEYS[1], ARGV[1])
redis.call('EXPIRE', KEYS[1], tonumber(ARGV[2]))
return 1
`

// LuaConfirmSeat atomically transitions a seat from HOLD (owned by this user)
// to BOOKED. Returns 1 on success, 0 if hold is missing or belongs to someone else.
const LuaConfirmSeat = `
local current = redis.call('GET', KEYS[1])
if current ~= ARGV[1] then
    return 0
end
redis.call('SET', KEYS[1], 'BOOKED')
return 1
`

// LuaReleaseSeat atomically releases a hold, but ONLY if it belongs to this user.
// Returns 1 on success, 0 if the hold doesn't match.
const LuaReleaseSeat = `
local current = redis.call('GET', KEYS[1])
if current ~= ARGV[1] then
    return 0
end
redis.call('DEL', KEYS[1])
return 1
`

// Client wraps the go-redis client.
// We use a struct so we can add methods later if needed.
type Client struct {
	rdb *redis.Client
}

// New creates a new Redis client and verifies the connection with PING.
func New(addr string) (*Client, error) {
	rdb := redis.NewClient(&redis.Options{
		Addr: addr, // e.g. "localhost:6379"
	})

	// PING verifies the connection is alive.
	if err := rdb.Ping(context.Background()).Err(); err != nil {
		return nil, fmt.Errorf("redis connect failed: %w", err)
	}

	return &Client{rdb: rdb}, nil
}

// RDB exposes the underlying go-redis client for direct use in service layer.
// We keep this simple rather than wrapping every Redis method.
func (c *Client) RDB() *redis.Client {
	return c.rdb
}