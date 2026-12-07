package demo

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/models"
)

// Ask in the demo: no model is called and no key exists, so the suggested
// questions carry answers prepared in advance. Their text is written once;
// every number in it and every evidence card is computed from the sample's
// snapshot, the same way the other screens compute theirs, so an answer
// always agrees with the Events and Web screens next to it.

// ReadOnlyAskMessage answers a question the demo has no prepared answer
// for.
const ReadOnlyAskMessage = "This demo answers the suggested questions, prepared in advance. On your own server, Ask answers anything with the AI provider you connect."

// preparedQuestion is one suggested question and how its answer is built.
type preparedQuestion struct {
	id, text, asker string
	askedDaysAgo    int
	askedHour       int
	answer          func(s *snapshot) (string, []models.QuestionResult)
}

var prepared = []preparedQuestion{
	{id: "demo-q-revenue", text: "How did revenue change over the last 30 days?", asker: "Priya Natarajan",
		askedDaysAgo: 0, askedHour: 9, answer: answerRevenue},
	{id: "demo-q-countries", text: "Which countries bring the most revenue this month?", asker: "Sam Okafor",
		askedDaysAgo: 1, askedHour: 15, answer: answerCountries},
	{id: "demo-q-sources", text: "Where do this month's visitors come from?", asker: "Jordan Lee",
		askedDaysAgo: 3, askedHour: 11, answer: answerSources},
}

// question builds a prepared question's stored form from the snapshot.
func (s *snapshot) question(p preparedQuestion) models.Question {
	text, results := p.answer(s)
	at := s.memoryDay(p.askedDaysAgo, p.askedHour)
	if at.After(s.now) {
		at = s.now.Add(-20 * time.Minute)
	}
	return models.Question{
		Id: p.id, AccountName: p.asker, Text: p.text, Answer: text, Results: results,
		Status: models.QuestionDone, Provider: "demo", Model: "prepared in advance",
		Steps: len(results) + 1, DurationMs: int64(900 * (len(results) + 1)), CreatedAt: at,
	}
}

