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
	"github.com/redis/go-redis/v9"
	"github.com/sirupsen/logrus"
)

const (
	presenceStreamKey     = "stream:presence:updates"
	presenceStreamMaxLen  = 10000
	presenceReadBlockTime = 5 * time.Second
	hubAliveTTL           = 2 * time.Minute
	hubAliveKeyPrefix     = "presence:hub:alive:"
)

// Hub maintains active WebSocket connections for the presence service.
// When a Redis client is provided, presence updates are fanned out through a
// Redis Stream so multiple instances stay in sync. Streams (unlike Pub/Sub)
// preserve a strict, total order of updates and let a consumer resume from
// where it left off instead of silently losing updates published while it
// was briefly disconnected.
type Hub struct {
	Clients       map[uuid.UUID]*Client
	broadcastChan chan interface{}
	Register      chan *Client
	Unregister    chan *Client
	mu            sync.RWMutex
	logger        *logrus.Logger
	redis         *redis.Client
	consumerGroup string
	consumerName  string
	stop          chan struct{}
	OnDisconnect  func(userID uuid.UUID)
}

// hubGroupName returns a stable consumer-group name for this process.
// Using hostname+PID means the name is bounded to the number of running
// processes and never accumulates across crashes (unlike UUID-based names).
func hubGroupName() string {
	host, err := os.Hostname()
	if err != nil {
		host = "unknown"
	}
	return fmt.Sprintf("presence-hub-%s-%d", host, os.Getpid())
}

// NewHub creates a new WebSocket hub. Pass a non-nil redisClient to enable Redis fan-out.
func NewHub(logger *logrus.Logger, redisClient *redis.Client) *Hub {
	return &Hub{
		Clients:       make(map[uuid.UUID]*Client),
		broadcastChan: make(chan interface{}, 256),
		Register:      make(chan *Client),
		Unregister:    make(chan *Client),
		logger:        logger,
		redis:         redisClient,
		consumerGroup: hubGroupName(),
		consumerName:  "consumer-1",
		stop:          make(chan struct{}),
	}
}

// keepAlive refreshes a Redis key so other hubs know this instance is running.
// Expiry is hubAliveTTL; we refresh at half that cadence so a brief Redis
// hiccup doesn't cause premature cleanup by another instance.
func (h *Hub) keepAlive() {
	key := hubAliveKeyPrefix + h.consumerGroup
	ctx := context.Background()
	tick := time.NewTicker(hubAliveTTL / 2)
	defer tick.Stop()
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
	info, err := h.redis.XInfoGroups(ctx, presenceStreamKey).Result()
	if err != nil {
		return
	}
	for _, g := range info {
		if g.Name == h.consumerGroup {
			continue
		}
		aliveKey := hubAliveKeyPrefix + g.Name
		exists, err := h.redis.Exists(ctx, aliveKey).Result()
		if err == nil && exists == 0 {
			if err := h.redis.XGroupDestroy(ctx, presenceStreamKey, g.Name).Err(); err == nil {
				h.logger.Infof("Removed dead presence consumer group: %s", g.Name)
			}
		}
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

		case client := <-h.Register:
			h.mu.Lock()
			h.Clients[client.UserID] = client
			h.mu.Unlock()
			h.logger.WithFields(map[string]interface{}{
				"user_id":       client.UserID,
				"total_clients": len(h.Clients),
			}).Debug("Client registered")

		case client := <-h.Unregister:
			h.mu.Lock()
			if _, ok := h.Clients[client.UserID]; ok {
				delete(h.Clients, client.UserID)
				close(client.Send)
				if h.OnDisconnect != nil {
					h.OnDisconnect(client.UserID)
				}
			}
			h.mu.Unlock()
			h.logger.WithFields(map[string]interface{}{
				"user_id":       client.UserID,
				"total_clients": len(h.Clients),
			}).Info("Client unregistered and marked offline")

		case message := <-h.broadcastChan:
			if h.redis != nil {
				h.publishToStream(message)
			} else {
				h.broadcastLocal(message)
			}
		}
	}
}

