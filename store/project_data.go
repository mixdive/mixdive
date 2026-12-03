package store

import (
	"context"
	"errors"
	"fmt"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

// ProjectData is one project's view of the collected data: the only way
// code outside this package reads or writes a project collection for a
// project. Every operation adds the project to what it sends to MongoDB —
// filters, inserted documents, upserts, bulk writes and aggregation
// pipelines including their $unionWith and $lookup sub-pipelines — so a
// handler that forgets the project cannot read or touch another one's
// documents. A filter or document that names a different project is
// refused, as are the pipeline stages that could reach outside the project
// unscoped ($graphLookup, $out, $merge, $documents).
type ProjectData struct {
	db *mongo.Database
	sc Scope
}

// ErrCrossProject is returned when an operation names a project other than
// the one its ProjectData belongs to, or uses a construct the scoping
// cannot vouch for. It is a programming error, never a data condition.
var ErrCrossProject = errors.New("store: refused an operation outside its project")

// Data returns the project data of one project. It panics on the zero
// scope: unscoped access to project collections does not exist outside
// AllProjects, whose callers are listed in access_test.go.
func (s *Store) Data(sc Scope) *ProjectData {
	if sc.ProjectId == "" {
		panic("store: project data requested without a project")
	}
	return &ProjectData{db: s.db, sc: sc}
}

// Scope is the project this data belongs to.
func (d *ProjectData) Scope() Scope { return d.sc }

// C returns one project collection, scoped. It panics on a platform
// collection (accounts, organizations, projects …): those are reached
// through Store.Platform.
func (d *ProjectData) C(name string) *Coll {
	if !isProjectCollection(name) {
		panic("store: " + name + " is not a project collection")
	}
	return &Coll{c: d.db.Collection(name), pid: d.sc.ProjectId}
}

// Coll is one collection seen through one project.
type Coll struct {
	c   *mongo.Collection
	pid string
}

// Name is the collection's name.
func (c *Coll) Name() string { return c.c.Name() }

// ---- reads ----

func (c *Coll) Find(ctx context.Context, filter any, opts ...*options.FindOptions) (*mongo.Cursor, error) {
	f, err := c.filter(filter)
	if err != nil {
		return nil, err
	}
	return c.c.Find(ctx, f, opts...)
}

func (c *Coll) FindOne(ctx context.Context, filter any, opts ...*options.FindOneOptions) *mongo.SingleResult {
	f, err := c.filter(filter)
	if err != nil {
		return mongo.NewSingleResultFromDocument(bson.D{}, err, nil)
	}
	return c.c.FindOne(ctx, f, opts...)
}

func (c *Coll) CountDocuments(ctx context.Context, filter any, opts ...*options.CountOptions) (int64, error) {
	f, err := c.filter(filter)
	if err != nil {
		return 0, err
	}
	return c.c.CountDocuments(ctx, f, opts...)
}

func (c *Coll) Distinct(ctx context.Context, field string, filter any, opts ...*options.DistinctOptions) ([]any, error) {
	f, err := c.filter(filter)
	if err != nil {
		return nil, err
	}
	return c.c.Distinct(ctx, field, f, opts...)
}

func (c *Coll) Aggregate(ctx context.Context, pipeline any, opts ...*options.AggregateOptions) (*mongo.Cursor, error) {
	p, err := scopePipeline(pipeline, c.pid)
	if err != nil {
		return nil, err
	}
	return c.c.Aggregate(ctx, p, opts...)
}

// ---- writes ----

func (c *Coll) InsertOne(ctx context.Context, doc any, opts ...*options.InsertOneOptions) (*mongo.InsertOneResult, error) {
	d, err := c.document(doc)
	if err != nil {
		return nil, err
	}
	return c.c.InsertOne(ctx, d, opts...)
}

func (c *Coll) InsertMany(ctx context.Context, docs []any, opts ...*options.InsertManyOptions) (*mongo.InsertManyResult, error) {
	out := make([]any, len(docs))
	for i, doc := range docs {
		d, err := c.document(doc)
		if err != nil {
			return nil, err
		}
		out[i] = d
	}
	return c.c.InsertMany(ctx, out, opts...)
}

// Concurrent upserts. Two requests that upsert the same new document at
// the same moment both miss it and both insert; MongoDB refuses the second
// with a duplicate key error. It retries such an upsert on its own only when
// the filter is exactly the unique key — never here, where every filter also
// names the project. The refused write applied nothing, so running it once
// more — now an update of the document the other request made — is exact:
// no counter moves twice and none is lost. Every upsert below does that.

// UpdateOne updates one document in this project, retrying a concurrent
// upsert's duplicate key once.
func (c *Coll) UpdateOne(ctx context.Context, filter, update any, opts ...*options.UpdateOptions) (*mongo.UpdateResult, error) {
	f, u, err := c.filterUpdate(filter, update)
	if err != nil {
		return nil, err
	}
	res, err := c.c.UpdateOne(ctx, f, u, opts...)
	if err != nil && mongo.IsDuplicateKeyError(err) && isTrue(options.MergeUpdateOptions(opts...).Upsert) {
		return c.c.UpdateOne(ctx, f, u, opts...)
	}
	return res, err
}

func isTrue(b *bool) bool { return b != nil && *b }

// UpdateByID updates the document with this _id — in this project only.
func (c *Coll) UpdateByID(ctx context.Context, id, update any, opts ...*options.UpdateOptions) (*mongo.UpdateResult, error) {
	return c.UpdateOne(ctx, bson.D{{Key: "_id", Value: id}}, update, opts...)
}

func (c *Coll) UpdateMany(ctx context.Context, filter, update any, opts ...*options.UpdateOptions) (*mongo.UpdateResult, error) {
	f, u, err := c.filterUpdate(filter, update)
	if err != nil {
		return nil, err
	}
	return c.c.UpdateMany(ctx, f, u, opts...)
}

func (c *Coll) ReplaceOne(ctx context.Context, filter, replacement any, opts ...*options.ReplaceOptions) (*mongo.UpdateResult, error) {
	f, err := c.filter(filter)
	if err != nil {
		return nil, err
	}
	r, err := c.document(replacement)
	if err != nil {
		return nil, err
	}
	res, err := c.c.ReplaceOne(ctx, f, r, opts...)
	if err != nil && mongo.IsDuplicateKeyError(err) && isTrue(options.MergeReplaceOptions(opts...).Upsert) {
		return c.c.ReplaceOne(ctx, f, r, opts...)
	}
	return res, err
}

func (c *Coll) FindOneAndUpdate(ctx context.Context, filter, update any, opts ...*options.FindOneAndUpdateOptions) *mongo.SingleResult {
	f, u, err := c.filterUpdate(filter, update)
	if err != nil {
		return mongo.NewSingleResultFromDocument(bson.D{}, err, nil)
	}
	res := c.c.FindOneAndUpdate(ctx, f, u, opts...)
	if err := res.Err(); err != nil && mongo.IsDuplicateKeyError(err) && isTrue(options.MergeFindOneAndUpdateOptions(opts...).Upsert) {
		return c.c.FindOneAndUpdate(ctx, f, u, opts...)
	}
	return res
}

func (c *Coll) DeleteOne(ctx context.Context, filter any, opts ...*options.DeleteOptions) (*mongo.DeleteResult, error) {
	f, err := c.filter(filter)
	if err != nil {
		return nil, err
	}
	return c.c.DeleteOne(ctx, f, opts...)
}

func (c *Coll) DeleteMany(ctx context.Context, filter any, opts ...*options.DeleteOptions) (*mongo.DeleteResult, error) {
	f, err := c.filter(filter)
	if err != nil {
		return nil, err
	}
	return c.c.DeleteMany(ctx, f, opts...)
}

// BulkWrite scopes every model's filter and document. Upserts refused with a
// duplicate key by a concurrent request are run once more — only those, and
// for an ordered bulk the ones after the refusal, which never ran: the
// models that succeeded must not apply twice.
func (c *Coll) BulkWrite(ctx context.Context, models []mongo.WriteModel, opts ...*options.BulkWriteOptions) (*mongo.BulkWriteResult, error) {
	out := make([]mongo.WriteModel, len(models))
	for i, m := range models {
		var err error
		out[i], err = c.writeModel(m)
		if err != nil {
			return nil, err
		}
	}
	res, err := c.c.BulkWrite(ctx, out, opts...)
	var bwe mongo.BulkWriteException
	if err == nil || !errors.As(err, &bwe) || bwe.WriteConcernError != nil || len(bwe.WriteErrors) == 0 {
		return res, err
	}
	ordered := options.MergeBulkWriteOptions(opts...).Ordered
	var again []mongo.WriteModel
	if ordered == nil || *ordered {
		first := bwe.WriteErrors[0]
		if !retriable(first, out) {
			return res, err
		}
		again = out[first.Index:]
	} else {
		for _, we := range bwe.WriteErrors {
			if !retriable(we, out) {
				return res, err
			}
			again = append(again, out[we.Index])
		}
	}
	if _, err := c.c.BulkWrite(ctx, again, opts...); err != nil {
		return res, err
	}
	return res, nil
}

// retriable reports whether a bulk write error is a concurrent upsert's
// duplicate key.
func retriable(we mongo.BulkWriteError, models []mongo.WriteModel) bool {
	if we.Code != 11000 || we.Index < 0 || we.Index >= len(models) {
		return false
	}
	switch m := models[we.Index].(type) {
	case *mongo.UpdateOneModel:
		return isTrue(m.Upsert)
	case *mongo.ReplaceOneModel:
		return isTrue(m.Upsert)
	}
	return false
}

func (c *Coll) writeModel(m mongo.WriteModel) (mongo.WriteModel, error) {
	switch w := m.(type) {
	case *mongo.InsertOneModel:
		d, err := c.document(w.Document)
		if err != nil {
			return nil, err
		}
		return &mongo.InsertOneModel{Document: d}, nil
	case *mongo.UpdateOneModel:
		f, u, err := c.filterUpdate(w.Filter, w.Update)
		if err != nil {
			return nil, err
		}
		n := *w
		n.Filter, n.Update = f, u
		return &n, nil
	case *mongo.UpdateManyModel:
		f, u, err := c.filterUpdate(w.Filter, w.Update)
		if err != nil {
			return nil, err
		}
		n := *w
		n.Filter, n.Update = f, u
		return &n, nil
	case *mongo.ReplaceOneModel:
		f, err := c.filter(w.Filter)
		if err != nil {
			return nil, err
		}
		r, err := c.document(w.Replacement)
		if err != nil {
			return nil, err
		}
		n := *w
		n.Filter, n.Replacement = f, r
		return &n, nil
	case *mongo.DeleteOneModel:
		f, err := c.filter(w.Filter)
		if err != nil {
			return nil, err
		}
		n := *w
		n.Filter = f
		return &n, nil
	case *mongo.DeleteManyModel:
		f, err := c.filter(w.Filter)
		if err != nil {
			return nil, err
		}
		n := *w
		n.Filter = f
		return &n, nil
	}
	return nil, fmt.Errorf("%w: unsupported bulk write model %T", ErrCrossProject, m)
}

// ---- scoping ----

// filter returns the filter with this project added at the top level,
// where MongoDB ANDs it with everything else. A filter that already names
// the project must name exactly this one, as a plain string.
func (c *Coll) filter(filter any) (bson.D, error) {
	d, err := toD(filter)
	if err != nil {
		return nil, err
	}
	return withProject(d, c.pid)
}

// document returns an inserted or replacing document carrying this
// project, refusing one that carries another.
func (c *Coll) document(doc any) (bson.D, error) {
	d, err := toD(doc)
	if err != nil {
		return nil, err
	}
	return withProject(d, c.pid)
}

// filterUpdate scopes the filter — which, on an upsert, also stamps the
// project onto the inserted document, since MongoDB copies a filter's
// equality fields into it — and refuses an update that would move a
// document to another project. An aggregation-pipeline update is accepted
// when every stage only sets or unsets fields other than the project
// ($set, $addFields, $unset); the stages that replace a whole document are
// refused.
func (c *Coll) filterUpdate(filter, update any) (bson.D, any, error) {
	f, err := c.filter(filter)
	if err != nil {
		return nil, nil, err
	}
	if isPipeline(update) {
		stages, err := toStages(update)
		if err != nil {
			return nil, nil, err
		}
		for _, st := range stages {
			if len(st) != 1 {
				return nil, nil, fmt.Errorf("%w: a pipeline stage must have exactly one operator", ErrCrossProject)
			}
			switch st[0].Key {
			case "$set", "$addFields":
				fields, err := toD(st[0].Value)
				if err != nil {
					return nil, nil, err
				}
				for _, e := range fields {
					if e.Key == ProjectField {
						return nil, nil, fmt.Errorf("%w: a pipeline update sets %s", ErrCrossProject, ProjectField)
					}
				}
			case "$unset":
				names := []any{st[0].Value}
				if a, ok := st[0].Value.(bson.A); ok {
					names = a
				}
				for _, n := range names {
					if n == ProjectField {
						return nil, nil, fmt.Errorf("%w: a pipeline update unsets %s", ErrCrossProject, ProjectField)
					}
				}
			default:
				return nil, nil, fmt.Errorf("%w: %s in a pipeline update", ErrCrossProject, st[0].Key)
			}
		}
		return f, stages, nil
	}
	u, err := toD(update)
	if err != nil {
		return nil, nil, err
	}
	for _, op := range u {
		if len(op.Key) == 0 || op.Key[0] != '$' {
			return nil, nil, fmt.Errorf("%w: an update must use operators", ErrCrossProject)
		}
		fields, err := toD(op.Value)
		if err != nil {
			return nil, nil, err
		}
		for _, e := range fields {
			if e.Key != ProjectField {
				continue
			}
			if op.Key != "$set" && op.Key != "$setOnInsert" {
				return nil, nil, fmt.Errorf("%w: %s on %s", ErrCrossProject, op.Key, ProjectField)
			}
			if v, ok := e.Value.(string); !ok || v != c.pid {
				return nil, nil, fmt.Errorf("%w: update moves a document to another project", ErrCrossProject)
			}
		}
	}
	return f, u, nil
}

// withProject adds pid under ProjectField, or checks the value already
// there is exactly pid.
func withProject(d bson.D, pid string) (bson.D, error) {
	for _, e := range d {
		if e.Key == ProjectField {
			if v, ok := e.Value.(string); ok && v == pid {
				return d, nil
			}
			return nil, fmt.Errorf("%w: names another project", ErrCrossProject)
		}
	}
	return append(d, bson.E{Key: ProjectField, Value: pid}), nil
}

// isPipeline reports whether an update is an aggregation pipeline rather
// than an update document.
func isPipeline(v any) bool {
	switch v.(type) {
	case bson.A, []any, []bson.M, []bson.D, mongo.Pipeline:
		return true
	}
	return false
}

// scopePipeline prepends the project's $match and scopes every stage that
// reads another collection.
func scopePipeline(pipeline any, pid string) (bson.A, error) {
	stages, err := toStages(pipeline)
	if err != nil {
		return nil, err
	}
	out := bson.A{bson.D{{Key: "$match", Value: bson.D{{Key: ProjectField, Value: pid}}}}}
	for _, st := range stages {
		scoped, err := scopeStage(st, pid)
		if err != nil {
			return nil, err
		}
		out = append(out, scoped)
	}
	return out, nil
}

func scopeStage(st bson.D, pid string) (bson.D, error) {
	if len(st) != 1 {
		return nil, fmt.Errorf("%w: a pipeline stage must have exactly one operator", ErrCrossProject)
	}
	op, val := st[0].Key, st[0].Value
	switch op {
	case "$unionWith":
		var spec bson.D
		if name, ok := val.(string); ok {
			spec = bson.D{{Key: "coll", Value: name}}
		} else {
			var err error
			if spec, err = toD(val); err != nil {
				return nil, err
			}
		}
		return scopeSubPipeline(op, spec, pid)
	case "$lookup":
		spec, err := toD(val)
		if err != nil {
			return nil, err
		}
		return scopeSubPipeline(op, spec, pid)
	case "$facet":
		facets, err := toD(val)
		if err != nil {
			return nil, err
		}
		out := bson.D{}
		for _, f := range facets {
			stages, err := toStages(f.Value)
			if err != nil {
				return nil, err
			}
			sub := bson.A{}
			for _, s := range stages {
				scoped, err := scopeStage(s, pid)
				if err != nil {
					return nil, err
				}
				sub = append(sub, scoped)
			}
			out = append(out, bson.E{Key: f.Key, Value: sub})
		}
		return bson.D{{Key: op, Value: out}}, nil
	case "$graphLookup", "$out", "$merge", "$documents", "$currentOp", "$listSessions", "$collStats", "$indexStats":
		return nil, fmt.Errorf("%w: %s", ErrCrossProject, op)
	}
	return st, nil
}

// scopeSubPipeline scopes the pipeline of a $unionWith or $lookup spec:
// the other collection must be a project collection, and its documents are
// matched to this project before anything else runs on them.
func scopeSubPipeline(op string, spec bson.D, pid string) (bson.D, error) {
	key := "coll"
	if op == "$lookup" {
		key = "from"
	}
	var sub any
	named := false
	for _, e := range spec {
		switch e.Key {
		case key:
			name, ok := e.Value.(string)
			if !ok || !isProjectCollection(name) {
				return nil, fmt.Errorf("%w: %s from %v", ErrCrossProject, op, e.Value)
			}
			named = true
		case "pipeline":
			sub = e.Value
		}
	}
	if !named {
		return nil, fmt.Errorf("%w: %s without a collection", ErrCrossProject, op)
	}
	scoped, err := scopePipeline(sub, pid)
	if err != nil {
		return nil, err
	}
	out := bson.D{}
	for _, e := range spec {
		if e.Key != "pipeline" {
			out = append(out, e)
		}
	}
	out = append(out, bson.E{Key: "pipeline", Value: scoped})
	return bson.D{{Key: op, Value: out}}, nil
}

// toStages reads a pipeline (bson.A, mongo.Pipeline, []bson.M, []bson.D,
// or nil) as a list of stage documents.
func toStages(pipeline any) ([]bson.D, error) {
	switch p := pipeline.(type) {
	case nil:
		return nil, nil
	case mongo.Pipeline:
		return p, nil
	case []bson.D:
		return p, nil
	case []bson.M:
		out := make([]bson.D, len(p))
		for i, s := range p {
			d, err := toD(s)
			if err != nil {
				return nil, err
			}
			out[i] = d
		}
		return out, nil
	case bson.A:
		out := make([]bson.D, len(p))
		for i, s := range p {
			d, err := toD(s)
			if err != nil {
				return nil, err
			}
			out[i] = d
		}
		return out, nil
	case []any:
		return toStages(bson.A(p))
	}
	return nil, fmt.Errorf("%w: unsupported pipeline type %T", ErrCrossProject, pipeline)
}

// toD reads a document of any supported shape as an ordered document. A
// bson.M becomes a bson.D in map order, which is fine for the filters and
// stage documents passed through here (top-level filter keys are ANDed,
// and a stage has a single key); values are left as they are, so nested
// documents keep their own type and order.
func toD(v any) (bson.D, error) {
	switch d := v.(type) {
	case nil:
		return bson.D{}, nil
	case bson.D:
		out := make(bson.D, len(d))
		copy(out, d)
		return out, nil
	case bson.M:
		out := make(bson.D, 0, len(d))
		for k, val := range d {
			out = append(out, bson.E{Key: k, Value: val})
		}
		return out, nil
	case map[string]any:
		return toD(bson.M(d))
	}
	raw, err := bson.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	var out bson.D
	if err := bson.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	return out, nil
}
