package module

import (
	"context"
	"fmt"

	"go.mongodb.org/mongo-driver/mongo"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/tools"
)

// Registry is the ordered list of the modules this binary carries. main.go
// builds the one explicit instance and hands it to the server, the
// worker and the handlers — constructor injection, like every other
// dependency in this repo. Order is presentation order: the sidebar and the
// module cards render it as given.
type Registry struct {
	list  []*Module
	byKey map[string]*Module
}

// NewRegistry builds a registry from the given modules, in order.
func NewRegistry(mods ...*Module) *Registry {
	r := &Registry{byKey: make(map[string]*Module, len(mods))}
	for _, m := range mods {
		r.list = append(r.list, m)
		r.byKey[m.Key] = m
	}
	return r
}

// All returns the modules in registration order.
func (r *Registry) All() []*Module { return r.list }

// Get returns the module with the given key, or nil.
func (r *Registry) Get(key string) *Module { return r.byKey[key] }

// SeedEvents returns the built-in events of every module not in disabled —
// what store.SeedBuiltinEvents should upsert for this configuration.
func (r *Registry) SeedEvents(disabled []string) []models.BuiltinEvent {
	off := disabledSet(disabled)
	var out []models.BuiltinEvent
	for _, m := range r.list {
		if off[m.Key] {
			continue
		}
		out = append(out, m.Seeds...)
	}
	return out
}

// ValidateDisabled checks a disabled_modules list: every key must name a
// registered module, and no module left enabled may require a module the
// list disables (web analytics cannot run without event analytics).
func (r *Registry) ValidateDisabled(disabled []string) error {
	off := disabledSet(disabled)
	for k := range off {
		if r.byKey[k] == nil {
			return fmt.Errorf("unknown module: %s", k)
		}
	}
	for _, m := range r.list {
		if off[m.Key] {
			continue
		}
		for _, req := range m.Requires {
			if off[req] {
				return fmt.Errorf("%s requires %s — disable %s too, or keep %s enabled",
					m.Key, req, m.Key, req)
			}
		}
	}
	return nil
}

// EnsureIndexes runs every registered module's index setup — enabled or
// not, since a disabled module's data may already exist on disk.
func (r *Registry) EnsureIndexes(ctx context.Context, db *mongo.Database) error {
	for _, m := range r.list {
		if m.Indexes == nil {
			continue
		}
		if err := m.Indexes(ctx, db); err != nil {
			return fmt.Errorf("module %s indexes: %w", m.Key, err)
		}
	}
	return nil
}

func disabledSet(disabled []string) map[string]bool {
	out := make(map[string]bool, len(disabled))
	for _, k := range disabled {
		out[k] = true
	}
	return out
}

// OptIn returns the keys of the modules that start switched off.
func (r *Registry) OptIn() []string {
	var out []string
	for _, m := range r.list {
		if m.OptIn {
			out = append(out, m.Key)
		}
	}
	return out
}

// Tools returns every registered module's tools in registry order, enabled
// or not; tools.Offered filters them by the project's enabled set.
func (r *Registry) Tools() []tools.Tool {
	var out []tools.Tool
	for _, m := range r.list {
		out = append(out, m.Tools...)
	}
	return out
}
