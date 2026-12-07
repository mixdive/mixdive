package handlers

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

// Home answers the Ask screen around the question box: today's numbers,
// what waits for a member (versions to describe, proposals to confirm),
// questions to start from, and the team's recent questions. Every figure
// is read from the aggregates the screens already use; no AI is involved,
// so it fills in without a key. Any member of the project.
func Home(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		p := CurrentProject(c)
		d := Data(c, s)
		a, err := s.GetAISettings(ctx)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		m, err := s.GetMCPSettings(ctx)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		today, err := homeToday(ctx, d, p, time.Now().UTC())
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		var versions []models.TimelineEntry
		cur, err := d.C(store.ColTimeline).Find(ctx, bson.M{"status": models.EntryNeedsDescription},
			options.Find().SetSort(bson.D{{Key: "at", Value: -1}}).SetLimit(3))
		if err == nil {
			err = cur.All(ctx, &versions)
		}
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		proposals, err := d.C(store.ColKnowledge).CountDocuments(ctx, bson.M{"status": models.EntryProposed})
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		tproposals, err := d.C(store.ColTimeline).CountDocuments(ctx, bson.M{"status": models.EntryProposed})
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		var recent []models.Question
		qc, err := d.C(store.ColQuestions).Find(ctx, bson.M{}, options.Find().
			SetSort(bson.D{{Key: "created_at", Value: -1}}).SetLimit(8).
			SetProjection(bson.M{"text": 1, "account_name": 1, "created_at": 1, "status": 1}))
		if err == nil {
			err = qc.All(ctx, &recent)
		}
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"ai":    AIStatusJSON(a, !m.Disabled, false),
			"today": today,
			"waiting": gin.H{
				"versions":            TimelineEntriesJSON(versions),
				"knowledge_proposals": proposals,
				"timeline_proposals":  tproposals,
			},
			"suggestions": homeSuggestions(today, versions),
			"recent":      QuestionSummaries(recent),
		})
	}
}

// HomeToday is the "Today" row: each figure is nil when its module is
// off, so the console leaves its tile out.
type HomeToday struct {
	Day          string   `json:"day"`
	Events       int64    `json:"events"`
	Visitors     *int64   `json:"visitors"`
	SignUps      *int64   `json:"sign_ups"`
	SignUpsUsual *float64 `json:"sign_ups_usual"` // a day's average over the 28 days before today
	PeopleWeek   *int64   `json:"people_week"`    // people seen in the last 7 days
}

func homeToday(ctx context.Context, d *store.ProjectData, p *models.Project, now time.Time) (HomeToday, error) {
	day := now.Truncate(24 * time.Hour)
	t := HomeToday{Day: DayKey(day)}
	if p.ModuleEnabled("events") {
		sum := func(filter bson.M) (int64, error) {
			cur, err := d.C(store.ColAggDaily).Aggregate(ctx, bson.A{
				bson.M{"$match": filter},
				bson.M{"$group": bson.M{"_id": nil, "n": bson.M{"$sum": "$count"}}},
			})
			if err != nil {
				return 0, err
			}
			var rows []struct {
				N int64 `bson:"n"`
			}
			if err := cur.All(ctx, &rows); err != nil || len(rows) == 0 {
				return 0, err
			}
			return rows[0].N, nil
		}
		var err error
		if t.Events, err = sum(bson.M{"day": t.Day, "event_key": bson.M{"$ne": "session_end"}}); err != nil {
			return t, err
		}
		signups, err := sum(bson.M{"day": t.Day, "event_key": "sign_up"})
		if err != nil {
			return t, err
		}
		before, err := sum(bson.M{"day": bson.M{"$gte": DayKey(day.AddDate(0, 0, -28)), "$lt": t.Day}, "event_key": "sign_up"})
		if err != nil {
			return t, err
		}
		if signups > 0 || before > 0 {
			usual := float64(before) / 28
			t.SignUps, t.SignUpsUsual = &signups, &usual
		}
	}
	if p.ModuleEnabled("web") {
		var row struct {
			Visitors int64 `bson:"visitors"`
		}
		err := d.C(store.ColAggVisitors).FindOne(ctx, bson.M{"day": t.Day}).Decode(&row)
		if err != nil && !errors.Is(err, mongo.ErrNoDocuments) {
			return t, err
		}
		t.Visitors = &row.Visitors
	}
	if p.ModuleEnabled("users") {
		n, err := d.C(store.ColUsers).CountDocuments(ctx, bson.M{"last_seen": bson.M{"$gte": now.Add(-7 * 24 * time.Hour)}, "deleting": bson.M{"$ne": true}})
		if err != nil {
			return t, err
		}
		t.PeopleWeek = &n
	}
	return t, nil
}

// homeSuggestions are questions to start from, chosen from what the
// project collects.
func homeSuggestions(t HomeToday, versions []models.TimelineEntry) []string {
	out := []string{}
	if t.SignUps != nil {
		out = append(out, "Why did sign-ups change this week?")
	}
	for _, v := range versions {
		if v.AppVersion != "" && len(out) < 2 {
			out = append(out, "What changed after version "+v.AppVersion+" shipped?")
		}
	}
	if t.Events > 0 || t.SignUps != nil {
		out = append(out, "Which events grew the most in the last 30 days?")
	}
	if t.Visitors != nil {
		out = append(out, "Where do this month's visitors come from?")
	}
	if t.PeopleWeek != nil {
		out = append(out, "Who are our most active people this month?")
	}
	if len(out) == 0 {
		out = append(out, "What does this project collect so far?")
	}
	if len(out) > 4 {
		out = out[:4]
	}
	return out
}
