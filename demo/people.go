package demo

import (
	"sort"

	"github.com/mixdive/mixdive/module"
)

// people lists the sample's users as of now, the most recently seen
// first (ties by id, so the order is the same on every instance) — what a
// module that brings its own sample draws its people from (module.DemoDeps).
func (s *Source) people() []module.DemoPerson {
	snap := s.Snapshot()
	out := make([]module.DemoPerson, 0, len(snap.users))
	for _, u := range snap.users {
		p := u.profile
		name := p.Name
		if name == "" {
			name = p.Username
		}
		out = append(out, module.DemoPerson{
			Id: p.UserId, Name: name, Picture: p.Picture,
			FirstSeen: p.FirstSeen, LastSeen: p.LastSeen,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].LastSeen.Equal(out[j].LastSeen) {
			return out[i].LastSeen.After(out[j].LastSeen)
		}
		return out[i].Id < out[j].Id
	})
	return out
}
