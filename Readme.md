# CineBook — Concurrent Movie Seat Booking Platform

> A backend-focused, intermediate-level Go project demonstrating **real-time seat reservation** with strong concurrency guarantees using WebSockets, Redis atomic Lua scripts, and TTL-based auto-expiry.

---

## Table of Contents

1. [Project Overview](#1-project-overview)
2. [Architecture](#2-architecture)
3. [Tech Stack](#3-tech-stack)
4. [Prerequisites](#4-prerequisites)
5. [Getting Started](#5-getting-started)
6. [Project Structure](#6-project-structure)
7. [Redis Data Model](#7-redis-data-model)
8. [API Reference](#8-api-reference)
9. [WebSocket Protocol](#9-websocket-protocol)
10. [Concurrency Model](#10-concurrency-model)
11. [Lua Scripts](#11-lua-scripts)
12. [End-to-End Flow](#12-end-to-end-flow)
13. [Testing Concurrency](#13-testing-concurrency)
14. [Common Bugs & Pitfalls](#14-common-bugs--pitfalls)
15. [Interview Talking Points](#15-interview-talking-points)

---

## 1. Project Overview

CineBook is a real-time movie seat booking system built in Go. It solves the classic **double-booking race condition**: two users clicking the same seat simultaneously must result in exactly one success.

### Functional Requirements

| Feature | Implementation |
|---|---|
| Multiple halls | `hall-1`, `hall-2`, `hall-3` with configurable grids |
| Seat states | `EMPTY → HOLD (60s TTL) → BOOKED` |
| Real-time sync | WebSocket broadcast on every state change |
| Hold expiry | Redis `EXPIRE` — no cron jobs, no polling |
| Booking form | Name + email + phone, confirmed with fake payment |
| Atomic transitions | Redis Lua scripts (TOCTOU-safe) |

### Non-Goals

- Payment gateway integration
- User authentication / sessions
- Database persistence (Redis is the source of truth)
- Production TLS / deployment config

---

## 2. Architecture

```
┌─────────────────────────────────────────────────────────┐
│                        Browser                           │
│  ┌──────────────┐     ┌────────────────────────────────┐│
│  │  HTTP (REST) │     │     WebSocket (ws://)           ││
│  │  hold/confirm│     │  HALL_STATE, SEAT_UPDATE push   ││
│  └──────┬───────┘     └──────────────┬─────────────────┘│
└─────────┼────────────────────────────┼──────────────────┘
          │                            │
┌─────────▼────────────────────────────▼──────────────────┐
│                     Go HTTP Server (net/http)             │
│                                                           │
│  ┌──────────────────┐    ┌──────────────────────────────┐│
│  │  HTTP Handlers   │    │       WebSocket Hub           ││
│  │  handler/        │    │       ws/hub.go               ││
│  └────────┬─────────┘    └──────────────┬───────────────┘│
│           │                             │                 │
│  ┌────────▼─────────────────────────────▼───────────────┐│
│  │               Service Layer (service/)                 ││
│  │   HoldSeat / ConfirmSeat / ReleaseSeat / GetSeats     ││
│  └────────────────────────┬──────────────────────────────┘│
└───────────────────────────┼─────────────────────────────┘
                            │
┌───────────────────────────▼─────────────────────────────┐
│                         Redis                             │
│   seat:hall-1:A5  →  "HOLD:user-xyz"  (TTL: 60s)        │
│   seat:hall-1:B3  →  "BOOKED"                            │
│   booking:bk-123  →  {name, email, phone, hallID, …}     │
└──────────────────────────────────────────────────────────┘
```

### Key Design Decisions

**Why Redis, not a Go `sync.Map`?**
A Go map lives in one process. Run two backend instances and they have separate maps — neither knows about the other's holds. Redis is a single external process shared by all backend instances, making it the genuine source of truth.

**Why Lua scripts, not GET + SET?**
Between a `GET` (check if empty) and a `SET` (claim it), another goroutine can sneak in. Lua scripts execute atomically inside Redis — no other command runs between lines. This is our primary correctness guarantee.

**Why WebSockets, not polling?**
HTTP polling introduces latency (users see stale state for up to `N` seconds) and wastes bandwidth. WebSockets give the server a persistent channel to *push* updates the instant a seat changes.

---

## 3. Tech Stack

| Layer | Technology | Why |
|---|---|---|
| Language | Go 1.22 | Native concurrency, fast HTTP, stdlib-first |
| WebSockets | `gorilla/websocket` | Battle-tested, RFC 6455 compliant |
| Cache / State | Redis 7 | Atomic Lua, TTL, single source of truth |
| Redis client | `go-redis/v9` | Context-aware, EVALSHA caching |
| Frontend | Vanilla JS + CSS | Zero dependencies — focus is backend |

---

## 4. Prerequisites

| Tool | Version | Install |
|---|---|---|
| Go | ≥ 1.22 | https://go.dev/dl |
| Redis | ≥ 6.0 | See below |
| Git | any | https://git-scm.com |

### Install Redis

**Ubuntu / Debian / WSL**
```bash
sudo apt update && sudo apt install redis-server
sudo service redis-server start
redis-cli ping   # → PONG
```

**macOS (Homebrew)**
```bash
brew install redis
brew services start redis
redis-cli ping   # → PONG
```

**Windows (native)**
Use Redis via WSL2 (recommended) or Docker:
```bash
docker run -d -p 6379:6379 redis:7-alpine
redis-cli ping   # → PONG
```

---

## 5. Getting Started

```bash
# 1. Clone the repository
git clone https://github.com/<your-username>/cinebook.git
cd cinebook

# 2. Install Go dependencies
go mod download

# 3. Start Redis (if not already running)
redis-server --daemonize yes

# 4. Run the server
go run ./cmd/server/

# 5. Open in browser
open http://localhost:8080
```

You should see:
```
Redis connected
Server listening on http://localhost:8080
```

### Verify everything works

```bash
# Check Redis is holding state
redis-cli GET seat:hall-1:A1      # → nil (empty)
redis-cli KEYS "seat:*"           # → all held/booked seats

# Test the REST API directly
curl -s http://localhost:8080/api/halls | jq .

curl -s -X POST http://localhost:8080/api/seats/hold \
  -H "Content-Type: application/json" \
  -d '{"hallID":"hall-1","seatID":"A1","userID":"test-user"}' | jq .

redis-cli GET seat:hall-1:A1      # → "HOLD:test-user"
redis-cli TTL seat:hall-1:A1      # → 57 (counting down)
```

---

## 6. Project Structure

```
cinebook/
├── cmd/
│   └── server/
│       └── main.go           # Entry point — wires all deps together
├── internal/
│   ├── model/
│   │   └── model.go          # Shared data types: Seat, Hall, WSMessage, etc.
│   ├── redis/
│   │   └── client.go         # Redis client + Lua script constants
│   ├── hall/
│   │   └── hall.go           # Hall config, seat ID generation, validation
│   ├── ws/
│   │   ├── hub.go            # WebSocket hub: manages all connections by hall
│   │   └── conn.go           # Per-connection read/write pump goroutines
│   ├── service/
│   │   └── seat.go           # Business logic: HoldSeat, ConfirmSeat, etc.
│   └── handler/
│       └── handler.go        # HTTP handler functions
├── web/
│   ├── index.html            # Single-page UI
│   ├── style.css             # Cinema-themed dark stylesheet
│   └── app.js                # WebSocket client + REST calls
├── go.mod
├── go.sum
└── README.md
```

### Package dependency graph

```
main.go
 ├── handler  → service → redis/client
 │              service → ws/hub
 │              service → hall
 ├── ws/hub   (standalone, no domain deps)
 └── model    (imported by all — no imports from project)
```

`model` is the shared vocabulary. Nothing in it imports any other internal package, preventing circular dependencies.

---

## 7. Redis Data Model

### Key Patterns

| Key | Type | Value | TTL |
|---|---|---|---|
| `seat:{hallID}:{seatID}` | String | `"EMPTY"` (key absent) / `"HOLD:{userID}"` / `"BOOKED"` | 60s for HOLD; none for BOOKED |
| `booking:{bookingID}` | Hash | `name`, `email`, `phone`, `hallID`, `seatID`, `status` | None |

### Seat State Machine

```
    ┌──────────────────────────────────────────┐
    │                                          │
    ▼                                          │
  EMPTY  ──── LuaHoldSeat ────►  HOLD:userID  │ (TTL 60s)
    ▲                                │         │
    │         LuaReleaseSeat ────────┘         │
    │         or TTL expires                   │
    │                                          │
    └──────────────── LuaConfirmSeat ──────► BOOKED
                          (irreversible)
```

**EMPTY** is represented by key *absence* — if `GET seat:hall-1:A5` returns `nil`, the seat is free. This means Redis TTL expiry automatically "resets" a seat: no cleanup code needed.

### Embedding userID in HOLD value

The value `"HOLD:user-xyz"` lets us enforce ownership:
- `ConfirmSeat` checks the current value equals `"HOLD:{their userID}"` before writing `"BOOKED"`
- `ReleaseSeat` checks ownership before deleting
- No user can confirm or release someone else's hold

---

## 8. API Reference

### Base URL
```
http://localhost:8080
```

### Endpoints

#### `GET /api/halls`
Returns all halls.

**Response**
```json
[
  { "id": "hall-1", "name": "Rajkamal Hall", "rows": 5, "cols": 8 },
  { "id": "hall-2", "name": "Galaxy Hall",   "rows": 6, "cols": 10 },
  { "id": "hall-3", "name": "Inox Hall",     "rows": 4, "cols": 6 }
]
```

---

#### `GET /api/halls/{hallID}/seats`
Returns current state of every seat in a hall.

**Response**
```json
[
  { "id": "A1", "state": "EMPTY" },
  { "id": "A2", "state": "HOLD"  },
  { "id": "A3", "state": "BOOKED" }
]
```
States: `EMPTY` | `HOLD` | `BOOKED`

---

#### `POST /api/seats/hold`
Atomically holds a seat. Only succeeds if seat is currently `EMPTY`.

**Request**
```json
{ "hallID": "hall-1", "seatID": "A5", "userID": "user-abc" }
```

**Success** `200`
```json
{ "ok": true, "expiresIn": 60 }
```

**Failure** `409`
```json
{ "ok": false, "error": "seat already held or booked" }
```

---

#### `POST /api/seats/confirm`
Confirms a booking. Requires active HOLD belonging to this user.

**Request**
```json
{
  "hallID": "hall-1",
  "seatID": "A5",
  "userID": "user-abc",
  "name":  "Kabhimanyu Sharma",
  "email": "k@example.com",
  "phone": "+91 98765 43210"
}
```

**Success** `200`
```json
{ "ok": true, "bookingID": "bk-1718123456789" }
```

**Failure** `400`
```json
{ "ok": false, "error": "hold expired or not yours" }
```
```json
{ "ok": false, "error": "payment failed: try again" }
```

---

#### `POST /api/seats/release`
Manually releases a hold. Only works on your own hold.

**Request**
```json
{ "hallID": "hall-1", "seatID": "A5", "userID": "user-abc" }
```

**Response** `200`
```json
{ "ok": true }
```

---

#### `GET /ws?hallID={hallID}&userID={userID}`
Upgrades to WebSocket. See [WebSocket Protocol](#9-websocket-protocol).

---

## 9. WebSocket Protocol

### Connection

```
ws://localhost:8080/ws?hallID=hall-1&userID=user-abc
```

On connect, the server immediately sends a `HALL_STATE` message with all seats.

### Message Types

#### Server → Client: `HALL_STATE`
Sent once on connection. Full snapshot of all seats.
```json
{
  "type":   "HALL_STATE",
  "hallID": "hall-1",
  "seats":  [
    { "id": "A1", "state": "EMPTY" },
    { "id": "A2", "state": "HOLD"  }
  ]
}
```

#### Server → Client: `SEAT_UPDATE`
Sent whenever any seat changes state. Updates just that one seat.
```json
{
  "type":   "SEAT_UPDATE",
  "hallID": "hall-1",
  "seatID": "A5",
  "state":  "HOLD"
}
```

#### Server → Client: `ERROR`
Sent when something goes wrong server-side.
```json
{
  "type":  "ERROR",
  "error": "internal error"
}
```

### Ping / Pong
The server sends a WebSocket `Ping` frame every ~54 seconds. The browser automatically responds with `Pong`. If no Pong is received within 60 seconds, the server closes and unregisters the connection.

---

## 10. Concurrency Model

### The Hub Pattern

```
                    ┌──────────────────────────────┐
Goroutine A ──────►│                              │
Goroutine B ──────►│   hub.Run() — single loop    │
Goroutine C ──────►│   reads: register /          │
                    │   unregister / broadcast     │
                    │   channels                   │
                    └──────────────────────────────┘
```

All mutation of `hub.halls` (the map of hallID → connections) happens inside a single goroutine (`hub.Run()`). Other goroutines communicate with it only via channels. This serializes writes without explicit locking on the map.

An `RWMutex` is still used for reads (broadcasting reads the client list), allowing multiple simultaneous broadcasts.

### Per-Connection Goroutines

Each WebSocket connection spawns two goroutines:

```
Connection
├── ReadPump  goroutine  — blocks on conn.ReadMessage(), handles disconnect
└── WritePump goroutine  — blocks on client.Send channel, writes frames
```

Separating read and write into different goroutines is required because `gorilla/websocket` connections are not concurrent-safe — reads and writes must happen in separate goroutines.

### Slow Consumer Protection

The `client.Send` channel is buffered at 256. If a client is too slow to consume messages:

```go
select {
case client.Send <- msg:   // queue the message
default:                   // buffer full → drop this client
    hub.unregister <- client
}
```

One slow/dead client cannot stall the broadcast loop for everyone else.

---

## 11. Lua Scripts

All three scripts live in `internal/redis/client.go`.

### `LuaHoldSeat`
```lua
local current = redis.call('GET', KEYS[1])
if current ~= false then
    return 0
end
redis.call('SET', KEYS[1], ARGV[1])
redis.call('EXPIRE', KEYS[1], tonumber(ARGV[2]))
return 1
```
- `KEYS[1]` = `seat:hall-1:A5`
- `ARGV[1]` = `HOLD:user-xyz`
- `ARGV[2]` = `60`
- Returns `1` on success, `0` if seat was already taken

Why `current ~= false`? In Redis Lua, a missing key returns the Lua value `false` (not `nil`). Any existing value (hold or booked) causes rejection.

### `LuaConfirmSeat`
```lua
local current = redis.call('GET', KEYS[1])
if current ~= ARGV[1] then
    return 0
end
redis.call('SET', KEYS[1], 'BOOKED')
return 1
```
- `ARGV[1]` = `HOLD:user-xyz` — must match exactly
- Returns `0` if expired, or if a different user holds it

No `EXPIRE` on the new `BOOKED` value — bookings are permanent.

### `LuaReleaseSeat`
```lua
local current = redis.call('GET', KEYS[1])
if current ~= ARGV[1] then
    return 0
end
redis.call('DEL', KEYS[1])
return 1
```
- Only deletes if the hold value matches — prevents cancelling someone else's hold

### Why not `SETNX`?

`SETNX key value` sets only if key doesn't exist — that would work for holding. But it can't do the ownership check during confirm/release. Lua scripts are more expressive and handle all three operations uniformly.

---

## 12. End-to-End Flow

### Happy path: Priya books seat A5

```
1. Priya opens hall-1
   Browser → GET /ws?hallID=hall-1&userID=priya
   Server  → HALL_STATE (all 40 seats, all EMPTY)

2. Priya clicks A5
   Browser → POST /api/seats/hold {"hallID":"hall-1","seatID":"A5","userID":"priya"}
   Server  → Redis Lua: GET seat:hall-1:A5 → nil → SET "HOLD:priya" EX 60 → return 1
   Server  → hub.Broadcast("hall-1", {type:SEAT_UPDATE, seatID:A5, state:HOLD})
   Browser → {"ok":true,"expiresIn":60}
   All hall-1 tabs → A5 turns amber (held)

3. Priya fills form and confirms
   Browser → POST /api/seats/confirm {…, name, email, phone}
   Server  → Redis Lua: GET seat:hall-1:A5 → "HOLD:priya" == "HOLD:priya" → SET "BOOKED" → return 1
   Server  → HSET booking:bk-1234 {name, email, phone, hallID, seatID, status}
   Server  → hub.Broadcast("hall-1", {type:SEAT_UPDATE, seatID:A5, state:BOOKED})
   Browser → {"ok":true,"bookingID":"bk-1234"}
   All hall-1 tabs → A5 turns red (booked)
```

### Race: Priya and Rahul both click A5 simultaneously

```
t=0ms  Priya's POST /hold arrives at Go server goroutine 1
t=0ms  Rahul's POST /hold arrives at Go server goroutine 2

t=1ms  Redis receives Priya's Lua script → GET nil → SET "HOLD:priya" → return 1
t=1ms  Redis receives Rahul's Lua script → GET "HOLD:priya" → return 0
       (Redis processes commands sequentially; the race is resolved atomically)

t=2ms  Goroutine 1: result=1 → broadcast HOLD → return 200 {"ok":true}
t=2ms  Goroutine 2: result=0 → return 409 {"ok":false,"error":"seat already held or booked"}

Exactly one winner. Always.
```

---

## 13. Testing Concurrency

### Manual race test

```bash
# Hold the same seat from two processes simultaneously
curl -s -X POST localhost:8080/api/seats/hold \
  -H "Content-Type: application/json" \
  -d '{"hallID":"hall-1","seatID":"C3","userID":"userA"}' &

curl -s -X POST localhost:8080/api/seats/hold \
  -H "Content-Type: application/json" \
  -d '{"hallID":"hall-1","seatID":"C3","userID":"userB"}' &

wait
# Exactly ONE {"ok":true}, ONE {"ok":false}
```

### Verify Redis state

```bash
redis-cli GET seat:hall-1:C3   # → "HOLD:userA" or "HOLD:userB"
redis-cli TTL seat:hall-1:C3   # → 50-something
```

### Test TTL expiry

```bash
# Set a very short hold (edit HoldTTL to 5 for testing)
# Or observe via redis-cli:
redis-cli DEBUG SLEEP 0   # keep connection alive
redis-cli TTL seat:hall-1:A1   # watch it count down
sleep 61
redis-cli GET seat:hall-1:A1   # → nil (expired = EMPTY)
```

### Load test (using `hey`)

```bash
go install github.com/rakyll/hey@latest

# Hammer the hold endpoint with 100 concurrent requests for the same seat
hey -n 100 -c 100 -m POST \
  -H "Content-Type: application/json" \
  -d '{"hallID":"hall-1","seatID":"D4","userID":"stress-user"}' \
  http://localhost:8080/api/seats/hold

# In the output: only 1 request should show 200, the rest 409
```

### WebSocket broadcast test

1. Open `http://localhost:8080` in two browser tabs
2. Join `hall-1` in both tabs
3. Hold a seat in tab 1
4. Observe it turns amber in tab 2 **immediately** — no refresh needed

---

## 14. Common Bugs & Pitfalls

### 1. TOCTOU race — GET then SET without Lua
```go
// BROKEN — race condition
val, _ := rdb.Get(ctx, key).Result()
if val == "" {
    rdb.Set(ctx, key, "HOLD:user1", 60*time.Second)  // another goroutine sneaks here
}
```
**Fix:** Always use Lua for check-then-act operations.

### 2. Forgetting to broadcast after state change
```go
result, _ := rdb.Eval(ctx, LuaHoldSeat, ...)
// missing: hub.Broadcast(...)
// Redis is correct, but other clients never update their UI
```

### 3. Not checking `redis.Nil` in `GetSeats`
```go
val, err := rdb.Get(ctx, key).Result()
if err != nil {   // WRONG — redis.Nil IS an error in go-redis
    return error
}
```
**Fix:**
```go
if err == redis.Nil {
    state = model.StateEmpty  // key absent = EMPTY
} else if err != nil {
    return nil, err           // real error
}
```

### 4. Writing to a closed channel
If a client disconnects mid-broadcast, `client.Send` is closed. Sending to it panics.
**Fix:** The `hub.broadcast` handler uses a `select` with a `default` case — if the buffer is full or the channel is closed, the client is dropped, never panicked.

### 5. Not embedding userID in HOLD value
```
SET seat:hall-1:A5 "HOLD"   # anyone can confirm this
SET seat:hall-1:A5 "HOLD:user-xyz"  # only user-xyz can confirm ✓
```

### 6. Global mutable state in Go
Using a package-level `var seatCache = map[string]string{}` without a mutex causes data races. We avoid this entirely — Redis is the only mutable state.

---

## 15. Interview Talking Points

### "Why Redis instead of PostgreSQL?"
PostgreSQL could work with `SELECT FOR UPDATE`, but Redis gives us two things PG doesn't: atomic Lua execution without a transaction manager, and built-in TTL for hold expiry with zero application code.

### "How does your system prevent double-booking?"
The Lua script is the guarantee. It runs as a single atomic unit inside Redis's single-threaded command executor. No two Lua scripts can execute concurrently. The check and the claim are one indivisible operation.

### "What happens if the Go server crashes mid-hold?"
The hold key in Redis still has its 60-second TTL. When it expires, the seat becomes available again — automatically, with no intervention needed. This is a key advantage of TTL-based state over in-memory state.

### "How does the WebSocket hub avoid lock contention?"
By using the channel-as-serializer pattern. All mutations to the connections map happen inside a single goroutine (`hub.Run()`). Other goroutines send events via channels rather than directly accessing the map. This trades lock contention for channel communication overhead, which is generally faster in Go.

### "How does your system scale horizontally?"
Currently, the WebSocket hub is in-process. For multiple instances, replace the hub's broadcast with a **Redis Pub/Sub** channel: each Go instance subscribes to `hall-broadcasts:{hallID}`. When any instance holds a seat, it publishes to Redis, and all instances receive it and push to their own connected clients. The seat state itself already lives in Redis, so that layer is already horizontally scalable.

### "What's the difference between gorilla/websocket and Go's stdlib?"
Go's stdlib has no WebSocket support. `gorilla/websocket` implements RFC 6455 and handles the HTTP Upgrade handshake, frame parsing, masking/unmasking, and ping/pong. It is not concurrent-safe for the same connection — hence separate goroutines for read and write.

---
