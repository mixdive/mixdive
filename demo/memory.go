package demo

import (
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/models"
)

// The sample company's memory: what its team did (the timeline) and what
// it knows (knowledge). Like the rest of the sample it is stated relative
// to today, so the entries sit on the same days as the traffic they
// explain: the campaigns are the simulation's own campaigns, the releases
// the app versions its clients send.

// memoryDay is a UTC day n days before the snapshot's today, at hour h.
func (s *snapshot) memoryDay(daysAgo, hour int) time.Time {
	return s.now.UTC().Truncate(24*time.Hour).AddDate(0, 0, -daysAgo).Add(time.Duration(hour) * time.Hour)
}

// hasSample reports whether this snapshot holds the sample's traffic (the
// store), as opposed to a project nothing was sent to.
func (s *snapshot) hasSample() bool { return len(s.ds.Occurrences) > 0 }

// timeline is every entry of the sample's timeline, newest first — the
// confirmed ones, the detected version waiting for a description and one
// proposal the AI made.
func (s *snapshot) timeline() []models.TimelineEntry {
	if !s.hasSample() {
		return nil
	}
	created := s.memoryDay(90, 9)
	entry := func(id, kind, title, changed string, daysAgo, hour int, until int, apps []string, version, source, status, author string) models.TimelineEntry {
		e := models.TimelineEntry{
			Id: "demo-tl-" + id, Kind: kind, Title: title, Changed: changed, At: s.memoryDay(daysAgo, hour),
			Apps: apps, AppVersion: version, Source: source, Status: status, AuthorName: author,
			CreatedAt: created, UpdatedAt: created,
		}
		if until >= 0 {
			u := s.memoryDay(until, 0)
			e.Until = &u
		}
		return e
	}
	var out []models.TimelineEntry
	for _, c := range campaigns {
		if c.fridaysOnly || c.to > 120 || c.from > 120 {
			continue
		}
		title, changed := campaignTitle(c)
		out = append(out, entry("cmp-"+c.name, models.TimelineCampaign, title, changed, c.from, 8, c.to, nil, "",
			models.SourceManual, models.EntryConfirmed, "Priya Natarajan"))
	}
	out = append(out,
		entry("flash", models.TimelineCampaign, "Flash Friday, every Friday",
			"20% off with FLASH20 on Fridays, promoted on Facebook.", 28, 7, 0, []string{appWeb}, "",
			models.SourceManual, models.EntryConfirmed, "Priya Natarajan"),
		entry("ios-350", models.TimelineRelease, "iOS App 3.5.0",
			"One-page checkout and Apple Pay. Saved carts sync between the app and the web store.", 60, 10, -1,
			[]string{appIOS}, "3.5.0", models.SourceGitHub, models.EntryConfirmed, "GitHub"),
		entry("and-351", models.TimelineRelease, "Android App 3.5.1",
			"One-page checkout and Google Pay; fixes a crash when a coupon expired during checkout.", 60, 11, -1,
			[]string{appAndroid}, "3.5.1", models.SourceGitHub, models.EntryConfirmed, "GitHub"),
		entry("pricing", models.TimelinePricing, "Free shipping from $50 instead of $35",
			"The free-shipping threshold went from $35 to $50 for every store.", 40, 6, -1, nil, "",
			models.SourceManual, models.EntryConfirmed, "Jordan Lee"),
		entry("svc-2026", models.TimelineRelease, "Order Service: new shipping partner",
			"Orders ship through a second carrier; delivery events carry the carrier's tracking number.", 25, 14, -1,
			[]string{appBackend}, "", models.SourceAPI, models.EntryConfirmed, "API"),
		entry("and-360", models.TimelineRelease, "Android App 3.6.0",
			"Wishlist sharing and faster product pages.", 20, 9, -1,
			[]string{appAndroid}, "3.6.0", models.SourceGitHub, models.EntryConfirmed, "GitHub"),
		entry("ios-360", models.TimelineRelease, "iOS App 3.6.0 first seen",
			"", 19, 16, -1, []string{appIOS}, "3.6.0", models.SourceDetected, models.EntryNeedsDescription, "Mixdive"),
		entry("incident", models.TimelineIncident, "Payment provider outage, 47 minutes",
			"Card payments failed between 14:05 and 14:52 UTC; PayPal kept working.", 9, 14, -1, nil, "",
			models.SourceManual, models.EntryConfirmed, "Sam Okafor"),
		entry("proposal", models.TimelineAnnouncement, "Holiday gift guide published",
			"The gift guide went live on the blog and in the newsletter.", 3, 9, -1, nil, "",
			models.SourceAsk, models.EntryProposed, "AI, asked by Priya Natarajan"),
	)
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	return out
}

func campaignTitle(c campaign) (string, string) {
	switch c.name {
	case "summer_sale":
		return "Summer sale", "25% off with SUMMER25, sent to the newsletter."
	case "back_to_school":
		return "Back to school", "15% off with SCHOOL15, promoted on Instagram."
	case "new_arrivals":
		return "New arrivals on Google Ads", "Search ads for the new collection."
	}
	return c.name, ""
}

