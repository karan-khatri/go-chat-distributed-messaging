package cache

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/sirupsen/logrus"
)

// BlockingCache manages multi-layer cache for blocking relationships
// Layer 1: In-memory sync.Map (< 100ns)
// Layer 2: Redis (1-5ms)
// Layer 3: Database fallback (handled by caller)
type BlockingCache struct {
	// In-memory cache: map[blockerID]map[blockedID]bool
	memCache   sync.Map
	redisCache *redis.Client
	logger     *logrus.Logger
	ctx        context.Context
	redisTTL   time.Duration

	// Cache statistics
	hits   atomic.Uint64
	misses atomic.Uint64
}

// BlockRelationship represents a blocking relationship
type BlockRelationship struct {
	BlockerID uuid.UUID `json:"blocker_id"`
	BlockedID uuid.UUID `json:"blocked_id"`
}

const blockKeyFmt = "block:%s:%s"

// NewBlockingCache creates a new blocking cache.
// redisTTL controls how long block entries live in Redis; default 1h if zero.
func NewBlockingCache(redisClient *redis.Client, logger *logrus.Logger, redisTTL time.Duration) *BlockingCache {
	if redisTTL <= 0 {
		redisTTL = time.Hour
	}
	return &BlockingCache{
		redisCache: redisClient,
		logger:     logger,
		ctx:        context.Background(),
		redisTTL:   redisTTL,
	}
}

// IsBlocked checks if userA has blocked userB
// Returns: (isBlocked, found in cache, error)
func (bc *BlockingCache) IsBlocked(blockerID, blockedID uuid.UUID) (bool, bool, error) {
	// Layer 1: Check in-memory cache (< 100ns)
	if blockedMap, ok := bc.memCache.Load(blockerID.String()); ok {
		if m, ok := blockedMap.(*sync.Map); ok {
			if _, blocked := m.Load(blockedID.String()); blocked {
				bc.recordHit()
				return true, true, nil
			}
		}
	}

	// Layer 2: Check Redis (1-5ms)
	redisKey := fmt.Sprintf(blockKeyFmt, blockerID, blockedID)
	exists, err := bc.redisCache.Exists(bc.ctx, redisKey).Result()
	if err != nil {
		bc.logger.WithError(err).Warn("Redis check failed, falling back to database")
		bc.recordMiss()
		return false, false, err
	}

	if exists > 0 {
		// Cache in memory for next time
		bc.cacheInMemory(blockerID, blockedID)
		bc.recordHit()
		return true, true, nil
	}

	// Not found in cache - caller should check database
	bc.recordMiss()
	return false, false, nil
}

// SetBlocked adds a blocking relationship to both caches
func (bc *BlockingCache) SetBlocked(blockerID, blockedID uuid.UUID) error {
	// Add to in-memory cache
	bc.cacheInMemory(blockerID, blockedID)

	redisKey := fmt.Sprintf(blockKeyFmt, blockerID, blockedID)
	err := bc.redisCache.Set(bc.ctx, redisKey, "1", bc.redisTTL).Err()
	if err != nil {
		bc.logger.WithError(err).Error("Failed to set block in Redis")
		return err
	}

	bc.logger.WithFields(logrus.Fields{
		"blocker_id": blockerID,
		"blocked_id": blockedID,
	}).Debug("Blocking relationship cached")

	return nil
}

// RemoveBlock removes a blocking relationship from both caches
func (bc *BlockingCache) RemoveBlock(blockerID, blockedID uuid.UUID) error {
	// Remove from in-memory cache
	if blockedMap, ok := bc.memCache.Load(blockerID.String()); ok {
		if m, ok := blockedMap.(*sync.Map); ok {
			m.Delete(blockedID.String())
		}
	}

	// Remove from Redis
	redisKey := fmt.Sprintf(blockKeyFmt, blockerID, blockedID)
	err := bc.redisCache.Del(bc.ctx, redisKey).Err()
	if err != nil {
		bc.logger.WithError(err).Error("Failed to remove block from Redis")
		return err
	}

	bc.logger.WithFields(logrus.Fields{
		"blocker_id": blockerID,
		"blocked_id": blockedID,
	}).Debug("Blocking relationship removed from cache")

	return nil
}

