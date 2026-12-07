package handlers

import (
	"io"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/queue"
	"github.com/mixdive/mixdive/store"
)

// IngestTimeline receives a timeline entry from a deploy script or a CI
// pipeline (docs/ingest-api.md: POST /ingest/timeline): key check, size
// check, store, 202 — the minute tick writes the entry. Only a backend or
// "other" app's key may write the timeline: a web or mobile key ships
// inside a client anyone can read, and the timeline is the team's own
// record.
func IngestTimeline(s *store.Store, q *queue.Queue) gin.HandlerFunc {
	return func(c *gin.Context) {
		app := resolveApp(s, c)
		if app == nil {
			return
		}
		if app.Platform != models.PlatformBackend && app.Platform != models.PlatformOther {
			c.JSON(http.StatusForbidden, gin.H{"error": "timeline entries need the key of a backend or other app"})
			return
		}
		body, err := io.ReadAll(io.LimitReader(c.Request.Body, MaxBodyBytes+1))
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "unreadable body"})
			return
		}
		if int64(len(body)) > MaxBodyBytes {
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "payload too large"})
			return
		}
		if !accept(c, q, "timeline", app, requestMeta(c), [][]byte{body}) {
			return
		}
		c.JSON(http.StatusAccepted, gin.H{"queued": true})
	}
}
