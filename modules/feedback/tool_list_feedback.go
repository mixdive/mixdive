package feedback

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/tools"
)

// listFeedbackTool lists the requests people posted on the portal.
func listFeedbackTool() tools.Tool {
	statusKeys := make([]string, 0, len(Statuses)+3)
	statusKeys = append(statusKeys, `"open"`, `"closed"`, `"all"`)
	for _, s := range Statuses {
		statusKeys = append(statusKeys, strconv.Quote(s.Key))
	}
	typeKeys := make([]string, 0, len(Types))
	for _, t := range Types {
		typeKeys = append(typeKeys, strconv.Quote(t.Key))
	}
	return tools.Tool{
		Name:   "list_feedback",
		Module: Key,
		Group:  models.ToolGroupAnalytics,
		Description: "Lists the requests the project's users posted on its feedback portal, with their votes and where each stands. " +
			"status is open (the default: backlog, evaluating, planned, in_progress), closed (done, cancelled), all, or one status. " +
			"query finds text in titles. sort is votes (the default) or newest. Returns up to limit requests (default 10, max 25) " +
			"with title, status, type, votes and the day posted, plus the number of matches and how many requests are open and closed. " +
			"Votes count people: one per person per request.",
		Schema: json.RawMessage(`{
		"type": "object",
		"additionalProperties": false,
		"properties": {
		"status": {"type": "string", "enum": [` + strings.Join(statusKeys, ",") + `]},
		"type": {"type": "string", "enum": [` + strings.Join(typeKeys, ",") + `]},
		"query": {"type": "string", "description": "Text to find in request titles."},
		"sort": {"type": "string", "enum": ["votes", "newest"]},
		"limit": {"type": "integer", "minimum": 1, "maximum": 25, "description": "How many requests to return (default 10)."}
		}
		}`),
		Run: runListFeedback,
	}
}

func runListFeedback(ctx context.Context, env tools.Env, input json.RawMessage) (*tools.Result, error) {
	var in struct {
		Status string `json:"status"`
		Type   string `json:"type"`
		Query  string `json:"query"`
		Sort   string `json:"sort"`
		Limit  int    `json:"limit"`
	}
	if err := tools.Decode(input, &in); err != nil {
		return nil, err
	}
	ctx, cancel := tools.WithTimeout(ctx)
	defer cancel()
	limit := in.Limit
	if limit <= 0 {
		limit = 10
	}
	if limit > tools.MaxRows {
		limit = tools.MaxRows
	}
	sort := "votes"
	if in.Sort == "newest" {
		sort = "new"
	}
	col := env.Data.C(colEntries)
	filter := entryFilter(in.Status, in.Type, in.Query)
	matches, err := col.CountDocuments(ctx, filter, options.Count().SetMaxTime(tools.QueryTimeout))
	if err != nil {
		return nil, errDatabase(err)
	}
	cur, err := col.Find(ctx, filter, options.Find().SetSort(entrySort(sort)).SetLimit(int64(limit)).
		SetProjection(bson.M{"body": 0, "author_id": 0}).SetMaxTime(tools.QueryTimeout))
	if err != nil {
		return nil, errDatabase(err)
	}
	var entries []Entry
	if err := cur.All(ctx, &entries); err != nil {
		return nil, errDatabase(err)
	}
	open, err := col.CountDocuments(ctx, bson.M{"status": bson.M{"$in": openStatuses()}}, options.Count().SetMaxTime(tools.QueryTimeout))
	if err != nil {
		return nil, errDatabase(err)
	}
	all, err := col.CountDocuments(ctx, bson.M{}, options.Count().SetMaxTime(tools.QueryTimeout))
	if err != nil {
		return nil, errDatabase(err)
	}
	rows := make([]map[string]any, 0, len(entries))
	table := make([][]string, 0, len(entries))
	for _, e := range entries {
		title := hidePrivate(e.Title)
		rows = append(rows, map[string]any{
			"id": e.Id, "title": title, "status": e.Status, "type": e.Type, "votes": e.Votes,
			"posted": e.CreatedAt.UTC().Format(tools.DayLayout),
		})
		table = append(table, []string{title, label(Statuses, e.Status), strconv.Itoa(e.Votes)})
	}
	return &tools.Result{
		Data: map[string]any{"matches": matches, "open": open, "closed": all - open, "requests": rows},
		Chart: &tools.Chart{
			Kind: tools.ChartTable, Title: "Feedback requests", Columns: []string{"Request", "Status", "Votes"},
			Rows: table, Link: "/feedback",
		},
	}, nil
}

// emailInText and phoneInText find contact details inside free text,
// which a tool never hands to a model.
var (
	emailInText = regexp.MustCompile(`[^\s@<>()"',;:]+@[^\s@<>()"',;:]+\.[A-Za-z]{2,}`)
	phoneInText = regexp.MustCompile(`(\+|00)[0-9][0-9 ().-]{6,}[0-9]`)
)

// hidePrivate replaces email addresses and phone numbers in text.
func hidePrivate(s string) string {
	s = emailInText.ReplaceAllString(s, "[email hidden]")
	return phoneInText.ReplaceAllString(s, "[phone hidden]")
}

func errDatabase(err error) error {
	return fmt.Errorf("the feedback could not be read (%v); try again", err)
}
