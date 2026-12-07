package entities

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/module"
	"github.com/mixdive/mixdive/store"
	"github.com/mixdive/mixdive/tools"
)

// toolRowDataKeys is how many data fields a record row carries.
const toolRowDataKeys = 8

// findRecordsTool searches one data model's records.
func findRecordsTool() tools.Tool {
	return tools.Tool{
		Name:   "find_records",
		Module: module.KeyEntities,
		Group:  toolGroup,
		Description: "Searches the records of one data model (model: a key from list_models, e.g. \"order\"). " +
			"query matches the record id or its name or title field (case-insensitive, anywhere in the text). " +
			"data filters by equality on data fields, e.g. {\"status\": \"shipped\", \"priority\": 2}: text compares " +
			"case-insensitively, numbers and booleans exactly, dotted paths reach nested objects, up to 5 filters. " +
			"sort: \"last_seen\" (default, most recently active first), \"occurrences\" (most events related, lifetime), or " +
			"\"data.<field>\" for a numeric data field, largest first (records without a number there are left out). " +
			"Returns up to limit records (default 10, max 25) with id, label, occurrences (lifetime events related to the " +
			"record), last seen and up to 8 data fields, plus the total number of matches. Contact details are never returned. " +
			"Use get_record for one record's relations and activity.",
		Schema: json.RawMessage(`{
		"type": "object",
		"additionalProperties": false,
		"required": ["model"],
		"properties": {
		"model": {"type": "string", "description": "The data model key."},
		"query": {"type": "string", "description": "Text to find in a record id, name or title."},
		"data": {"type": "object", "description": "Equality filters on data fields: field name to a string, number or boolean."},
		"sort": {"type": "string", "description": "last_seen (default), occurrences, or data.<numeric field>."},
		"limit": {"type": "integer", "minimum": 1, "maximum": 25, "description": "How many records to return (default 10)."}
		}
		}`),
		Run: func(ctx context.Context, env tools.Env, input json.RawMessage) (*tools.Result, error) {
			s := env.Data
			var in struct {
				Model string         `json:"model"`
				Query string         `json:"query"`
				Data  map[string]any `json:"data"`
				Sort  string         `json:"sort"`
				Limit int            `json:"limit"`
			}
			if err := tools.Decode(input, &in); err != nil {
				return nil, err
			}
			in.Model = strings.TrimSpace(in.Model)
			if in.Model == "" {
				return nil, errors.New("model is required; list_models lists them")
			}
			return runFindRecords(ctx, s, env, in.Model, strings.TrimSpace(in.Query), in.Data, strings.TrimSpace(in.Sort), in.Limit)
		},
	}
}

