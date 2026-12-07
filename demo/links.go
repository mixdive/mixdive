package demo

import (
	"sort"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/modules/events"
)

// applyPropertyLinks derives the references property links make, the way the events module's EventRefs hook does for the
// worker: on every occurrence of an event whose case linked a property to a
// model, the property's value names an entity of that model, appended to
// the occurrence's references unless already there. Run once per generated
// dataset, after the identity merge, before any snapshot is cut. The demo's
// links count as set before its window opened, so every occurrence gets
// them — the forward-only rule has nothing earlier to leave out.
func applyPropertyLinks(ds *Dataset) {
	links := map[string]map[string]string{}
	for _, ev := range ds.Events {
		if len(ev.PropertyLinks) > 0 {
			links[ev.Key] = ev.PropertyLinks
		}
	}
	if len(links) == 0 {
		return
	}
	for i := range ds.Occurrences {
		o := &ds.Occurrences[i]
		props := links[o.EventKey]
		if props == nil {
			continue
		}
		for _, prop := range sortedKeys(props) {
			id := events.LinkedId(o.Properties[prop])
			model := props[prop]
			if id == "" || model == models.UserModelKey || hasRef(o.Models, model, id) {
				continue
			}
			// A fresh slice: a case may build several occurrences' lists
			// from one backing array, and appending in place could reach
			// into a neighbour's.
			o.Models = append(append([]models.ModelRef(nil), o.Models...), models.ModelRef{Model: model, Id: id})
		}
	}
}

func hasRef(refs []models.ModelRef, model, id string) bool {
	for _, r := range refs {
		if r.Model == model && r.Id == id {
			return true
		}
	}
	return false
}

func sortedKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