// ensureConsumerGroup creates this hub's dedicated consumer group, starting
// at the tail of the stream so a freshly started instance only sees new
// updates (matching previous Pub/Sub behavior on startup).
func (h *Hub) ensureConsumerGroup() {
	ctx := context.Background()
	err := h.redis.XGroupCreateMkStream(ctx, presenceStreamKey, h.consumerGroup, "$").Err()
	if err != nil && !strings.Contains(err.Error(), "BUSYGROUP") {
		h.logger.WithError(err).Warn("Failed to create presence stream consumer group")
	}
}

// publishToStream appends a presence update to the Redis stream. Redis
// assigns each entry a monotonically increasing ID, so concurrent publishers
// from any presence-service instance are still delivered to every consumer
// in one consistent, total order.
func (h *Hub) publishToStream(message interface{}) {
	data, err := json.Marshal(message)
	if err != nil {
		h.logger.WithError(err).Warn("Error marshaling presence update")
		return
	}
	ctx := context.Background()
	if err := h.redis.XAdd(ctx, &redis.XAddArgs{
		Stream: presenceStreamKey,
		MaxLen: presenceStreamMaxLen,
		Approx: true,
		Values: map[string]interface{}{"data": data},
	}).Err(); err != nil {
		h.logger.WithError(err).Warn("Error publishing to presence stream")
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
			Streams:  []string{presenceStreamKey, ">"},
			Count:    100,
			Block:    presenceReadBlockTime,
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
				h.redis.XAck(ctx, presenceStreamKey, h.consumerGroup, message.ID)
			}
		}
	}
}

func (h *Hub) handleStreamMessage(message redis.XMessage) {
	raw, ok := message.Values["data"].(string)
	if !ok {
		return
	}
	var payload interface{}
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		h.logger.WithError(err).Warn("Failed to unmarshal presence stream message")
		return
	}
	h.broadcastLocal(payload)
}

// broadcastLocal sends a presence update to locally connected clients that have
// subscribed to the affected user. Clients with an empty subscription set receive
// nothing — they must send an explicit subscribe message first. The target user ID
// is extracted from the "user_id" field of the message when it is a
// map[string]interface{}; if the field is absent every client receives the message.
func (h *Hub) broadcastLocal(message interface{}) {
	// Try to determine which user this update is about so we can filter.
	var targetUserID uuid.UUID
	if m, ok := message.(map[string]interface{}); ok {
		if idStr, ok := m["user_id"].(string); ok {
			targetUserID, _ = uuid.Parse(idStr)
		}
	}

	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, client := range h.Clients {
		// Skip if client has subscriptions and the target is not in them.
		if targetUserID != uuid.Nil && !client.IsSubscribed(targetUserID) {
			continue
		}
		select {
		case client.Send <- message:
		default:
			// Channel full, skip
		}
	}
}

// Broadcast sends a presence update to all connected clients.
func (h *Hub) Broadcast(message interface{}) {
	select {
	case h.broadcastChan <- message:
	default:
		// Broadcast channel full, skip
	}
}

// Stop signals the hub to shut down, removes its consumer group and alive key
// so other instances don't wait for this hub to be cleaned up on crash.
func (h *Hub) Stop() {
	close(h.stop)
	if h.redis != nil {
		ctx := context.Background()
		h.redis.Del(ctx, hubAliveKeyPrefix+h.consumerGroup)
		h.redis.XGroupDestroy(ctx, presenceStreamKey, h.consumerGroup)
	}
}

// SendToUser sends a message to a specific user's local connection.
func (h *Hub) SendToUser(userID uuid.UUID, message interface{}) bool {
	h.mu.RLock()
	client, ok := h.Clients[userID]
	h.mu.RUnlock()

	if !ok {
		return false
	}

	select {
	case client.Send <- message:
		return true
	default:
		return false
	}
}

// GetConnectedUsers returns user IDs connected to this instance.
func (h *Hub) GetConnectedUsers() []uuid.UUID {
	h.mu.RLock()
	defer h.mu.RUnlock()

	users := make([]uuid.UUID, 0, len(h.Clients))
	for userID := range h.Clients {
		users = append(users, userID)
	}
	return users
}

// IsUserConnected checks if a user has an active local connection.
func (h *Hub) IsUserConnected(userID uuid.UUID) bool {
	h.mu.RLock()
	_, ok := h.Clients[userID]
	h.mu.RUnlock()
	return ok
}
