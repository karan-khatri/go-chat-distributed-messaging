package middleware

import (
	"context"
	"fmt"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

const blacklistKeyFmt = "auth:logout:%s"

// BlacklistCheckMiddleware rejects access tokens that were issued before the
// user's most recent logout. Must run after AuthMiddleware (needs user_id and
// token_iat in context). When Redis is unavailable the check is skipped so
// legitimate users are not locked out.
func BlacklistCheckMiddleware(redisClient *redis.Client) gin.HandlerFunc {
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

		key := fmt.Sprintf(blacklistKeyFmt, userID)
		val, err := redisClient.Get(context.Background(), key).Result()
		if err == redis.Nil {
			c.Next()
			return
		}
		if err != nil {
			// Redis error — fail open to avoid locking out legitimate users
			c.Next()
			return
		}

		logoutAt, err := strconv.ParseInt(val, 10, 64)
		if err != nil {
			c.Next()
			return
		}

		iat, ok := c.Get("token_iat")
		if !ok {
			c.Next()
			return
		}
		if tokenIat, ok := iat.(int64); ok && tokenIat <= logoutAt {
			c.JSON(http.StatusUnauthorized, gin.H{
				"error": gin.H{
					"code":    "TOKEN_REVOKED",
					"message": "Token has been revoked — please log in again",
				},
			})
			c.Abort()
			return
		}

		c.Next()
	}
}
