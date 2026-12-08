// Package platform holds the operations above any one project's data:
// creating the organization and its projects, and deleting a project or its
// collected data. A deletion is marked on the project by the request that
// asks for it (deleting_at, purging_at), so the project disappears from
// every screen and every API key at once; the slow part — removing the data
// — is done by the minute tick (Runner.Continue), and can stop and resume
// without anybody seeing a half-deleted project.
package platform

import (
	"context"
	"errors"
	"log"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/module"
	"github.com/mixdive/mixdive/queue"
	"github.com/mixdive/mixdive/store"
)

// MaxNameLen caps organization and project names.
const MaxNameLen = 80

// ErrName is returned for an empty or overlong name.
var ErrName = errors.New("a name between 1 and 80 characters is required")

// CleanName trims a name and checks its length.
func CleanName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" || len([]rune(name)) > MaxNameLen {
		return "", ErrName
	}
	return name, nil
}

// CreateOrganization creates the server's organization with its first
// project and makes the account its owner — the setup form's work.
func CreateOrganization(ctx context.Context, s *store.Store, reg *module.Registry, accountId, orgName, projectName string) (*models.Organization, *models.Project, error) {
	orgName, err := CleanName(orgName)
	if err != nil {
		return nil, nil, err
	}
	if projectName, err = CleanName(projectName); err != nil {
		return nil, nil, err
	}
	now := time.Now().UTC()
	org := models.Organization{Id: models.NewId(), Name: orgName, CreatedAt: now}
	if _, err := s.Platform(store.ColOrganizations).InsertOne(ctx, org); err != nil {
		return nil, nil, err
	}
	m := models.Membership{Id: models.NewId(), AccountId: accountId, OrgId: org.Id, Role: models.RoleOwner, CreatedAt: now}
	if _, err := s.Platform(store.ColMemberships).InsertOne(ctx, m); err != nil {
		return nil, nil, err
	}
	p, err := CreateProject(ctx, s, reg, org.Id, projectName)
	if err != nil {
		return nil, nil, err
	}
	return &org, p, nil
}

// CreateProject creates a project in an organization, every module enabled
// except the opt-in ones, and its built-in events seeded, so its first
// screens have something to name before the first event arrives.
func CreateProject(ctx context.Context, s *store.Store, reg *module.Registry, orgId, name string) (*models.Project, error) {
	name, err := CleanName(name)
	if err != nil {
		return nil, err
	}
	p := models.Project{
		Id: models.NewId(), OrgId: orgId, Name: name,
		RetentionDays: models.DefaultRetentionDays, CreatedAt: time.Now().UTC(),
		DisabledModules: reg.OptIn(), KnownModules: reg.OptIn(),
	}
	if _, err := s.Platform(store.ColProjects).InsertOne(ctx, p); err != nil {
		return nil, err
	}
	if err := s.SeedBuiltinEvents(ctx, store.Scope{ProjectId: p.Id}, reg.SeedEvents(p.DisabledModules)); err != nil {
		return nil, err
	}
	return &p, nil
}

// IntroduceModules switches every opt-in module off in the projects that
// have not met it yet — the projects created before this binary carried
// it — and records that they have, so an admin who turns it on later is
// never overruled. Run at startup; a project already introduced is not
// touched, so it costs one query per opt-in module.
func IntroduceModules(ctx context.Context, s *store.Store, reg *module.Registry) error {
	for _, key := range reg.OptIn() {
		res, err := s.Platform(store.ColProjects).UpdateMany(ctx,
			bson.M{"known_modules": bson.M{"$ne": key}},
			bson.M{"$addToSet": bson.M{"disabled_modules": key, "known_modules": key}})
		if err != nil {
			return err
		}
		if res.ModifiedCount > 0 {
			log.Printf("platform: module %s starts switched off in %d existing project(s)", key, res.ModifiedCount)
		}
	}
	return nil
}

// ---- deletion ----

// Runner marks deletions and finishes them. The requests mark; the minute
// tick finishes (Continue). Nothing runs in the background.
type Runner struct {
	S   *store.Store
	Reg *module.Registry
	Q   *queue.Queue
}

// DeleteProject marks a project deleted — gone from every screen and every
// API key at once. The next tick deletes its data.
func (r *Runner) DeleteProject(ctx context.Context, projectId string) error {
	now := time.Now().UTC()
	if _, err := r.S.Platform(store.ColProjects).UpdateOne(ctx,
		bson.M{"_id": projectId, "deleting_at": bson.M{"$exists": false}},
		bson.M{"$set": bson.M{"deleting_at": now}}); err != nil {
		return err
	}
	r.S.InvalidateProject(projectId)
	return nil
}