// questions are the prepared questions, newest first; none for a project
// nothing was sent to.
func (s *snapshot) questions() []models.Question {
	if !s.hasSample() {
		return nil
	}
	out := make([]models.Question, 0, len(prepared))
	for _, p := range prepared {
		out = append(out, s.question(p))
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out
}

// revenueByDay is order_completed's sum measure per day over [from, to).
func (s *snapshot) revenueByDay(from time.Time, days int) []float64 {
	out := make([]float64, days)
	ev := s.events[evOrderCompleted]
	if ev == nil {
		return out
	}
	for i := 0; i < days; i++ {
		if b := ev.daily[from.AddDate(0, 0, i).Format("2006-01-02")]; b != nil {
			out[i] = math.Round(b.sum*100) / 100
		}
	}
	return out
}

func sum(v []float64) float64 {
	t := 0.0
	for _, x := range v {
		t += x
	}
	return t
}

func usd(v float64) string {
	return "$" + itoa(int64(math.Round(v)))
}

func pct(a, b float64) (float64, string) {
	if b == 0 {
		return 0, "flat"
	}
	p := (a - b) / b * 100
	switch {
	case p >= 0.5:
		return p, fmt.Sprintf("up %.0f%%", p)
	case p <= -0.5:
		return p, fmt.Sprintf("down %.0f%%", -p)
	}
	return p, "flat"
}

func answerRevenue(s *snapshot) (string, []models.QuestionResult) {
	today := s.now.UTC().Truncate(24 * time.Hour)
	from := today.AddDate(0, 0, -29)
	cur := s.revenueByDay(from, 30)
	prev := s.revenueByDay(from.AddDate(0, 0, -30), 30)
	labels := make([]string, 30)
	best, bestDay := 0.0, ""
	for i := range labels {
		d := from.AddDate(0, 0, i)
		labels[i] = d.Format("2006-01-02")
		if i < 29 && cur[i] > best {
			best, bestDay = cur[i], d.Format("Monday, Jan 2")
		}
	}
	total, before := sum(cur), sum(prev)
	_, change := pct(total, before)
	r1 := models.QuestionResult{Id: "r1", Tool: "query_events",
		Input: `{"events":["order_completed"],"measure":"sum","granularity":"day","days":30,"compare":"previous_period"}`,
		Ms:    412, Chart: &models.Chart{Kind: "line", Title: "Revenue per day, last 30 days", Unit: "USD", Labels: labels,
			Series: []models.ChartSeries{{Name: "Revenue", Values: cur}, {Name: "The 30 days before", Values: prev}},
			Link:   "/events/" + evOrderCompleted}}
	var ctx []string
	var rows [][]string
	for _, e := range s.timeline() {
		if e.Status != models.EntryConfirmed || e.At.Before(from.AddDate(0, 0, -1)) && (e.Until == nil || e.Until.Before(from)) {
			continue
		}
		rows = append(rows, []string{e.At.Format("2006-01-02"), e.Kind, e.Title})
		if e.Kind == models.TimelineCampaign || e.Kind == models.TimelineIncident || e.Kind == models.TimelinePricing {
			ctx = append(ctx, fmt.Sprintf("%s (%s)", e.Title, e.At.Format("Jan 2")))
		}
	}
	r2 := models.QuestionResult{Id: "r2", Tool: "timeline", Input: `{"days":30}`, Ms: 38,
		Chart: &models.Chart{Kind: "table", Title: "Timeline, last 30 days", Columns: []string{"Day", "Kind", "What happened"}, Rows: rows}}
	var b strings.Builder
	fmt.Fprintf(&b, "Revenue is **%s** over the last 30 days: %s against %s in the 30 days before.\n\n", change, usd(total), usd(before))
	fmt.Fprintf(&b, "- A day brought in %s on average. The best full day was %s, with %s.\n", usd(total/30), bestDay, usd(best))
	if len(ctx) > 0 {
		fmt.Fprintf(&b, "- The timeline has %s in this period. Before crediting any of them, compare the days they ran with the days around them; this answer does not test that.\n", strings.Join(ctx, ", "))
	}
	b.WriteString("- Revenue here is the sum of completed orders, in US dollars, as the team's preference says.\n\n[[r1]]\n\n[[r2]]\n\nDays are UTC days, and today is still in progress.")
	return b.String(), []models.QuestionResult{
		{Id: "r0", Tool: "get_project", Input: "{}", Ms: 21}, r1, r2,
	}
}

func answerCountries(s *snapshot) (string, []models.QuestionResult) {
	today := s.now.UTC().Truncate(24 * time.Hour)
	from := today.AddDate(0, 0, -29)
	byCountry := map[string]float64{}
	if ev := s.events[evOrderCompleted]; ev != nil {
		for _, i := range s.sliceRange(ev.occ, from, time.Time{}) {
			o := &s.occs[i]
			c, _ := o.Properties["shipping_country"].(string)
			if c == "" {
				c = "unknown"
			}
			byCountry[c] += o.Sum
		}
	}
	type row struct {
		k string
		v float64
	}
	var rows []row
	total := 0.0
	for k, v := range byCountry {
		rows = append(rows, row{k, v})
		total += v
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].v > rows[j].v || rows[i].v == rows[j].v && rows[i].k < rows[j].k })
	if len(rows) > 8 {
		rows = rows[:8]
	}
	chart := &models.Chart{Kind: "bar", Title: "Revenue by shipping country, last 30 days", Unit: "USD",
		Series: []models.ChartSeries{{Name: "Revenue"}}}
	for _, r := range rows {
		chart.Labels = append(chart.Labels, r.k)
		chart.Series[0].Values = append(chart.Series[0].Values, math.Round(r.v))
	}
	r1 := models.QuestionResult{Id: "r1", Tool: "query_events",
		Input: `{"events":["order_completed"],"measure":"sum","days":30,"breakdown":"property:shipping_country"}`,
		Ms:    286, Chart: chart}
	var b strings.Builder
	if len(rows) == 0 || total == 0 {
		b.WriteString("No completed order carries a shipping country in the last 30 days, so revenue cannot be split by country yet.")
		return b.String(), []models.QuestionResult{r1}
	}
	fmt.Fprintf(&b, "**%s** brings the most revenue over the last 30 days: %s of %s, %.0f%% of the total.\n\n", rows[0].k, usd(rows[0].v), usd(total), rows[0].v/total*100)
	for _, r := range rows[1:min(len(rows), 4)] {
		fmt.Fprintf(&b, "- %s: %s (%.0f%%)\n", r.k, usd(r.v), r.v/total*100)
	}
	b.WriteString("\nThe country is the one the order ships to.\n\n[[r1]]")
	return b.String(), []models.QuestionResult{{Id: "r0", Tool: "describe_event", Input: `{"event":"order_completed","days":30}`, Ms: 133}, r1}
}

