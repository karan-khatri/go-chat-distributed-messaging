package websocket

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/sirupsen/logrus"
)

const (
	// Time allowed to write a message to the peer
	writeWait = 10 * time.Second

	// Time allowed to read the next pong message from the peer
	pongWait = 60 * time.Second

	// Send pings to peer with this period
	pingPeriod = (pongWait * 9) / 10

	// Maximum message size allowed from peer
	maxMessageSize = 512
)

var Upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	CheckOrigin:     checkWSOrigin,
}

func checkWSOrigin(r *http.Request) bool {
	allowed := os.Getenv("CORS_ALLOWED_ORIGINS")
	if allowed == "" || allowed == "*" {
		return true
	}
	origin := r.Header.Get("Origin")
	for _, o := range strings.Split(allowed, ",") {
		if strings.TrimSpace(o) == origin {
			return true
		}
	}
	return false
}

// Client represents a WebSocket connection
type Client struct {
	Hub    *Hub
	Conn   *websocket.Conn
	Send   chan interface{}
	UserID uuid.UUID
	Logger *logrus.Logger

	// Subscriptions is the set of user IDs whose presence updates this client
	// wants to receive. Protected by subMu.
	subMu         sync.RWMutex
	Subscriptions map[uuid.UUID]struct{}
}

// IsSubscribed reports whether this client has subscribed to the given user's presence.
// An empty subscription set means the client has not subscribed to anyone yet, so
// it receives no updates until it sends an explicit subscribe message.
func (c *Client) IsSubscribed(userID uuid.UUID) bool {
	c.subMu.RLock()
	defer c.subMu.RUnlock()
	if len(c.Subscriptions) == 0 {
		return false // must explicitly subscribe — empty set means no subscriptions
	}
	_, ok := c.Subscriptions[userID]
	return ok
}

// subscribeMsg is the wire format for a client subscription request.
type subscribeMsg struct {
	Type    string   `json:"type"`
	UserIDs []string `json:"user_ids"`
}

// ReadPump pumps messages from the WebSocket connection to the hub
func (c *Client) ReadPump() {
	defer func() {
		c.Hub.Unregister <- c
		c.Conn.Close()
	}()

	c.Conn.SetReadDeadline(time.Now().Add(pongWait))
	c.Conn.SetReadLimit(maxMessageSize)
	c.Conn.SetPongHandler(func(string) error {
		c.Conn.SetReadDeadline(time.Now().Add(pongWait))
		return nil
	})

	for {
		_, message, err := c.Conn.ReadMessage()
		if err != nil {
			if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseAbnormalClosure) {
				c.Logger.WithError(err).Warn("WebSocket error")
			}
			break
		}

		// Process message (could be heartbeat, typing indicator, etc.)
		c.processMessage(message)
	}
}

// WritePump pumps messages from the hub to the WebSocket connection
func (c *Client) WritePump() {
	ticker := time.NewTicker(pingPeriod)
	defer func() {
		ticker.Stop()
		c.Conn.Close()
	}()

	for {
		select {
		case message, ok := <-c.Send:
			c.Conn.SetWriteDeadline(time.Now().Add(writeWait))
			if !ok {
				c.Conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}

			// Send message as JSON
			if err := c.Conn.WriteJSON(message); err != nil {
				return
			}

		case <-ticker.C:
			c.Conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.Conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

// processMessage handles incoming WebSocket messages from the client.
// Currently supports: {"type":"subscribe","user_ids":["uuid1","uuid2",...]}
func (c *Client) processMessage(message []byte) {
	var msg subscribeMsg
	if err := json.Unmarshal(message, &msg); err != nil {
		c.Logger.WithFields(logrus.Fields{
			"user_id":     c.UserID,
			"message_len": len(message),
		}).Debug("WebSocket message received (unrecognised format)")
		return
	}

	if msg.Type != "subscribe" {
		return
	}

	subs := make(map[uuid.UUID]struct{}, len(msg.UserIDs))
	for _, idStr := range msg.UserIDs {
		if id, err := uuid.Parse(idStr); err == nil {
			subs[id] = struct{}{}
		}
	}

	c.subMu.Lock()
	c.Subscriptions = subs
	c.subMu.Unlock()

	c.Logger.WithFields(logrus.Fields{
		"user_id": c.UserID,
		"count":   len(subs),
	}).Debug("Presence subscriptions updated")
}

// SendJSON sends a JSON message to the client
func (c *Client) SendJSON(message interface{}) {
	select {
	case c.Send <- message:
	default:
		// Channel full, skip
	}
}