// PurgeData marks a project's collected data for deletion, keeping the
// project, its settings and its apps — "Delete all collected data". The
// project stays marked until the tick has deleted the data, seeded the
// built-in events of the enabled modules again and restarted the pipeline
// totals at zero.
func (r *Runner) PurgeData(ctx context.Context, projectId string) error {
	now := time.Now().UTC()
	if _, err := r.S.Platform(store.ColProjects).UpdateOne(ctx,
		bson.M{"_id": projectId, "purging_at": bson.M{"$exists": false}, "deleting_at": bson.M{"$exists": false}},
		bson.M{"$set": bson.M{"purging_at": now}}); err != nil {
		return err
	}
	r.S.InvalidateProject(projectId)
	return nil
}

// Continue runs every marked purge and project deletion, called by the minute tick within its budget (ctx's deadline).
// Each step is idempotent, so a run the budget cuts short — or one whose
// process died — is picked up where it stopped by the next tick. Only one
// tick runs at a time, so two runs of the same deletion never overlap.
func (r *Runner) Continue(ctx context.Context) {
	for _, field := range []string{"purging_at", "deleting_at"} {
		ids, err := r.projectIds(ctx, bson.M{field: bson.M{"$exists": true}})
		if err != nil {
			log.Printf("platform: deletions: %v", err)
			return
		}
		for _, id := range ids {
			if ctx.Err() != nil {
				return
			}
			if field == "purging_at" {
				err = r.finishPurge(ctx, id)
			} else {
				err = r.finishProjectDeletion(ctx, id)
			}
			if err != nil {
				log.Printf("platform: project %s: %v", id, err)
			}
		}
	}
}

func (r *Runner) finishPurge(ctx context.Context, projectId string) error {
	sc := store.Scope{ProjectId: projectId}
	if err := r.S.DeleteProjectData(ctx, sc, store.CollectedDataCollections); err != nil {
		return err
	}
	if err := r.Q.ResetTotals(ctx, projectId); err != nil {
		return err
	}
	p, err := r.S.FindProject(ctx, projectId)
	if err != nil {
		return err
	}
	if err := r.S.SeedBuiltinEvents(ctx, sc, r.Reg.SeedEvents(p.DisabledModules)); err != nil {
		return err
	}
	_, err = r.S.Platform(store.ColProjects).UpdateByID(ctx, projectId, bson.M{"$unset": bson.M{"purging_at": ""}})
	r.S.InvalidateProject(projectId)
	log.Printf("platform: collected data of project %s deleted", projectId)
	return err
}

func (r *Runner) finishProjectDeletion(ctx context.Context, projectId string) error {
	if err := r.S.DeleteProjectData(ctx, store.Scope{ProjectId: projectId}, store.ProjectCollections); err != nil {
		return err
	}
	if err := r.Q.ResetTotals(ctx, projectId); err != nil {
		return err
	}
	// Accounts that last opened this project land elsewhere next time.
	if _, err := r.S.Platform(store.ColAccounts).UpdateMany(ctx, bson.M{"last_project_id": projectId},
		bson.M{"$unset": bson.M{"last_project_id": ""}}); err != nil {
		return err
	}
	if _, err := r.S.Platform(store.ColProjects).DeleteOne(ctx, bson.M{"_id": projectId}); err != nil {
		return err
	}
	r.S.InvalidateProject(projectId)
	log.Printf("platform: project %s deleted", projectId)
	return nil
}

func (r *Runner) projectIds(ctx context.Context, filter bson.M) ([]string, error) {
	cur, err := r.S.Platform(store.ColProjects).Find(ctx, filter, options.Find().SetProjection(bson.M{"_id": 1}))
	if err != nil {
		return nil, err
	}
	var rows []struct {
		Id string `bson:"_id"`
	}
	if err := cur.All(ctx, &rows); err != nil {
		return nil, err
	}
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.Id
	}
	return out, nil
}

// ---- reads shared by the console ----

// Membership returns an account's membership in an organization, or
// mongo.ErrNoDocuments.
func Membership(ctx context.Context, s *store.Store, accountId, orgId string) (*models.Membership, error) {
	var m models.Membership
	if err := s.Platform(store.ColMemberships).FindOne(ctx,
		bson.M{"account_id": accountId, "org_id": orgId}).Decode(&m); err != nil {
		return nil, err
	}
	return &m, nil
}