func answerSources(s *snapshot) (string, []models.QuestionResult) {
	today := s.now.UTC().Truncate(24 * time.Hour)
	from := today.AddDate(0, 0, -29)
	by := map[string]int64{}
	var total int64
	for _, ss := range s.sessions {
		if ss.def.Started.Before(from) || ss.def.Started.After(s.now) {
			continue
		}
		src := ss.def.UtmSource
		if src == "" {
			src = ss.def.ReferrerDomain
		}
		if src == "" {
			src = "direct"
		}
		by[src]++
		total++
	}
	type row struct {
		k string
		v int64
	}
	var rows []row
	for k, v := range by {
		rows = append(rows, row{k, v})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].v > rows[j].v || rows[i].v == rows[j].v && rows[i].k < rows[j].k })
	if len(rows) > 8 {
		rows = rows[:8]
	}
	chart := &models.Chart{Kind: "bar", Title: "Sessions by source, last 30 days", Unit: "sessions",
		Series: []models.ChartSeries{{Name: "Sessions"}}, Link: "/visitors"}
	for _, r := range rows {
		chart.Labels = append(chart.Labels, r.k)
		chart.Series[0].Values = append(chart.Series[0].Values, float64(r.v))
	}
	r1 := models.QuestionResult{Id: "r1", Tool: "web_breakdown", Input: `{"dimension":"utm_source","days":30}`, Ms: 244, Chart: chart}
	var b strings.Builder
	if total == 0 {
		b.WriteString("No visit was recorded in the last 30 days.")
		return b.String(), []models.QuestionResult{r1}
	}
	fmt.Fprintf(&b, "**%s** brings the most visits: %s of %s sessions in the last 30 days (%.0f%%).\n\n", rows[0].k, itoa(rows[0].v), itoa(total), float64(rows[0].v)/float64(total)*100)
	for _, r := range rows[1:min(len(rows), 5)] {
		fmt.Fprintf(&b, "- %s: %s sessions (%.0f%%)\n", r.k, itoa(r.v), float64(r.v)/float64(total)*100)
	}
	b.WriteString("\nA session's source is its campaign source when the link carried one, else the site that referred it; \"direct\" had neither.\n\n[[r1]]")
	return b.String(), []models.QuestionResult{
		{Id: "r0", Tool: "web_traffic", Input: `{"days":30}`, Ms: 198}, r1,
		{Id: "r2", Tool: "web_breakdown", Input: `{"dimension":"referrer","days":30}`, Ms: 231},
	}
}

// Ask streams a prepared answer the way the real Ask streams a written one,
// and refuses any other question.
func Ask() gin.HandlerFunc {
	return func(c *gin.Context) {
		var req struct {
			Question string `json:"question"`
		}
		_ = c.ShouldBindJSON(&req)
		s := snap(c)
		var p *preparedQuestion
		for i := range prepared {
			if strings.EqualFold(strings.TrimSpace(req.Question), prepared[i].text) && s.hasSample() {
				p = &prepared[i]
			}
		}
		if p == nil {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": ReadOnlyAskMessage, "demo": true})
			return
		}
		q := s.question(*p)
		q.CreatedAt = time.Now().UTC()
		h := c.Writer.Header()
		h.Set("Content-Type", "text/event-stream")
		h.Set("Cache-Control", "no-cache")
		h.Set("X-Accel-Buffering", "no")
		c.Writer.WriteHeader(http.StatusOK)
		send := func(event string, v any) {
			b, _ := json.Marshal(v)
			fmt.Fprintf(c.Writer, "event: %s\ndata: %s\n\n", event, b)
			c.Writer.Flush()
		}
		pause := func(d time.Duration) {
			select {
			case <-time.After(d):
			case <-c.Request.Context().Done():
			}
		}
		send("start", gin.H{"id": q.Id, "provider": q.Provider, "model": q.Model})
		for _, r := range q.Results {
			send("tool", gin.H{"result_id": r.Id, "name": r.Tool, "input": json.RawMessage(r.Input)})
			pause(350 * time.Millisecond)
			send("tool_done", gin.H{"result_id": r.Id, "name": r.Tool, "ms": r.Ms, "error": "", "chart": r.Chart})
		}
		for _, w := range strings.SplitAfter(q.Answer, " ") {
			send("text", gin.H{"text": w})
			pause(12 * time.Millisecond)
		}
		send("done", handlers.QuestionJSON(&q))
	}
}

