package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/karan-khatri/chat-app/presence-service/internal/models"
	"github.com/redis/go-redis/v9"
	"github.com/sirupsen/logrus"
)

// PresenceRepository handles presence data access
type PresenceRepository interface {
	// Set/Get presence status
	SetPresence(userID uuid.UUID, status models.PresenceStatus, customMessage string) error
	GetPresence(userID uuid.UUID) (*models.UserPresence, error)

	// RefreshPresenceTTL resets the TTL on the presence key and refreshes the
	// online-users sorted-set score without deserialising and re-serialising the
	// full presence document. Used by Heartbeat to avoid a read-modify-write cycle.
	RefreshPresenceTTL(userID uuid.UUID) error

	// Last seen tracking
	UpdateLastSeen(userID uuid.UUID) error
	GetLastSeen(userID uuid.UUID) (time.Time, error)

	// Get multiple users' presence
	GetPresenceMultiple(userIDs []uuid.UUID) ([]models.UserPresence, error)

	// Online users
	GetOnlineUsers() ([]uuid.UUID, error)
	IsOnline(userID uuid.UUID) (bool, error)
}

const (
	presenceKeyFmt = "presence:%s"
	onlineUsersKey = "online_users"
	// onlineUsersTTL is the window used when filtering the sorted set.
	// Slightly wider than the presence-key TTL (30 min) so a user who misses
	// one heartbeat cycle isn't falsely shown as offline.
	onlineUsersTTL = 35 * time.Minute
)

type presenceRepository struct {
	redis  *redis.Client
	logger *logrus.Logger
}

// NewPresenceRepository creates a new presence repository
func NewPresenceRepository(redis *redis.Client, logger *logrus.Logger) PresenceRepository {
	return &presenceRepository{
		redis:  redis,
		logger: logger,
	}
}

// newCtx returns a context with a 5-second timeout for a single Redis operation.
// Using per-call contexts (rather than a long-lived background context stored on
// the struct) ensures that a slow or hung Redis connection is always bounded and
// cannot leak goroutines indefinitely.
func (r *presenceRepository) newCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 5*time.Second)
}

// SetPresence sets a user's presence status
func (r *presenceRepository) SetPresence(userID uuid.UUID, status models.PresenceStatus, customMessage string) error {
	presence := models.UserPresence{
		UserID:        userID,
		Status:        status,
		LastSeen:      time.Now(),
		CustomMessage: customMessage,
		UpdatedAt:     time.Now(),
	}

	data, err := json.Marshal(presence)
	if err != nil {
		return err
	}

	ctx, cancel := r.newCtx()
	defer cancel()

	// Set presence with 30-minute TTL (heartbeat keeps it alive)
	key := fmt.Sprintf(presenceKeyFmt, userID)
	err = r.redis.Set(ctx, key, data, 30*time.Minute).Err()
	if err != nil {
		return err
	}

	// Track online users in a sorted set scored by last-heartbeat Unix timestamp.
	// The score lets GetOnlineUsers and IsOnline filter out stale entries without
	// needing a background cleanup job — a plain set has no TTL per member and
	// accumulates ghost entries from crashed/disconnected clients indefinitely.
	if status == models.PresenceStatusOnline {
		r.redis.ZAdd(ctx, onlineUsersKey, redis.Z{
			Score:  float64(time.Now().Unix()),
			Member: userID.String(),
		})
	} else {
		r.redis.ZRem(ctx, onlineUsersKey, userID.String())
	}

	r.logger.WithFields(logrus.Fields{
		"user_id": userID,
		"status":  status,
	}).Debug("Presence updated")

	return nil
}

// RefreshPresenceTTL resets the TTL on the presence key and refreshes the
// online-users sorted-set score without a full read-modify-write cycle.
func (r *presenceRepository) RefreshPresenceTTL(userID uuid.UUID) error {
	ctx, cancel := r.newCtx()
	defer cancel()

	key := fmt.Sprintf(presenceKeyFmt, userID)
	if err := r.redis.Expire(ctx, key, 30*time.Minute).Err(); err != nil {
		return err
	}
	r.redis.ZAdd(ctx, onlineUsersKey, redis.Z{
		Score:  float64(time.Now().Unix()),
		Member: userID.String(),
	})
	return nil
}

