package handlers

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/queue"
	"github.com/mixdive/mixdive/store"
)

// IngestTrack accepts every fact belonging to one moment in a single call
// (docs/ingest-api.md): {"items": [<event or model record>, ...]}.
//
// Unlike /ingest/batch, the envelope is enqueued whole, as one queue item.
// That is what makes the same-call relation possible: the worker sees the
// items together and relates each event to each model record without either
// naming the other. Splitting here would lose that grouping forever.
//
// Key check, size check, store, 202. The only parsing before storing is counting the items for the response — the
// same envelope peek IngestBatch performs. Items are validated when they
// are processed, where a malformed one fails visibly on Settings → Logs
// without taking its siblings down with it.
func IngestTrack(s *store.Store, q *queue.Queue) gin.HandlerFunc {
	return func(c *gin.Context) {
		app := resolveApp(s, c)
		if app == nil {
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
		// Count the items for an honest {"queued": n}. An envelope that does
		// not parse is still enqueued whole so it fails visibly — nothing
		// acknowledged is ever silently lost. The same single Unmarshal also
		// lifts the envelope-level collection fields (device, session,
		// context) — no extra parsing pass.
		queued := 1
		var envelope struct {
			Items     []json.RawMessage `json:"items"`
			DeviceId  models.WireId     `json:"device_id"`
			SessionId models.WireId     `json:"session_id"`
			Context   json.RawMessage   `json:"context"`
		}
		meta := requestMeta(c)
		if err := json.Unmarshal(body, &envelope); err == nil {
			if len(envelope.Items) > 0 {
				queued = len(envelope.Items)
			}
			meta.DeviceId, meta.SessionId, meta.Context =
				string(envelope.DeviceId), string(envelope.SessionId), envelope.Context
		}
		if !accept(c, q, "track", app, meta, [][]byte{body}) {
			return
		}
		c.JSON(http.StatusAccepted, gin.H{"queued": queued})
	}
}