// cacheInMemory adds a blocking relationship to in-memory cache
func (bc *BlockingCache) cacheInMemory(blockerID, blockedID uuid.UUID) {
	blockerKey := blockerID.String()
	blockedKey := blockedID.String()

	// Load or create the blocker's map
	blockedMap, _ := bc.memCache.LoadOrStore(blockerKey, &sync.Map{})
	
	// Add the blocked user
	if m, ok := blockedMap.(*sync.Map); ok {
		m.Store(blockedKey, true)
	}
}

// mqttEnvelope is the standard event wrapper produced by all services' PublishEvent.
type mqttEnvelope struct {
	Payload json.RawMessage `json:"payload"`
}

// HandleBlockEvent handles MQTT block events (envelope format: {payload: {blocker_id, blocked_id}})
func (bc *BlockingCache) HandleBlockEvent(raw []byte) error {
	var envelope mqttEnvelope
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return fmt.Errorf("invalid block event envelope: %w", err)
	}

	var rel BlockRelationship
	if err := json.Unmarshal(envelope.Payload, &rel); err != nil {
		return fmt.Errorf("invalid block event payload: %w", err)
	}

	return bc.SetBlocked(rel.BlockerID, rel.BlockedID)
}

// HandleUnblockEvent handles MQTT unblock events (envelope format: {payload: {blocker_id, blocked_id}})
func (bc *BlockingCache) HandleUnblockEvent(raw []byte) error {
	var envelope mqttEnvelope
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return fmt.Errorf("invalid unblock event envelope: %w", err)
	}

	var rel BlockRelationship
	if err := json.Unmarshal(envelope.Payload, &rel); err != nil {
		return fmt.Errorf("invalid unblock event payload: %w", err)
	}

	return bc.RemoveBlock(rel.BlockerID, rel.BlockedID)
}

// GetStats returns cache statistics
func (bc *BlockingCache) GetStats() (hits, misses uint64, hitRate float64) {
	hits = bc.hits.Load()
	misses = bc.misses.Load()
	total := hits + misses
	if total > 0 {
		hitRate = float64(hits) / float64(total) * 100
	}
	return
}

// recordHit increments cache hit counter
func (bc *BlockingCache) recordHit() {
	bc.hits.Add(1)
}

// recordMiss increments cache miss counter
func (bc *BlockingCache) recordMiss() {
	bc.misses.Add(1)
}

// PreloadBlocks preloads blocking relationships for a user from database
// Call this when user connects to WebSocket to warm up cache
func (bc *BlockingCache) PreloadBlocks(blockerID uuid.UUID, blockedIDs []uuid.UUID) {
	for _, blockedID := range blockedIDs {
		bc.cacheInMemory(blockerID, blockedID)
		
		// Also set in Redis
		redisKey := fmt.Sprintf(blockKeyFmt, blockerID, blockedID)
		bc.redisCache.Set(bc.ctx, redisKey, "1", bc.redisTTL)
	}

	bc.logger.WithFields(logrus.Fields{
		"blocker_id": blockerID,
		"count":      len(blockedIDs),
	}).Debug("Preloaded blocking relationships")
}

// ClearUserCache clears all cache entries for a specific user
func (bc *BlockingCache) ClearUserCache(userID uuid.UUID) {
	bc.memCache.Delete(userID.String())

	// Clear Redis pattern (blocker:userID:*)
	pattern := fmt.Sprintf("block:%s:*", userID)
	iter := bc.redisCache.Scan(bc.ctx, 0, pattern, 100).Iterator()
	for iter.Next(bc.ctx) {
		bc.redisCache.Del(bc.ctx, iter.Val())
	}
}