// GetPresence gets a user's presence status
func (r *presenceRepository) GetPresence(userID uuid.UUID) (*models.UserPresence, error) {
	ctx, cancel := r.newCtx()
	defer cancel()

	key := fmt.Sprintf(presenceKeyFmt, userID)
	data, err := r.redis.Get(ctx, key).Result()
	if err != nil {
		if err == redis.Nil {
			// Not found - default to offline
			return &models.UserPresence{
				UserID:    userID,
				Status:    models.PresenceStatusOffline,
				LastSeen:  time.Now(),
				UpdatedAt: time.Now(),
			}, nil
		}
		return nil, err
	}

	var presence models.UserPresence
	if err := json.Unmarshal([]byte(data), &presence); err != nil {
		return nil, err
	}

	return &presence, nil
}

// UpdateLastSeen updates the last seen timestamp
func (r *presenceRepository) UpdateLastSeen(userID uuid.UUID) error {
	ctx, cancel := r.newCtx()
	defer cancel()

	key := fmt.Sprintf("last_seen:%s", userID)
	return r.redis.Set(ctx, key, time.Now().Unix(), 24*time.Hour).Err()
}

// GetLastSeen gets the last seen timestamp
func (r *presenceRepository) GetLastSeen(userID uuid.UUID) (time.Time, error) {
	ctx, cancel := r.newCtx()
	defer cancel()

	key := fmt.Sprintf("last_seen:%s", userID)
	val, err := r.redis.Get(ctx, key).Int64()
	if err != nil {
		if err == redis.Nil {
			return time.Time{}, nil // Never seen
		}
		return time.Time{}, err
	}

	return time.Unix(val, 0), nil
}

// GetPresenceMultiple gets presence for multiple users using a pipelined MGET.
func (r *presenceRepository) GetPresenceMultiple(userIDs []uuid.UUID) ([]models.UserPresence, error) {
	if len(userIDs) == 0 {
		return nil, nil
	}

	ctx, cancel := r.newCtx()
	defer cancel()

	keys := make([]string, len(userIDs))
	for i, id := range userIDs {
		keys[i] = fmt.Sprintf(presenceKeyFmt, id)
	}

	vals, err := r.redis.MGet(ctx, keys...).Result()
	if err != nil {
		return nil, err
	}

	result := make([]models.UserPresence, 0, len(userIDs))
	for i, val := range vals {
		if val == nil {
			result = append(result, models.UserPresence{
				UserID:    userIDs[i],
				Status:    models.PresenceStatusOffline,
				LastSeen:  time.Now(),
				UpdatedAt: time.Now(),
			})
			continue
		}
		var p models.UserPresence
		if err := json.Unmarshal([]byte(val.(string)), &p); err == nil {
			result = append(result, p)
		}
	}

	return result, nil
}

// GetOnlineUsers returns users whose heartbeat score is within onlineUsersTTL.
// Old entries left by crashed or silently-disconnected clients are excluded
// automatically because their score predates the cutoff.
func (r *presenceRepository) GetOnlineUsers() ([]uuid.UUID, error) {
	ctx, cancel := r.newCtx()
	defer cancel()

	cutoff := strconv.FormatInt(time.Now().Add(-onlineUsersTTL).Unix(), 10)
	members, err := r.redis.ZRangeByScore(ctx, onlineUsersKey, &redis.ZRangeBy{
		Min: cutoff,
		Max: "+inf",
	}).Result()
	if err != nil {
		return nil, err
	}

	result := make([]uuid.UUID, 0, len(members))
	for _, member := range members {
		if id, err := uuid.Parse(member); err == nil {
			result = append(result, id)
		}
	}

	return result, nil
}

// IsOnline checks if a user has a recent enough heartbeat score to be
// considered online (within onlineUsersTTL).
func (r *presenceRepository) IsOnline(userID uuid.UUID) (bool, error) {
	ctx, cancel := r.newCtx()
	defer cancel()

	score, err := r.redis.ZScore(ctx, onlineUsersKey, userID.String()).Result()
	if err == redis.Nil {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	cutoff := float64(time.Now().Add(-onlineUsersTTL).Unix())
	return score >= cutoff, nil
}