// QuestionsList serves the team's recent questions: the prepared ones.
func QuestionsList() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"questions": handlers.QuestionSummaries(snap(c).questions())})
	}
}

// QuestionGet serves one prepared answer.
func QuestionGet() gin.HandlerFunc {
	return func(c *gin.Context) {
		for _, q := range snap(c).questions() {
			if q.Id == c.Param("id") {
				c.JSON(http.StatusOK, handlers.QuestionJSON(&q))
				return
			}
		}
		handlers.NotFound(c)
	}
}

// Dashboard serves the sample's pinned cards, drawn from the snapshot.
func Dashboard() gin.HandlerFunc {
	return func(c *gin.Context) {
		s := snap(c)
		cards := []gin.H{}
		if s.hasSample() {
			byId := map[string]models.Question{}
			for _, q := range s.questions() {
				byId[q.Id] = q
			}
			pin := func(id, title, qid, rid, by string) {
				q := byId[qid]
				for _, r := range q.Results {
					if r.Id == rid && r.Chart != nil {
						p := models.Pin{Id: id, Title: title, Tool: r.Tool, Input: r.Input, QuestionId: qid,
							AccountName: by, CreatedAt: q.CreatedAt}
						cards = append(cards, handlers.PinCardJSON(&p, handlers.PinResult{Chart: r.Chart}))
					}
				}
			}
			pin("demo-pin-revenue", "Revenue per day", "demo-q-revenue", "r1", "Priya Natarajan")
			pin("demo-pin-sources", "Where visits come from", "demo-q-sources", "r1", "Jordan Lee")
			pin("demo-pin-countries", "Revenue by country", "demo-q-countries", "r1", "Sam Okafor")
		}
		c.JSON(http.StatusOK, gin.H{"cards": cards, "at": s.now})
	}
}

// Home serves the Ask screen's surroundings from the snapshot.
func Home() gin.HandlerFunc {
	return func(c *gin.Context) {
		s := snap(c)
		day := s.now.UTC().Truncate(24 * time.Hour)
		key := day.Format("2006-01-02")
		t := handlers.HomeToday{Day: key}
		var signups, before int64
		for _, ev := range s.eventList {
			if ev.def.Key == models.BuiltinSessionEnd {
				continue
			}
			if b := ev.daily[key]; b != nil {
				t.Events += b.count
			}
		}
		if ev := s.events[models.BuiltinSignUp]; ev != nil {
			signups = s.eventTotals(ev, day, time.Time{}).count
			before = s.eventTotals(ev, day.AddDate(0, 0, -28), day).count
		}
		if signups > 0 || before > 0 {
			usual := float64(before) / 28
			t.SignUps, t.SignUpsUsual = &signups, &usual
		}
		var visitors int64
		if v := s.visitorDays[key]; v != nil {
			visitors = v.visitors
		}
		t.Visitors = &visitors
		var people int64
		weekAgo := s.now.Add(-7 * 24 * time.Hour)
		for _, u := range s.users {
			if !u.profile.LastSeen.Before(weekAgo) {
				people++
			}
		}
		t.PeopleWeek = &people
		var versions []models.TimelineEntry
		var tproposals int64
		for _, e := range s.timeline() {
			switch e.Status {
			case models.EntryNeedsDescription:
				versions = append(versions, e)
			case models.EntryProposed:
				tproposals++
			}
		}
		var kproposals int64
		for _, k := range s.knowledge() {
			if k.Status == models.EntryProposed {
				kproposals++
			}
		}
		suggestions := []string{}
		if s.hasSample() {
			for _, p := range prepared {
				suggestions = append(suggestions, p.text)
			}
		} else {
			suggestions = append(suggestions, "What does this project collect so far?")
		}
		c.JSON(http.StatusOK, gin.H{
			"ai":    handlers.AIStatusJSON(nil, false, true),
			"today": t,
			"waiting": gin.H{
				"versions":            handlers.TimelineEntriesJSON(versions),
				"knowledge_proposals": kproposals,
				"timeline_proposals":  tproposals,
			},
			"suggestions": suggestions,
			"recent":      handlers.QuestionSummaries(s.questions()),
		})
	}
}
