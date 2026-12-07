package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/ai"
	"github.com/mixdive/mixdive/ask"
	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/module"
	"github.com/mixdive/mixdive/store"
	"github.com/mixdive/mixdive/tools"
)

// MaxQuestionChars is the longest question Ask accepts.
const MaxQuestionChars = 2000

// AskSlots bounds how many answers one process writes at once.
type AskSlots chan struct{}

// NewAskSlots makes room for n concurrent answers.
func NewAskSlots(n int) AskSlots { return make(AskSlots, n) }

type askRequest struct {
	Question   string `json:"question"`
	FollowUpOf string `json:"follow_up_of"`
}

// Ask answers a question with the agent and streams its progress as
// Server-Sent Events: start, then text / tool / tool_done as they happen,
// then done (the stored question) or error. Everything runs inside this
// request: the tools on this server's database, the model through the
// provider the organization connected. The answer keeps running when the
// browser goes away, so it is saved and can be opened later.
func Ask(s *store.Store, reg *module.Registry, slots AskSlots) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req askRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "send a question"})
			return
		}
		req.Question = strings.TrimSpace(req.Question)
		if req.Question == "" || utf8.RuneCountInString(req.Question) > MaxQuestionChars {
			c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("a question is 1 to %d characters", MaxQuestionChars)})
			return
		}
		ctx := c.Request.Context()
		p := CurrentProject(c)
		settings, err := s.GetAISettings(ctx)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}

		send := startSSE(c)
		fail := func(code, msg string) { send("error", gin.H{"code": code, "message": msg}) }
		if !AIConfigured(settings) {
			fail("not_configured", "No AI provider is connected yet. An owner or admin connects one under Settings → AI.")
			return
		}
		if settings.MonthlyLimitUSD > 0 {
			u, err := s.AIUsageOf(ctx, store.MonthKey(time.Now()))
			if err == nil && u.USD >= settings.MonthlyLimitUSD {
				fail("limit_reached", fmt.Sprintf("This month's AI spending limit of $%.2f is reached. An owner or admin can raise it under Settings → AI.", settings.MonthlyLimitUSD))
				return
			}
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			fail("busy", "Mixdive is answering other questions right now. Try again in a moment.")
			return
		}
		provider, err := ai.New(AISettingsOf(settings), nil)
		if err != nil {
			fail("provider_error", err.Error())
			return
		}

		acct := CurrentUser(c)
		data := Data(c, s)
		q := models.Question{
			Id: models.NewId(), AccountId: acct.Id, AccountName: acct.Name,
			Text: req.Question, Status: models.QuestionRunning, Results: []models.QuestionResult{},
			Provider: settings.Provider, Model: settings.Model, CreatedAt: time.Now().UTC(),
		}
		history, prev := followUpHistory(ctx, data, req.FollowUpOf)
		q.FollowUpOf = prev
		if _, err := data.C(store.ColQuestions).InsertOne(ctx, q); err != nil {
			fail("failed", "database unavailable")
			return
		}
		send("start", gin.H{"id": q.Id, "provider": q.Provider, "model": q.Model})

		var titles []string
		for _, m := range reg.All() {
			if p.ModuleEnabled(m.Key) {
				titles = append(titles, m.Title)
			}
		}
		env := ToolEnv(s, p, tools.Actor{Id: acct.Id, Name: acct.Name}, models.SourceAsk, true)
		budget := tools.MaxProposalsPerRun
		env.ProposalBudget = &budget
		run := &ask.Run{
			Provider: provider, Tools: OfferedTools(reg, p), Env: env,
			ProjectName: p.Name, Modules: titles, Limits: ask.DefaultLimits, History: history,
			Knowledge: confirmedKnowledgeText(ctx, s, p), Cost: AICost(settings),
		}
		// Detached from the request: closing the tab must not waste an
		// answer that is already being paid for.
		runCtx := context.WithoutCancel(ctx)
		start := time.Now()
		out, err := run.Answer(runCtx, req.Question, func(e ask.Event) {
			switch e.Type {
			case ask.EventText:
				send("text", gin.H{"text": e.Text})
			case ask.EventTool:
				send("tool", gin.H{"result_id": e.ResultId, "name": e.Tool, "input": e.Input})
			case ask.EventToolDone:
				send("tool_done", gin.H{"result_id": e.ResultId, "name": e.Tool, "ms": e.Ms, "error": e.Error, "chart": e.Chart})
			}
		})
		q.DurationMs = time.Since(start).Milliseconds()
		if out != nil {
			q.Answer, q.Results, q.Steps = out.Answer, out.Results, out.Steps
			q.InputTokens, q.OutputTokens = out.Usage.InputTokens, out.Usage.OutputTokens
			if out.Model != "" {
				q.Model = out.Model
			}
			if out.CostKnown {
				usd := out.CostUSD
				q.CostUSD = &usd
			}
		}
		code := ""
		if err != nil {
			q.Status, q.Error = models.QuestionError, askErrorMessage(err)
			code = "failed"
			var apiErr *ai.APIError
			if errors.As(err, &apiErr) {
				code = "provider_error"
			} else if strings.Contains(err.Error(), "took longer") {
				code = "timeout"
			}
		} else {
			q.Status = models.QuestionDone
		}
		if q.Results == nil {
			q.Results = []models.QuestionResult{}
		}
		saveCtx, cancel := context.WithTimeout(runCtx, 10*time.Second)
		defer cancel()
		if out != nil && (out.Usage.InputTokens > 0 || out.Usage.OutputTokens > 0) {
			_ = s.RecordAIUsage(saveCtx, q.CreatedAt, q.InputTokens, q.OutputTokens, q.CostUSD)
		}
		if _, err := data.C(store.ColQuestions).ReplaceOne(saveCtx, bson.M{"_id": q.Id}, q); err != nil {
			fail("failed", "the answer could not be saved")
			return
		}
		if code != "" {
			fail(code, q.Error)
			return
		}
		send("done", QuestionJSON(&q))
	}
}