// knowledge is the sample's knowledge: confirmed entries and one proposal.
func (s *snapshot) knowledge() []models.KnowledgeEntry {
	if !s.hasSample() {
		return nil
	}
	at := func(daysAgo int) time.Time { return s.memoryDay(daysAgo, 10) }
	entry := func(id, kind, title, body string, daysAgo int, status, source, author string) models.KnowledgeEntry {
		e := models.KnowledgeEntry{
			Id: "demo-kn-" + id, Kind: kind, Title: title, Body: body, Status: status, Source: source,
			AuthorName: author, CreatedAt: at(daysAgo), UpdatedAt: at(daysAgo),
		}
		if status == models.EntryConfirmed {
			c := at(daysAgo)
			e.ConfirmedByName, e.ConfirmedAt = author, &c
		}
		return e
	}
	until := s.memoryDay(-30, 0)
	goal := entry("goal", models.KnowledgeGoal, "2,000 orders a month by the end of the quarter",
		"We want 2,000 completed orders in one calendar month before the quarter ends.", 70,
		models.EntryConfirmed, models.SourceManual, "Demo User")
	goal.ValidUntil = &until
	return []models.KnowledgeEntry{
		entry("active", models.KnowledgeDefinition, "Active customer",
			"A customer who completed at least one order in the last 90 days.", 120,
			models.EntryConfirmed, models.SourceManual, "Priya Natarajan"),
		entry("conversion", models.KnowledgeDefinition, "Conversion rate",
			"Completed orders divided by sessions that viewed at least one product, per day.", 118,
			models.EntryConfirmed, models.SourceManual, "Priya Natarajan"),
		goal,
		entry("returns", models.KnowledgeDecision, "We keep free returns",
			"Decided in the spring review: free returns stay, because return disputes cost support more than the shipping does.", 95,
			models.EntryConfirmed, models.SourceManual, "Jordan Lee"),
		entry("sources", models.KnowledgeFact, "Where orders come from",
			"The web store and the two apps send browsing, checkout and completed orders; the Order Service sends shipping, delivery, refunds and referral rewards.", 110,
			models.EntryConfirmed, models.SourceManual, "Sam Okafor"),
		entry("currency", models.KnowledgePreference, "Money in US dollars, weeks from Monday",
			"Report revenue in US dollars. Weeks start on Monday.", 115,
			models.EntryConfirmed, models.SourceManual, "Demo User"),
		entry("churned", models.KnowledgeDefinition, "Churned customer",
			"A customer whose last order is more than 180 days old.", 2,
			models.EntryProposed, models.SourceAsk, "AI, asked by Sam Okafor"),
	}
}

// TimelineList serves the Timeline screen from the sample's memory.
func TimelineList() gin.HandlerFunc {
	return func(c *gin.Context) {
		s := snap(c)
		days := handlers.ClampDays(c)
		today := s.now.UTC().Truncate(24 * time.Hour)
		from, to := today.AddDate(0, 0, -(days-1)), today.AddDate(0, 0, 1)
		if f, t := c.Query("from"), c.Query("to"); f != "" || t != "" {
			ff, err1 := time.Parse("2006-01-02", f)
			tt, err2 := time.Parse("2006-01-02", t)
			if err1 != nil || err2 != nil || tt.Before(ff) {
				c.JSON(http.StatusBadRequest, gin.H{"error": "from and to are days as YYYY-MM-DD, at most two years apart"})
				return
			}
			from, to = ff, tt.AddDate(0, 0, 1)
		}
		var inRange, waiting []models.TimelineEntry
		for _, e := range s.timeline() {
			switch e.Status {
			case models.EntryNeedsDescription, models.EntryProposed:
				waiting = append(waiting, e)
			}
			if e.Status != models.EntryConfirmed && e.Status != models.EntryNeedsDescription {
				continue
			}
			if e.At.Before(to) && (!e.At.Before(from) || (e.Until != nil && !e.Until.Before(from))) {
				inRange = append(inRange, e)
			}
		}
		metric := "events"
		key := ""
		if ev := s.events[models.BuiltinSignUp]; ev != nil && s.eventTotals(ev, from, to).count > 0 {
			metric, key = "sign_up", models.BuiltinSignUp
		}
		series := []gin.H{}
		for d := from; d.Before(to); d = d.AddDate(0, 0, 1) {
			day := d.Format("2006-01-02")
			var n int64
			for _, ev := range s.eventList {
				if (key != "" && ev.def.Key != key) || ev.def.Key == models.BuiltinSessionEnd {
					continue
				}
				if b := ev.daily[day]; b != nil {
					n += b.count
				}
			}
			series = append(series, gin.H{"day": day, "count": n})
		}
		c.JSON(http.StatusOK, gin.H{
			"from": from.Format("2006-01-02"), "to": to.AddDate(0, 0, -1).Format("2006-01-02"),
			"entries": handlers.TimelineEntriesJSON(inRange), "waiting": handlers.TimelineEntriesJSON(waiting),
			"series": series, "metric": metric, "apps": handlers.TimelineAppsJSON(s.ds.Apps),
		})
	}
}

// KnowledgeList serves the Knowledge screen from the sample's memory.
func KnowledgeList() gin.HandlerFunc {
	return func(c *gin.Context) {
		s := snap(c)
		c.JSON(http.StatusOK, handlers.KnowledgeListJSON(s.knowledge(), s.now.UTC()))
	}
}

// confirmedKnowledge is what an answer would have read.
func (s *snapshot) confirmedKnowledge() []models.KnowledgeEntry {
	var out []models.KnowledgeEntry
	for _, k := range s.knowledge() {
		if k.Status == models.EntryConfirmed && !k.Retired(s.now) {
			out = append(out, k)
		}
	}
	return out
}

// itoa formats an int64 with thousands separators.
func itoa(n int64) string {
	s := strconv.FormatInt(n, 10)
	neg := n < 0
	if neg {
		s = s[1:]
	}
	var out []byte
	for i, ch := range []byte(s) {
		if i > 0 && (len(s)-i)%3 == 0 {
			out = append(out, ',')
		}
		out = append(out, ch)
	}
	if neg {
		return "-" + string(out)
	}
	return string(out)
}
