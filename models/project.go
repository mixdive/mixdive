package models

import "time"

// DefaultRetentionDays is the raw-occurrence retention window a new project
// starts with. An admin changes it per project under Settings → Storage.
const DefaultRetentionDays = 90

// Project is the scope every piece of collected data belongs to. An
// organization has one or more projects; each has its own apps and keys,
// its own modules, its own retention window and its own data.
//
// Two mechanisms keep projects apart in the shared database, and both are
// enforced by the store: project_id on every collected document, added to
// every operation by store.ProjectData, and project-prefixed document ids
// for everything keyed by a client-supplied string (store.Scope.Id).
type Project struct {
	Id    string `bson:"_id"` // sorted UUID (models.NewId)
	OrgId string `bson:"org_id"`
	Name  string `bson:"name"`
	// RetentionDays is how long raw occurrences are kept before the
	// tick's hourly prune removes them.
	RetentionDays int `bson:"retention_days"`
	// DisabledModules lists the feature modules an admin turned off —
	// chosen on the welcome screen after the project is created, managed
	// under Settings → Modules. Absent means every module is enabled.
	DisabledModules []string `bson:"disabled_modules,omitempty"`
	// ModulesChosen flips true on the first module-selection save: until
	// then the console greets admins with the welcome screen.
	ModulesChosen bool `bson:"modules_chosen,omitempty"`
	// KnownModules lists the opt-in modules this project has been offered.
	// An opt-in module starts in DisabledModules once, when the project
	// first meets it (at creation, or when a new version brings it), and
	// is never switched off again by the server after an admin turns it on.
	KnownModules []string `bson:"known_modules,omitempty"`
	// DeletingAt is set when the project is deleted (on its own or with its
	// organization). From that moment nobody sees it and its keys stop
	// working; the minute tick deletes its data and then the project
	// itself.
	DeletingAt *time.Time `bson:"deleting_at,omitempty"`
	// PurgingAt is set while "Delete all collected data" runs: the data is
	// being deleted, the project and its settings stay.
	PurgingAt *time.Time `bson:"purging_at,omitempty"`
	CreatedAt time.Time  `bson:"created_at"`
}

// ModuleEnabled reports whether a feature module is enabled in this
// project. Nil-safe and default-on.
func (p *Project) ModuleEnabled(key string) bool {
	if p == nil {
		return true
	}
	for _, k := range p.DisabledModules {
		if k == key {
			return false
		}
	}
	return true
}

// Retention is the project's retention window, DefaultRetentionDays when
// unset.
func (p *Project) Retention() int {
	if p == nil || p.RetentionDays <= 0 {
		return DefaultRetentionDays
	}
	return p.RetentionDays
}
