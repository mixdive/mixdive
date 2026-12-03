package handlers

import (
	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/queue"
	"github.com/mixdive/mixdive/store"
)

// IngestUser accepts user data: stored and answered, processed by the next
// tick. The user id is always client-supplied (typically a UUID).
func IngestUser(s *store.Store, q *queue.Queue) gin.HandlerFunc {
	return enqueue(s, q, "user")
}
