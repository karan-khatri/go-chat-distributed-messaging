package websocket

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

const (
	writeWait      = 10 * time.Second
	pongWait       = 60 * time.Second
	pingPeriod     = (pongWait * 9) / 10
	maxMessageSize = 512 * 1024 // 512KB
)

type Client struct {
	Hub    *Hub
	conn   *websocket.Conn
	send   chan []byte
	UserID uuid.UUID
}

type MessageType string

const (
	TypeMessage        MessageType = "message"
	TypeMessageEdited  MessageType = "message_edited"
	TypeMessageDeleted MessageType = "message_deleted"
	TypeTyping         MessageType = "typing"
	TypeRead           MessageType = "read"
	TypeDelivered      MessageType = "delivered"
	TypeError          MessageType = "error"
)

type WSMessage struct {
	Type           MessageType `json:"type"`
	ConversationID uuid.UUID   `json:"conversation_id,omitempty"`
	MessageID      uuid.UUID   `json:"message_id,omitempty"`
	SenderID       uuid.UUID   `json:"sender_id,omitempty"`
	Content        string      `json:"content,omitempty"`
	MessageTypeVal string      `json:"message_type,omitempty"`
	ReplyToID      *uuid.UUID  `json:"reply_to_id,omitempty"`
	CreatedAt      time.Time   `json:"created_at,omitempty"`
	Error          string      `json:"error,omitempty"`
}

// clientAllowedTypes is the whitelist of message types a client may inject into
// the broadcast pipeline — server-originated types are produced by HTTP handlers only.
var clientAllowedTypes = map[MessageType]bool{
	TypeTyping: true,
	TypeRead:   true,
}

func (c *Client) ReadPump() {
	defer func() {
		c.Hub.unregister <- c
		c.conn.Close()
	}()

	c.conn.SetReadLimit(maxMessageSize)
	c.conn.SetReadDeadline(time.Now().Add(pongWait))
	c.conn.SetPongHandler(func(string) error {
		c.conn.SetReadDeadline(time.Now().Add(pongWait))
		return nil
	})

	for {
		_, message, err := c.conn.ReadMessage()
		if err != nil {
			break
		}

		var wsMsg WSMessage
		if err := json.Unmarshal(message, &wsMsg); err != nil {
			continue
		}

		if !clientAllowedTypes[wsMsg.Type] {
			continue
		}

		wsMsg.SenderID = c.UserID

		var recipients []uuid.UUID
		if c.Hub.participantLookup != nil && wsMsg.ConversationID != uuid.Nil {
			if ids, err := c.Hub.participantLookup(wsMsg.ConversationID); err == nil {
				isMember := false
				for _, id := range ids {
					if id == c.UserID {
						isMember = true
						break
					}
				}
				if !isMember {
					continue // drop — not a member of this conversation
				}
				recipients = ids
			}
		}

		c.Hub.broadcast <- BroadcastMessage{
			Message:    wsMsg,
			SenderID:   c.UserID,
			Recipients: recipients,
		}
	}
}

func (c *Client) WritePump() {
	ticker := time.NewTicker(pingPeriod)
	defer func() {
		ticker.Stop()
		c.conn.Close()
	}()

	for {
		select {
		case message, ok := <-c.send:
			c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if !ok {
				c.conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}

			w, err := c.conn.NextWriter(websocket.TextMessage)
			if err != nil {
				return
			}
			w.Write(message)

			n := len(c.send)
			for i := 0; i < n; i++ {
				w.Write([]byte{'\n'})
				w.Write(<-c.send)
			}

			if err := w.Close(); err != nil {
				return
			}

		case <-ticker.C:
			c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}
