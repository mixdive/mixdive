package handlers

import (
	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/queue"
	"github.com/mixdive/mixdive/store"
)

// IngestEntity accepts one model record (docs/ingest-api.md): stored and
// answered, processed by the next tick. The generalized /ingest/user, for
// migrations and nightly syncs. The model is auto-registered by the worker on first receipt
// and the entity id, like every client-supplied id, is optional.
func IngestEntity(s *store.Store, q *queue.Queue) gin.HandlerFunc {
	return enqueue(s, q, "entity")
}
