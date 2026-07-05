package websocket

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/redis/go-redis/v9"
	"github.com/sirupsen/logrus"
)

const (
	chatStreamKey      = "stream:chat:messages"
	chatStreamMaxLen   = 10000
	chatReadBlockTime  = 5 * time.Second
	hubAliveTTL        = 2 * time.Minute
	hubAliveKeyPrefix  = "chat:hub:alive:"
)

// ParticipantLookup returns the user IDs that belong to a conversation.
// The hub calls this to scope WS messages (typing, read) to the right users.
type ParticipantLookup func(conversationID uuid.UUID) ([]uuid.UUID, error)

// Hub maintains the set of active clients and broadcasts messages.
// When a Redis client is provided, messages are fanned out through a Redis
// Stream so multiple instances can serve the same conversation. Streams
// (unlike Pub/Sub) preserve a strict, total order of messages and let a
// consumer resume from where it left off instead of silently losing
// messages published while it was briefly disconnected.
type Hub struct {
	clients           map[uuid.UUID]*Client
	broadcast         chan BroadcastMessage
	register          chan *Client
	unregister        chan *Client
	mu                sync.RWMutex
	redis             *redis.Client
	consumerGroup     string
	consumerName      string
	stop              chan struct{}
	participantLookup ParticipantLookup
	logger            *logrus.Logger
}

// BroadcastMessage represents a message to be broadcast
type BroadcastMessage struct {
	Message    WSMessage
	SenderID   uuid.UUID
	Recipients []uuid.UUID // nil = all clients except sender
}

// streamEnvelope is the payload appended to the Redis stream
type streamEnvelope struct {
	Message    WSMessage   `json:"message"`
	SenderID   uuid.UUID   `json:"sender_id"`
	Recipients []uuid.UUID `json:"recipients,omitempty"`
}

// hubGroupName returns a stable consumer-group name for this process. Using
// hostname+PID means the same name is reused when a service is restarted
// gracefully (same PID slot is usually reassigned quickly), and a unique name
// is used for every distinct running instance so groups never collide.
func hubGroupName() string {
	host, err := os.Hostname()
	if err != nil {
		host = "unknown"
	}
	return fmt.Sprintf("chat-hub-%s-%d", host, os.Getpid())
}

// NewHub creates a new Hub. Pass a non-nil redisClient to enable Redis fan-out.
// lookup is optional; when provided it is called to resolve conversation
// participants so real-time signals (typing, read) are not broadcast to all users.
func NewHub(redisClient *redis.Client, lookup ParticipantLookup, logger *logrus.Logger) *Hub {
	return &Hub{
		broadcast:         make(chan BroadcastMessage, 256),
		register:          make(chan *Client),
		unregister:        make(chan *Client),
		clients:           make(map[uuid.UUID]*Client),
		redis:             redisClient,
		consumerGroup:     hubGroupName(),
		consumerName:      "consumer-1",
		stop:              make(chan struct{}),
		participantLookup: lookup,
		logger:            logger,
	}
}

// Run starts the hub event loop. Call in a goroutine.
func (h *Hub) Run() {
	if h.redis != nil {
		h.cleanupDeadGroups()
		h.ensureConsumerGroup()
		go h.keepAlive()
		go h.consumeStream()
	}

	for {
		select {
		case <-h.stop:
			return

		case client := <-h.register:
			h.mu.Lock()
			h.clients[client.UserID] = client
			h.mu.Unlock()
			h.logger.WithField("user_id", client.UserID).Info("ws client registered")

		case client := <-h.unregister:
			h.mu.Lock()
			if _, ok := h.clients[client.UserID]; ok {
				delete(h.clients, client.UserID)
				close(client.send)
				h.logger.WithField("user_id", client.UserID).Info("ws client unregistered")
			}
			h.mu.Unlock()

		case msg := <-h.broadcast:
			if h.redis != nil {
				h.publishToStream(msg)
			} else {
				h.deliverLocally(msg.Message, msg.SenderID, msg.Recipients)
			}
		}
	}
}

