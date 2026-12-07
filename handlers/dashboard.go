package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/module"
	"github.com/mixdive/mixdive/store"
	"github.com/mixdive/mixdive/tools"
)

// Dashboard answers the project's dashboard: every pinned card, each
// re-run now with the tool and input it was pinned with, so the numbers
// are today's. No AI is involved: the dashboard works without a key. A
// card whose module was turned off, or whose tool fails, says so instead
// of drawing. Any member of the project.
func Dashboard(s *store.Store, reg *module.Registry) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		cur, err := Data(c, s).C(store.ColPins).Find(ctx, bson.M{}, options.Find().
			SetSort(bson.D{{Key: "position", Value: 1}, {Key: "_id", Value: 1}}).SetLimit(models.MaxPins))
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		var pins []models.Pin
		if err := cur.All(ctx, &pins); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		p := CurrentProject(c)
		acct := CurrentUser(c)
		env := ToolEnv(s, p, tools.Actor{Id: acct.Id, Name: acct.Name}, models.SourceAsk, false)
		offered := OfferedTools(reg, p)
		cards := make([]gin.H, len(pins))
		var wg sync.WaitGroup
		sem := make(chan struct{}, 4)
		for i := range pins {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				cards[i] = PinCardJSON(&pins[i], runPin(ctx, env, offered, &pins[i]))
			}(i)
		}
		wg.Wait()
		c.JSON(http.StatusOK, gin.H{"cards": cards, "at": time.Now().UTC()})
	}
}

// PinResult is one re-run of a pinned card.
type PinResult struct {
	Chart *models.Chart
	Error string
}

func runPin(ctx context.Context, env tools.Env, offered []tools.Tool, p *models.Pin) PinResult {
	t, ok := tools.Find(offered, p.Tool)
	if !ok || p.Tool == "propose_entry" {
		return PinResult{Error: "This card's data is not available: its module is turned off."}
	}
	res, err := safeToolRun(ctx, t, env, json.RawMessage(p.Input))
	if err != nil {
		return PinResult{Error: err.Error()}
	}
	if res == nil || res.Chart == nil {
		return PinResult{Error: "Nothing to draw for this range yet."}
	}
	return PinResult{Chart: res.Chart}
}

// safeToolRun turns a panicking tool into an error.
func safeToolRun(ctx context.Context, t tools.Tool, env tools.Env, input json.RawMessage) (res *tools.Result, err error) {
	defer func() {
		if p := recover(); p != nil {
			res, err = nil, errToolFailed
		}
	}()
	return t.Run(ctx, env, input)
}

// PinCardJSON is one dashboard card, shared with the demo.
func PinCardJSON(p *models.Pin, r PinResult) gin.H {
	input := json.RawMessage(p.Input)
	if !json.Valid(input) {
		input = json.RawMessage("{}")
	}
	return gin.H{
		"id": p.Id, "title": p.Title, "tool": p.Tool, "input": input,
		"question_id": p.QuestionId, "account_name": p.AccountName, "created_at": p.CreatedAt,
		"chart": r.Chart, "error": r.Error,
	}
}

// NewPinResult builds a card's result outside this package (the demo).
func NewPinResult(chart *models.Chart, errMsg string) PinResult {
	return PinResult{Chart: chart, Error: errMsg}
}
