package webstats

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/module"
	"github.com/mixdive/mixdive/store"
	"github.com/mixdive/mixdive/tools"
)

// The dimensions web_breakdown answers besides the session dimensions.
const (
	dimPages      = "pages"
	dimPlatform   = "platform"
	dimAppVersion = "app_version"
)

// sessionDims are the dimensions read from the per-dimension session
// buckets, with the console screen that shows each (none for the
// acquisition and geography ones, which no screen draws yet).
var sessionDims = map[string]string{
	DimReferrer: "/visitors", DimUtmSource: "/visitors", DimUtmMedium: "/visitors", DimUtmCampaign: "/visitors",
	DimCountry: "/visitors", DimCity: "/visitors", DimLanguage: "/visitors",
	DimBrowser: "/technology", DimBrowserVersion: "/technology", DimOs: "/technology", DimOsVersion: "/technology",
	DimDeviceType: "/technology", DimResolution: "/technology",
}

// webBreakdownTool ranks the values of one web dimension.
func webBreakdownTool() tools.Tool {
	return tools.Tool{
		Name:   "web_breakdown",
		Module: module.KeyWeb,
		Group:  toolGroup,
		Description: "Top values of one web dimension over a date range (default: the last 30 days), with each value's " +
			"share. dimension \"pages\": page URLs from page views, with views, visitors (distinct devices) and the page " +
			"title, measured in views; read from raw events, so the range is clamped to the raw retention window. " +
			"Measured in sessions (from permanent per-session counters; a session counts once, under the values it " +
			"started with; share = % of all sessions in the range, so shares need not add to 100 when some sessions " +
			"lack the value): \"referrer\" (domain), \"utm_source\", \"utm_medium\", \"utm_campaign\", \"country\" (ISO code, " +
			"only when a proxy in front of the server supplies it), \"city\", \"language\", \"browser\", \"browser_version\", " +
			"\"os\", \"os_version\", \"device_type\" (desktop, mobile, tablet, bot, other), \"resolution\". Measured in events " +
			"(every app, also apps that send no device id): \"platform\" (web, ios, android, backend, other) and " +
			"\"app_version\" (only events that carried a version; equal version strings from two apps add up). " +
			"Returns up to limit values (default 10, max 25) plus the total and the number of distinct values.",
		Schema: json.RawMessage(`{
		"type": "object",
		"additionalProperties": false,
		"required": ["dimension"],
		"properties": {
		"dimension": {"type": "string", "enum": ["pages", "referrer", "utm_source", "utm_medium", "utm_campaign", "country", "city", "language", "browser", "browser_version", "os", "os_version", "device_type", "resolution", "platform", "app_version"], "description": "What to break traffic down by."},
		` + rangeSchema + `,
		"limit": {"type": "integer", "minimum": 1, "maximum": 25, "description": "How many values to return (default 10)."}
		}
		}`),
		Run: func(ctx context.Context, env tools.Env, input json.RawMessage) (*tools.Result, error) {
			s := env.Data
			var in struct {
				rangeInput
				Dimension string `json:"dimension"`
				Limit     int    `json:"limit"`
			}
			if err := tools.Decode(input, &in); err != nil {
				return nil, err
			}
			return runWebBreakdown(ctx, s, env, in.rangeInput, strings.TrimSpace(in.Dimension), in.Limit)
		},
	}
}

// breakdownRow is one ranked value.
type breakdownRow struct {
	Value   string `bson:"_id"`
	V       int64  `bson:"v"`
	Viewers int64  `bson:"viewers"`
	Title   any    `bson:"title"`
}

// breakdownAnswer is what one dimension's query found.
type breakdownAnswer struct {
	rows     []breakdownRow
	total    int64 // the measure over everything in range: the share's whole
	withVal  int64 // the measure over the rows that carry a value
	distinct int64
}

