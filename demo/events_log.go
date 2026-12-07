package demo

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/models"
)

// eventsLogLimit mirrors the events module's firehose depth.
const eventsLogLimit = 50

// logRow renders one raw occurrence for the log tabs, names
// resolved; withEvent adds the event columns the firehose shows.
func (s *snapshot) logRow(c *gin.Context, o *models.Occurrence, withEvent bool) gin.H {
	props := o.Properties
	if props == nil {
		props = map[string]any{}
	}
	u := s.userMeta(o.UserId)
	row := gin.H{
		"user_id": o.UserId, "user_name": u.Name,
		"user_username": u.Username, "user_picture": pictureURL(c, u.Picture),
		"app_name": s.appName(o.AppId), "platform": o.Platform,
		"properties": props, "timestamp": o.Timestamp,
	}
	if withEvent {
		row["event_key"] = o.EventKey
		row["name"] = s.eventName(o.EventKey)
	}
	return row
}

// EventsLog serves the events screen's Log tab: the newest
// occurrences across every event.
func EventsLog() gin.HandlerFunc {
	return func(c *gin.Context) {
		s := snap(c)
		rows := make([]gin.H, 0, eventsLogLimit)
		for i := len(s.occs) - 1; i >= 0 && len(rows) < eventsLogLimit; i-- {
			rows = append(rows, s.logRow(c, &s.occs[i], true))
		}
		c.JSON(http.StatusOK, gin.H{"log": rows})
	}
}
