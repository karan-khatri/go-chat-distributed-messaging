package middleware

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

// UserRateLimitMiddleware limits authenticated requests per user using Redis.
// limit is the maximum number of requests allowed per minute per user.
// Falls back to allowing requests when Redis is unavailable.
func UserRateLimitMiddleware(redisClient *redis.Client, limit int64) gin.HandlerFunc {
	return func(c *gin.Context) {
		if redisClient == nil {
			c.Next()
			return
		}

		userID, exists := c.Get("user_id")
		if !exists {
			c.Next()
			return
		}

		minute := time.Now().UTC().Truncate(time.Minute).Unix()
		key := fmt.Sprintf("rate:user:%s:%d", userID, minute)

		count, err := redisClient.Incr(context.Background(), key).Result()
		if err != nil {
			// Redis error — fail open
			c.Next()
			return
		}
		if count == 1 {
			redisClient.Expire(context.Background(), key, 2*time.Minute)
		}

		if count > limit {
			c.JSON(http.StatusTooManyRequests, gin.H{
				"error": gin.H{
					"code":    "RATE_LIMITED",
					"message": "Too many requests — please slow down",
				},
			})
			c.Abort()
			return
		}

		c.Next()
	}
}