// askErrorMessage words an agent failure for the person who asked.
func askErrorMessage(err error) string {
	var apiErr *ai.APIError
	if errors.As(err, &apiErr) {
		switch {
		case apiErr.Status == 401 || apiErr.Status == 403:
			return "The AI provider refused the API key. An owner or admin can check it under Settings → AI. (" + apiErr.Error() + ")"
		case apiErr.Status == 429:
			return "The AI provider is rate limiting this key. Try again in a minute. (" + apiErr.Error() + ")"
		case apiErr.Status == 0:
			return "The AI provider could not be reached. (" + apiErr.Error() + ")"
		}
		return apiErr.Error()
	}
	return err.Error()
}

// followUpHistory loads the conversation a follow-up continues: up to four
// earlier answered questions, oldest first, as plain text.
func followUpHistory(ctx context.Context, d *store.ProjectData, id string) ([]ai.Message, string) {
	if id == "" {
		return nil, ""
	}
	var chain []models.Question
	for next := id; next != "" && len(chain) < 4; {
		var q models.Question
		if err := d.C(store.ColQuestions).FindOne(ctx, bson.M{"_id": next}).Decode(&q); err != nil {
			break
		}
		if q.Status == models.QuestionDone {
			chain = append(chain, q)
		}
		next = q.FollowUpOf
	}
	if len(chain) == 0 {
		return nil, ""
	}
	var msgs []ai.Message
	for i := len(chain) - 1; i >= 0; i-- {
		msgs = append(msgs,
			ai.Message{Role: ai.RoleUser, Text: chain[i].Text},
			ai.Message{Role: ai.RoleAssistant, Text: ask.StripMarkers(chain[i].Answer)})
	}
	return msgs, id
}

// startSSE switches the response to a Server-Sent Events stream and
// returns its writer. Writes after the browser has gone are dropped.
func startSSE(c *gin.Context) func(event string, v any) {
	h := c.Writer.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Accel-Buffering", "no")
	c.Writer.WriteHeader(http.StatusOK)
	c.Writer.Flush()
	return func(event string, v any) {
		b, err := json.Marshal(v)
		if err != nil {
			return
		}
		fmt.Fprintf(c.Writer, "event: %s\ndata: %s\n\n", event, b)
		c.Writer.Flush()
	}
}