func runFindRecords(ctx context.Context, s *store.ProjectData, env tools.Env, modelKey, query string, data map[string]any, sortBy string, limit int) (*tools.Result, error) {
	ctx, cancel := tools.WithTimeout(ctx)
	defer cancel()
	sc := env.Scope
	if limit <= 0 {
		limit = 10
	}
	if limit > tools.MaxRows {
		limit = tools.MaxRows
	}
	m, ok, err := toolModel(ctx, s, sc, modelKey)
	if err != nil {
		return nil, errDatabase(err)
	}
	if !ok {
		return nil, unknownModel(modelKey)
	}
	if privateValue(query) {
		return nil, errors.New("records cannot be searched by email address or phone number")
	}
	filter, err := recordFilter(data)
	if err != nil {
		return nil, err
	}
	filter = sc.Filter(filter)
	filter["model_key"] = modelKey
	if query != "" {
		re := bson.M{"$regex": regexp.QuoteMeta(query), "$options": "i"}
		filter["$or"] = bson.A{bson.M{"entity_id": re}, bson.M{"data.name": re}, bson.M{"data.title": re}}
	}

	var order bson.D
	sortField := ""
	switch {
	case sortBy == "" || sortBy == "last_seen":
		sortBy = "last_seen"
		order = bson.D{{Key: "last_seen", Value: -1}, {Key: "_id", Value: 1}}
	case sortBy == "occurrences":
		order = bson.D{{Key: "occurrences", Value: -1}, {Key: "last_seen", Value: -1}, {Key: "_id", Value: 1}}
	case strings.HasPrefix(sortBy, "data."):
		sortField = strings.TrimPrefix(sortBy, "data.")
		if err := checkDataKey(sortField); err != nil {
			return nil, err
		}
		numeric := bson.M{"$type": "number"}
		if prev, ok := filter["data."+sortField]; ok {
			filter["$and"] = bson.A{bson.M{"data." + sortField: prev}, bson.M{"data." + sortField: numeric}}
			delete(filter, "data."+sortField)
		} else {
			filter["data."+sortField] = numeric
		}
		order = bson.D{{Key: "data." + sortField, Value: -1}, {Key: "_id", Value: 1}}
	default:
		return nil, fmt.Errorf("sort must be last_seen, occurrences or data.<field>, got %q", sortBy)
	}

	col := s.C(store.ColEntities)
	total, err := col.CountDocuments(ctx, filter, options.Count().SetMaxTime(tools.QueryTimeout))
	if err != nil {
		return nil, errDatabase(err)
	}
	cur, err := col.Find(ctx, filter, options.Find().SetSort(order).SetLimit(int64(limit)).
		SetProjection(bson.M{"entity_id": 1, "model_key": 1, "data": 1, "occurrences": 1, "last_seen": 1}).
		SetMaxTime(tools.QueryTimeout))
	if err != nil {
		return nil, errDatabase(err)
	}
	var ents []models.Entity
	if err := cur.All(ctx, &ents); err != nil {
		return nil, errDatabase(err)
	}

	// The fields a row matched or sorted on lead its data.
	filterKeys := make([]string, 0, len(data))
	for k := range data {
		filterKeys = append(filterKeys, strings.TrimSpace(k))
	}
	sort.Strings(filterKeys)
	lead := filterKeys
	if sortField != "" {
		lead = append([]string{sortField}, filterKeys...)
	}

	columns := []string{"Record", "Occurrences", "Last seen"}
	if sortField != "" {
		columns = append(columns, sortField)
	}
	rows := make([]map[string]any, 0, len(ents))
	table := make([][]string, 0, len(ents))
	for _, e := range ents {
		row := map[string]any{
			"id": safeText(e.EntityId), "occurrences": e.Occurrences, "last_seen": toolTime(e.LastSeen),
		}
		label := recordLabel(e.Data)
		if label != "" {
			row["label"] = label
		}
		if d, more := compactData(e.Data, toolRowDataKeys, 350, lead...); len(d) > 0 {
			row["data"] = d
			if more > 0 {
				row["data_more"] = more
			}
		}
		rows = append(rows, row)
		name := safeText(e.EntityId)
		if label != "" {
			name = label + " (" + name + ")"
		}
		line := []string{name, strconv.FormatInt(e.Occurrences, 10), toolTime(e.LastSeen)}
		if sortField != "" {
			v, _ := compactValue(lookupPath(e.Data, sortField), 1)
			line = append(line, fmt.Sprint(v))
		}
		table = append(table, line)
	}
	out := map[string]any{
		"model": modelKey, "model_name": modelName(m), "sort": sortBy,
		"matches": total, "records": rows,
	}
	fitRows(out, "records")
	return &tools.Result{
		Data: out,
		Chart: &tools.Chart{
			Kind: tools.ChartTable, Title: modelName(m) + " · " + sortBy, Columns: columns, Rows: table,
			Link: "/models/" + url.PathEscape(modelKey),
		},
	}, nil
}

// lookupPath reads a dotted path out of record data.
func lookupPath(data map[string]any, path string) any {
	var cur any = data
	for _, part := range strings.Split(path, ".") {
		switch m := cur.(type) {
		case map[string]any:
			cur = m[part]
		case primitive.M:
			cur = m[part]
		case primitive.D:
			cur = m.Map()[part]
		default:
			return nil
		}
	}
	return cur
}