// ensureConsumerGroup creates this hub's dedicated consumer group, starting
// at the tail of the stream so a freshly started instance only sees new
// messages (matching previous Pub/Sub behavior on startup).
func (h *Hub) ensureConsumerGroup() {
	ctx := context.Background()
	err := h.redis.XGroupCreateMkStream(ctx, chatStreamKey, h.consumerGroup, "$").Err()
	if err != nil && !strings.Contains(err.Error(), "BUSYGROUP") {
		h.logger.WithError(err).Error("failed to create chat stream consumer group")
	}
}

// keepAlive refreshes a Redis key so other hubs know this instance is running.
// Runs until stop is closed. Expiry is hubAliveTTL; we refresh at half that
// cadence so a brief Redis hiccup doesn't cause premature cleanup.
func (h *Hub) keepAlive() {
	key := hubAliveKeyPrefix + h.consumerGroup
	ctx := context.Background()
	tick := time.NewTicker(hubAliveTTL / 2)
	defer tick.Stop()
	// Set immediately so cleanupDeadGroups on another instance sees us right away.
	h.redis.Set(ctx, key, "1", hubAliveTTL)
	for {
		select {
		case <-h.stop:
			return
		case <-tick.C:
			h.redis.Set(ctx, key, "1", hubAliveTTL)
		}
	}
}

// cleanupDeadGroups destroys consumer groups whose alive key has expired,
// preventing unbounded group accumulation across crashes and restarts.
func (h *Hub) cleanupDeadGroups() {
	ctx := context.Background()
	info, err := h.redis.XInfoGroups(ctx, chatStreamKey).Result()
	if err != nil {
		return // stream may not exist yet — fine
	}
	for _, g := range info {
		if g.Name == h.consumerGroup {
			continue // never destroy ourselves
		}
		aliveKey := hubAliveKeyPrefix + g.Name
		exists, err := h.redis.Exists(ctx, aliveKey).Result()
		if err == nil && exists == 0 {
			if err := h.redis.XGroupDestroy(ctx, chatStreamKey, g.Name).Err(); err == nil {
				h.logger.WithField("group", g.Name).Info("removed dead consumer group")
			}
		}
	}
}

// publishToStream appends a message to the Redis stream. Redis assigns each
// entry a monotonically increasing ID, so concurrent publishers from any
// chat-service instance are still delivered to every consumer in one
// consistent, total order.
func (h *Hub) publishToStream(msg BroadcastMessage) {
	env := streamEnvelope{Message: msg.Message, SenderID: msg.SenderID, Recipients: msg.Recipients}
	data, err := json.Marshal(env)
	if err != nil {
		h.logger.WithError(err).Error("error marshaling broadcast message")
		return
	}
	ctx := context.Background()
	if err := h.redis.XAdd(ctx, &redis.XAddArgs{
		Stream: chatStreamKey,
		MaxLen: chatStreamMaxLen,
		Approx: true,
		Values: map[string]interface{}{"data": data},
	}).Err(); err != nil {
		h.logger.WithError(err).Error("error publishing to chat stream")
	}
}

// consumeStream reads new entries from this hub's consumer group and
// delivers them to locally connected clients, acking each one once handled.
func (h *Hub) consumeStream() {
	ctx := context.Background()
	for {
		select {
		case <-h.stop:
			return
		default:
		}

		streams, err := h.redis.XReadGroup(ctx, &redis.XReadGroupArgs{
			Group:    h.consumerGroup,
			Consumer: h.consumerName,
			Streams:  []string{chatStreamKey, ">"},
			Count:    100,
			Block:    chatReadBlockTime,
		}).Result()

		if err != nil {
			if errors.Is(err, redis.Nil) {
				continue
			}
			select {
			case <-h.stop:
				return
			case <-time.After(time.Second):
			}
			continue
		}

		for _, stream := range streams {
			for _, message := range stream.Messages {
				h.handleStreamMessage(message)
				h.redis.XAck(ctx, chatStreamKey, h.consumerGroup, message.ID)
			}
		}
	}
}

func (h *Hub) handleStreamMessage(message redis.XMessage) {
	raw, ok := message.Values["data"].(string)
	if !ok {
		return
	}
	var env streamEnvelope
	if err := json.Unmarshal([]byte(raw), &env); err != nil {
		h.logger.WithError(err).Error("error unmarshaling chat stream message")
		return
	}
	h.deliverLocally(env.Message, env.SenderID, env.Recipients)
}

