package worker

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
	"github.com/mixdive/mixdive/tools"
)

// timelinePayload is POST /ingest/timeline's body (docs/ingest-api.md).
type timelinePayload struct {
	Id          models.WireId `json:"id"`
	Kind        string        `json:"kind"`
	Title       string        `json:"title"`
	Description string        `json:"description"`
	Timestamp   string        `json:"timestamp"`
	Until       string        `json:"until"`
	AppVersion  string        `json:"app_version"`
	Link        string        `json:"link"`
}

// processTimeline writes a timeline entry a deploy script or CI pipeline
// sent: memory at once, attributed to the app whose key sent it. An id
// upserts — a pipeline re-sending the same deploy updates its entry, and a
// retried queue item lands on the same one — except that an entry a member
// dismissed stays dismissed.
func (w *Worker) processTimeline(ctx context.Context, sc store.Scope, item *models.QueueItem) error {
	var p timelinePayload
	if err := json.Unmarshal(item.Body, &p); err != nil {
		return errMalformed(err)
	}
	kind := strings.TrimSpace(p.Kind)
	if kind == "" {
		kind = models.TimelineRelease
	}
	known := false
	for _, k := range models.TimelineKinds {
		known = known || k == kind
	}
	if !known {
		return procErr("timeline kind must be one of " + strings.Join(models.TimelineKinds, ", "))
	}
	title := strings.TrimSpace(p.Title)
	if title == "" || utf8.RuneCountInString(title) > tools.MaxEntryTitle {
		return procErr("timeline title is required, at most 140 characters")
	}
	desc := strings.TrimSpace(p.Description)
	if utf8.RuneCountInString(desc) > tools.MaxEntryText {
		return procErr("timeline description is at most 2,000 characters")
	}
	at := item.ReceivedAt
	if p.Timestamp != "" {
		t, err := time.Parse(time.RFC3339, p.Timestamp)
		if err != nil {
			return procErr("timeline timestamp must be RFC 3339")
		}
		at = t
	}
	set := bson.M{
		"kind": kind, "title": title, "changed": desc, "at": at.UTC(),
		"apps": bson.A{item.AppId}, "updated_at": time.Now().UTC(),
	}
	unset := bson.M{}
	if p.Until != "" {
		u, err := time.Parse(time.RFC3339, p.Until)
		if err != nil || u.Before(at) {
			return procErr("timeline until must be RFC 3339, not before timestamp")
		}
		set["until"] = u.UTC()
	} else {
		unset["until"] = ""
	}
	version := strings.TrimSpace(p.AppVersion)
	if version == "" {
		version = item.AppVersion
	}
	if len(version) > 64 {
		return procErr("timeline app_version is at most 64 characters")
	}
	set["app_version"] = version
	if l := strings.TrimSpace(p.Link); l != "" {
		u, err := url.Parse(l)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || len(l) > 512 {
			return procErr("timeline link must be an http(s) address")
		}
		set["link"] = l
	} else {
		unset["link"] = ""
	}
	id := string(p.Id)
	if len(id) > 128 {
		return procErr("timeline id is at most 128 characters")
	}
	if id == "" {
		id = derivedId(item, 0)
	}
	update := bson.M{
		"$set": set,
		"$setOnInsert": bson.M{
			"source": models.SourceAPI, "status": models.EntryConfirmed,
			"author_name": "API", "created_at": time.Now().UTC(),
		},
	}
	if len(unset) > 0 {
		update["$unset"] = unset
	}
	if _, err := w.store.Data(sc).C(store.ColTimeline).UpdateOne(ctx,
		bson.M{"_id": sc.Id("api|" + id)}, update, options.Update().SetUpsert(true)); err != nil {
		return err
	}
	// The entry describes this version: a draft detected for it is done.
	return w.store.SettleDetectedVersion(ctx, sc, item.AppId, version)
}
