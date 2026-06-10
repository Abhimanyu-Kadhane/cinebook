package ws

import (
	"log"
	"time"

	"github.com/gorilla/websocket"
)

const (
	// writeWait is how long we wait for a write to complete.
	writeWait = 10 * time.Second

	// pongWait is how long we wait for a pong response to our ping.
	// If we don't hear back, we assume the client is dead.
	pongWait = 60 * time.Second

	// pingPeriod is how often we send pings. Must be less than pongWait.
	pingPeriod = (pongWait * 9) / 10

	// maxMessageSize is the max size of a message from the client.
	maxMessageSize = 1024
)

// ReadPump reads messages from the WebSocket and handles disconnection.
// It runs in its own goroutine per connection.
// When done, it unregisters the client from the hub.
func (c *Client) ReadPump(hub *Hub) {
	defer func() {
		hub.Unregister(c)
		c.Conn.Close()
	}()

	c.Conn.SetReadLimit(maxMessageSize)

	// Set an initial read deadline. The client must send a pong
	// within pongWait or we'll close the connection.
	c.Conn.SetReadDeadline(time.Now().Add(pongWait))

	// Every time we receive a Pong frame, reset the deadline.
	c.Conn.SetPongHandler(func(string) error {
		c.Conn.SetReadDeadline(time.Now().Add(pongWait))
		return nil
	})

	for {
		// ReadMessage blocks until a message arrives or the connection closes.
		_, _, err := c.Conn.ReadMessage()
		if err != nil {
			// websocket.IsUnexpectedCloseError checks for normal vs abnormal close.
			if websocket.IsUnexpectedCloseError(err,
				websocket.CloseGoingAway,
				websocket.CloseAbnormalClosure) {
				log.Printf("ws read error: %v", err)
			}
			break // exit loop → defer runs → client unregistered
		}
		// We're not handling client-to-server messages for now.
		// In a more advanced system, clients could request hall switches here.
	}
}

// WritePump sends messages from the client's Send channel to the WebSocket.
// It runs in its own goroutine per connection.
// It also sends periodic Ping frames to detect dead connections.
func (c *Client) WritePump() {
	// pingTicker fires every pingPeriod to send a Ping frame.
	ticker := time.NewTicker(pingPeriod)
	defer func() {
		ticker.Stop()
		c.Conn.Close()
	}()

	for {
		select {

		case message, ok := <-c.Send:
			// Set a write deadline for each individual write operation.
			c.Conn.SetWriteDeadline(time.Now().Add(writeWait))

			if !ok {
				// The hub closed this channel — connection should end.
				c.Conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}

			// WriteMessage sends the full message as a single WebSocket frame.
			if err := c.Conn.WriteMessage(websocket.TextMessage, message); err != nil {
				return // write failed, exit
			}

		case <-ticker.C:
			// Time to send a Ping to check if client is still alive.
			c.Conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.Conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return // client didn't respond to ping, exit
			}
		}
	}
}