func runWebBreakdown(ctx context.Context, s *store.ProjectData, env tools.Env, ri rangeInput, dim string, limit int) (*tools.Result, error) {
	ctx, cancel := tools.WithTimeout(ctx)
	defer cancel()
	sc := env.Scope
	if limit <= 0 {
		limit = 10
	}
	if limit > tools.MaxRows {
		limit = tools.MaxRows
	}
	r, err := tools.ResolveRange(env, ri.Days, ri.From, ri.To, 30)
	if err != nil {
		return nil, err
	}

	var (
		ans     breakdownAnswer
		measure string
		link    string
		note    string
	)
	switch {
	case dim == dimPages:
		if r, note, err = rawRange(env, r); err != nil {
			return nil, err
		}
		measure, link = "views", "/pages"
		ans, err = pagesBreakdown(ctx, s, sc, r, limit)
	case sessionDims[dim] != "":
		measure, link = "sessions", sessionDims[dim]
		ans, err = sessionDimBreakdown(ctx, s, sc, r, dim, limit)
	case dim == dimPlatform:
		measure, link = "events", "/technology"
		ans, err = eventBucketBreakdown(ctx, s, sc, store.ColAggDaily, "platform", r, limit)
	case dim == dimAppVersion:
		measure, link = "events", "/technology"
		ans, err = eventBucketBreakdown(ctx, s, sc, store.ColAggVersion, "version", r, limit)
	default:
		return nil, fmt.Errorf("unknown dimension %q; one of pages, referrer, utm_source, utm_medium, utm_campaign, "+
			"country, city, language, browser, browser_version, os, os_version, device_type, resolution, platform, app_version", dim)
	}
	if err != nil {
		return nil, errDatabase(err)
	}

	rows := make([]map[string]any, 0, len(ans.rows))
	labels := make([]string, 0, len(ans.rows))
	values := make([]float64, 0, len(ans.rows))
	for _, row := range ans.rows {
		value := safeValue(row.Value)
		out := map[string]any{"value": value, measure: row.V, "share": share(row.V, ans.total)}
		if dim == dimPages {
			out["visitors"] = row.Viewers
			if t, ok := row.Title.(string); ok && t != "" {
				out["title"] = safeValue(t)
			}
		}
		rows = append(rows, out)
		labels = append(labels, value)
		values = append(values, float64(row.V))
	}
	data := map[string]any{
		"dimension": dim,
		"range":     rangeJSON(r),
		"measure":   measure,
		"total":     ans.total,
		"values":    ans.distinct,
		"top":       rows,
	}
	switch measure {
	case "sessions":
		data["sessions_with_value"] = ans.withVal
		data["share_of"] = "all sessions in the range"
	case "views":
		data["share_of"] = "all page views in the range"
	case "events":
		if dim == dimAppVersion {
			data["share_of"] = "events that carried an app version"
		} else {
			data["share_of"] = "all events in the range"
		}
	}
	if note != "" {
		data["note"] = note
	}
	fitRows(data, "top")
	return &tools.Result{
		Data: data,
		Chart: &tools.Chart{
			Kind: tools.ChartBar, Title: "Top " + strings.ReplaceAll(dim, "_", " ") + " · " + r.Label(), Unit: measure,
			Labels: labels, Series: []tools.Series{{Name: measure, Values: values}}, Link: link,
		},
	}, nil
}

// rankFacet ranks grouped rows (_id = value, v = measure): the total of
// the measure, the number of values and the top limit by measure.
func rankFacet(limit int) bson.M {
	return bson.M{"$facet": bson.M{
		"sum": bson.A{bson.M{"$group": bson.M{"_id": nil, "v": bson.M{"$sum": "$v"}, "n": bson.M{"$sum": 1}}}},
		"top": bson.A{
			bson.M{"$sort": bson.D{{Key: "v", Value: -1}, {Key: "_id", Value: 1}}},
			bson.M{"$limit": limit},
		},
	}}
}

// rankResult decodes rankFacet's output.
type rankResult struct {
	Sum []struct {
		V int64 `bson:"v"`
		N int64 `bson:"n"`
	} `bson:"sum"`
	Top []breakdownRow `bson:"top"`
}

func runRank(ctx context.Context, s *store.ProjectData, col string, pipeline []bson.M) (breakdownAnswer, error) {
	cur, err := s.C(col).Aggregate(ctx, pipeline, options.Aggregate().SetMaxTime(tools.QueryTimeout))
	if err != nil {
		return breakdownAnswer{}, err
	}
	var out []rankResult
	if err := cur.All(ctx, &out); err != nil {
		return breakdownAnswer{}, err
	}
	var ans breakdownAnswer
	if len(out) > 0 {
		ans.rows = out[0].Top
		if len(out[0].Sum) > 0 {
			ans.withVal, ans.distinct = out[0].Sum[0].V, out[0].Sum[0].N
		}
	}
	ans.total = ans.withVal
	return ans, nil
}

