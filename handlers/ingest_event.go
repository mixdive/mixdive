package handlers

import (
	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/queue"
	"github.com/mixdive/mixdive/store"
)

// IngestEvent accepts an event occurrence: stored and answered, processed
// by the next tick. The event is auto-registered on first receipt.
func IngestEvent(s *store.Store, q *queue.Queue) gin.HandlerFunc {
	return enqueue(s, q, "event")
}
