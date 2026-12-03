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

// IngestBatch accepts many independent items in one request
// (docs/ingest-api.md). Two envelopes:
// {"items": [<event or model record>, ...]} and the events-only
// {"events": [<event>, ...]}.
//
// A batch carries independent moments, so — unlike /ingest/track — it creates
// no relations between its items. That is the only behavioural difference
// between the two endpoints, and it is why this one splits the envelope while
// the other enqueues it whole.
//
// Key check, size check, split, store, 202. Items are not validated before storing — each becomes its own queue
// item, in array order, and malformed ones fail individually, visible on
// Settings → Logs. An unparseable envelope is stored whole so it fails
// visibly too — nothing acknowledged is ever silently lost.
func IngestBatch(s *store.Store, q *queue.Queue) gin.HandlerFunc {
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
		var envelope struct {
			Items     []json.RawMessage `json:"items"`
			Events    []json.RawMessage `json:"events"`
			DeviceId  models.WireId     `json:"device_id"`
			SessionId models.WireId     `json:"session_id"`
			Context   json.RawMessage   `json:"context"`
		}
		_ = json.Unmarshal(body, &envelope)
		// Envelope-level collection fields (device, session, context) ride
		// on every split queue item — the split is exactly why they must be
		// stamped here: unlike /ingest/track, the envelope itself is not
		// enqueued.
		meta := requestMeta(c)
		meta.DeviceId, meta.SessionId, meta.Context =
			string(envelope.DeviceId), string(envelope.SessionId), envelope.Context
		// "items" may mix events and model records, so its queue kind is the
		// generic one; "events" uses the event kind. Either
		// envelope is accepted, "items" first.
		kind, raw := "item", envelope.Items
		if len(raw) == 0 {
			kind, raw = "event", envelope.Events
		}
		if len(raw) == 0 {
			if !accept(c, q, "item", app, meta, [][]byte{body}) {
				return
			}
			c.JSON(http.StatusAccepted, gin.H{"queued": 1})
			return
		}
		bodies := make([][]byte, len(raw))
		for i, e := range raw {
			bodies[i] = e
		}
		if !accept(c, q, kind, app, meta, bodies) {
			return
		}
		c.JSON(http.StatusAccepted, gin.H{"queued": len(bodies)})
	}
}