// pagesBreakdown ranks page URLs by their count-weighted views in the
// range's raw page views, with distinct viewing devices and the most
// recent title — the Pages screen's table.
func pagesBreakdown(ctx context.Context, s *store.ProjectData, sc store.Scope, r tools.Range, limit int) (breakdownAnswer, error) {
	return runRank(ctx, s, store.ColOccurrences, []bson.M{
		{"$match": sc.Filter(bson.M{
			"event_key":      models.BuiltinPageView,
			"timestamp":      bson.M{"$gte": r.From, "$lt": r.To},
			"properties.url": bson.M{"$exists": true, "$ne": ""},
		})},
		// Per (page, device) first, so a viewer is counted without
		// collecting every device of a popular page into one array. The
		// latest title wins: $max over {ts, t} compares ts first.
		{"$group": bson.M{
			"_id":   bson.D{{Key: "u", Value: "$properties.url"}, {Key: "d", Value: "$device_id"}},
			"v":     bson.M{"$sum": bson.M{"$ifNull": bson.A{"$count", 1}}},
			"title": bson.M{"$max": bson.D{{Key: "ts", Value: "$timestamp"}, {Key: "t", Value: "$properties.title"}}},
		}},
		{"$group": bson.M{
			"_id":     "$_id.u",
			"v":       bson.M{"$sum": "$v"},
			"viewers": bson.M{"$sum": bson.M{"$cond": bson.A{bson.M{"$ifNull": bson.A{"$_id.d", false}}, 1, 0}}},
			"title":   bson.M{"$max": "$title"},
		}},
		{"$addFields": bson.M{"title": "$title.t"}},
		rankFacet(limit),
	})
}

// sessionDimBreakdown ranks one session dimension's values by sessions in
// the range; the share's whole is every session started in the range.
func sessionDimBreakdown(ctx context.Context, s *store.ProjectData, sc store.Scope, r tools.Range, dim string, limit int) (breakdownAnswer, error) {
	ans, err := runRank(ctx, s, store.ColAggDims, []bson.M{
		{"$match": sc.Filter(bson.M{"dim": dim, "day": dayFilter(r)})},
		{"$group": bson.M{"_id": "$value", "v": bson.M{"$sum": "$sessions"}}},
		{"$match": bson.M{"v": bson.M{"$gt": 0}}},
		rankFacet(limit),
	})
	if err != nil {
		return ans, err
	}
	cur, err := s.C(store.ColAggVisitors).Aggregate(ctx, []bson.M{
		{"$match": sc.Filter(bson.M{"day": dayFilter(r)})},
		{"$group": bson.M{"_id": nil, "v": bson.M{"$sum": "$sessions"}}},
	}, options.Aggregate().SetMaxTime(tools.QueryTimeout))
	if err != nil {
		return ans, err
	}
	var rows []struct {
		V int64 `bson:"v"`
	}
	if err := cur.All(ctx, &rows); err != nil {
		return ans, err
	}
	if len(rows) > 0 && rows[0].V > ans.total {
		ans.total = rows[0].V
	}
	return ans, nil
}

// eventBucketBreakdown ranks one field of a daily event-bucket collection
// (agg_daily's platform, agg_version's version) by events in the range.
// The session_end beacon is telemetry and counts in neither, as on the
// Technology screen.
func eventBucketBreakdown(ctx context.Context, s *store.ProjectData, sc store.Scope, col, field string, r tools.Range, limit int) (breakdownAnswer, error) {
	return runRank(ctx, s, col, []bson.M{
		{"$match": sc.Filter(bson.M{
			"day":       dayFilter(r),
			"event_key": bson.M{"$ne": models.BuiltinSessionEnd},
			field:       bson.M{"$exists": true, "$ne": ""},
		})},
		{"$group": bson.M{"_id": "$" + field, "v": bson.M{"$sum": "$count"}}},
		{"$match": bson.M{"v": bson.M{"$gt": 0}}},
		rankFacet(limit),
	})
}