// deliverLocally writes a message to the in-process clients.
func (h *Hub) deliverLocally(msg WSMessage, senderID uuid.UUID, recipients []uuid.UUID) {
	data, err := json.Marshal(msg)
	if err != nil {
		h.logger.WithError(err).Error("error marshaling WebSocket message")
		return
	}

	h.mu.RLock()
	defer h.mu.RUnlock()

	if recipients != nil {
		for _, recipientID := range recipients {
			if client, ok := h.clients[recipientID]; ok {
				select {
				case client.send <- data:
				default:
					h.logger.WithField("user_id", recipientID).Warn("ws send channel full — dropping message for client")
				}
			}
		}
	} else {
		for userID, client := range h.clients {
			if userID != senderID {
				select {
				case client.send <- data:
				default:
					h.logger.WithField("user_id", userID).Warn("ws send channel full — dropping message for client")
				}
			}
		}
	}
}

// Stop signals the hub to shut down and removes its consumer group and alive
// key so other instances don't wait for this hub to be cleaned up on crash.
func (h *Hub) Stop() {
	close(h.stop)
	if h.redis != nil {
		ctx := context.Background()
		h.redis.Del(ctx, hubAliveKeyPrefix+h.consumerGroup)
		h.redis.XGroupDestroy(ctx, chatStreamKey, h.consumerGroup)
	}
}

// DispatchMessage routes a broadcast through the fan-out pipeline.
// When Redis is configured the message is published to the stream so every
// hub instance (on any pod) delivers it to their local clients; when Redis
// is absent it falls back to direct local delivery. Always use this method
// for messages originating from HTTP handlers — never call SendToUsers/
// SendToUser directly from outside the hub package for fan-out scenarios.
func (h *Hub) DispatchMessage(msg BroadcastMessage) {
	select {
	case h.broadcast <- msg:
	default:
		h.logger.Warn("hub broadcast channel full — dropping message")
	}
}

// SendToUser sends a message directly to a specific user's local connection.
func (h *Hub) SendToUser(userID uuid.UUID, message WSMessage) {
	h.mu.RLock()
	defer h.mu.RUnlock()

	if client, ok := h.clients[userID]; ok {
		msgBytes, err := json.Marshal(message)
		if err != nil {
			h.logger.WithError(err).Error("error marshaling message")
			return
		}
		select {
		case client.send <- msgBytes:
		default:
			h.logger.WithField("user_id", userID).Warn("ws send channel full — dropping message for client")
		}
	}
}

// SendToUsers sends a message to multiple users.
func (h *Hub) SendToUsers(userIDs []uuid.UUID, message WSMessage) {
	msgBytes, err := json.Marshal(message)
	if err != nil {
		h.logger.WithError(err).Error("error marshaling message")
		return
	}

	h.mu.RLock()
	defer h.mu.RUnlock()

	for _, userID := range userIDs {
		if client, ok := h.clients[userID]; ok {
			select {
			case client.send <- msgBytes:
			default:
				h.logger.WithField("user_id", userID).Warn("ws send channel full — dropping message for client")
			}
		}
	}
}

// IsUserOnline checks if a user is connected to this instance.
func (h *Hub) IsUserOnline(userID uuid.UUID) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	_, ok := h.clients[userID]
	return ok
}

// GetOnlineUsers returns user IDs connected to this instance.
func (h *Hub) GetOnlineUsers() []uuid.UUID {
	h.mu.RLock()
	defer h.mu.RUnlock()

	users := make([]uuid.UUID, 0, len(h.clients))
	for userID := range h.clients {
		users = append(users, userID)
	}
	return users
}

// RegisterClient registers a new client with the hub.
func (h *Hub) RegisterClient(client *Client) {
	h.register <- client
}

// NewClient creates a new WebSocket client.
func NewClient(hub *Hub, conn *websocket.Conn, userID uuid.UUID) *Client {
	return &Client{
		Hub:    hub,
		conn:   conn,
		send:   make(chan []byte, 256),
		UserID: userID,
	}
}
