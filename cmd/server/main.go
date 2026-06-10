package main

import (
	"log"
	"net/http"

	"movie-booking/internal/handler"
	redisClient "movie-booking/internal/redis"
	"movie-booking/internal/service"
	"movie-booking/internal/ws"
)

func main() {
	// 1. Connect to Redis.
	rdb, err := redisClient.New("localhost:6379")
	if err != nil {
		log.Fatalf("failed to connect to Redis: %v", err)
	}
	log.Println("Redis connected")

	// 2. Create the WebSocket hub and start its event loop.
	hub := ws.NewHub()
	go hub.Run() // runs forever in background goroutine

	// 3. Create the service layer (business logic).
	seatSvc := service.New(rdb.RDB(), hub)

	// 4. Create the HTTP handlers.
	h := handler.New(seatSvc, hub)

	// 5. Register routes.
	// Go 1.22 supports path parameters like {hallID} natively.
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/halls", h.ListHalls)
	mux.HandleFunc("GET /api/halls/{hallID}/seats", h.GetSeats)
	mux.HandleFunc("POST /api/seats/hold", h.HoldSeat)
	mux.HandleFunc("POST /api/seats/confirm", h.ConfirmSeat)
	mux.HandleFunc("POST /api/seats/release", h.ReleaseSeat)
	mux.HandleFunc("GET /ws", h.ServeWS)

	// Serve the static frontend files.
	mux.Handle("/", http.FileServer(http.Dir("./web")))

	// 6. Start the server.
	addr := ":8080"
	log.Printf("Server listening on http://localhost%s", addr)
	if err := http.ListenAndServe(addr, mux); err != nil {
		log.Fatalf("server error: %v", err)
	}
}