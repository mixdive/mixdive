// Package demo is Mixdive's demo mode (IS_DEMO=1): a sample company,
// Acme Ecommerce Company, written into the database so every screen of the
// console has data to show — for trying Mixdive out, for testing, and for
// screenshots. It is off unless the server starts with IS_DEMO=1.
//
// The sample is generated, not stored: case.go, catalog.go and sim.go
// simulate the company day by day — people, devices, web and app sessions,
// orders, tickets — as the raw facts its clients would have sent. Those
// facts become the requests the clients would have made (requests.go), the
// requests go into the queue exactly as the ingest handlers enqueue them,
// and the real worker processes them. Every number a screen shows is
// therefore computed by production code; the demo adds no read path of its
// own and needs no change when a screen is added or changed.
//
// What a request cannot carry is written the way the setup form and an
// admin would have written it (setup.go): the organization, its projects
// and members, the apps, the events' and models' names and descriptions,
// the property flags and links, and the visitor devices older than the
// sample's history.
//
// The sample keeps arriving: the configuration records how far its traffic
// has been sent (models.DemoState), starting the server sends whatever
// happened since and processes it before the server listens, and every
// minute tick sends the past minute's traffic before it processes the
// queue. A demo left running stays current, and one started again after a
// week catches up on the week.
//
// Safety: demo mode only ever writes into an empty database or one it
// filled itself. A database holding a real installation is refused before
// anything is written, and when MONGODB_URI names no database the demo
// uses its own (store.DemoDatabase), never the installation's default.
package demo

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/module"
	"github.com/mixdive/mixdive/queue"
	"github.com/mixdive/mixdive/store"
	"github.com/mixdive/mixdive/worker"
)

// Account is one member of the sample organization: the account, its role
// and the password the sign-in page offers.
type Account struct {
	models.Account
	Role models.Role
}

// EventDef is a registered event as the sample's admins set it up: the
// event's name, description, hidden and favorite flags, plus the property
// keys flagged for a "By <key>" breakdown card and the properties linked to
// a data model (property key → model key).
type EventDef struct {
	models.Event
	ReportProperties []string
	PropertyLinks    map[string]string
}

// Session is one visitor session as the web tag produces it: a device, a
// session id, the session's technology, language, geography and
// acquisition, and the duration its end beacon reported. Its page views
// and events are the occurrences carrying the same device and session ids.
type Session struct {
	DeviceId  string
	SessionId string
	// UserId is the identified user, when the session carried one.
	UserId string

	AppId    string
	Platform models.Platform
	Version  string

	Started  time.Time
	LastSeen time.Time
	// DurationSeconds is the session_end beacon's value; zero when the
	// beacon never arrived.
	DurationSeconds int64

	Os, OsVersion           string
	Browser, BrowserVersion string
	DeviceType              string
	Resolution              string
	Language                string
	Country, City           string
	ReferrerDomain          string
	UtmSource, UtmMedium    string
	UtmCampaign             string
}

// Device is a visitor device first seen before the sample's history: what
// the earlier traffic left behind is written directly, so the device's
// visits inside the history count as returning, not new.
type Device struct {
	Id        string
	FirstSeen time.Time
}

// FailedItem is a request the sample's clients got wrong. It is sent like
// the others and fails in the worker, so Settings → Storage and Logs show
// what a failure looks like.
type FailedItem struct {
	AppId      string
	Reason     string
	Sample     string
	ReceivedAt time.Time
}

// Dataset is everything the simulation generates for one UTC day: the
// company's setup and the raw facts its clients sent, timestamped up to the
// end of that day. A case states what happened, never a number a report
// shows.
type Dataset struct {
	Organization models.Organization
	// Projects are the organization's projects. Every request goes to the
	// first; the others are set up and wait for their first event.
	Projects []models.Project
	// ServerUrl is the address the company's clients send to — what the
	// console's integration snippets show.
	ServerUrl string
	Accounts  []Account
	Apps      []models.App
	Events    []EventDef
	Models    []models.EntityModel
	// Entities are the model records with their data, users and links.
	Entities []models.Entity
	// Users are the profiles.
	Users []models.User
	// Occurrences are the events.
	Occurrences []models.Occurrence
	// Sessions are the web-tag sessions the web occurrences belong to.
	Sessions []Session
	// Devices are the visitor devices older than the history.
	Devices []Device
	// Failed are the requests that fail.
	Failed []FailedItem
}

// Company is the sample organization's name.
const Company = companyName

// ErrRealInstallation is returned by Start for a database that holds an
// installation demo mode did not create.
var ErrRealInstallation = errors.New("this database holds a Mixdive installation of its own; demo mode only fills an empty database or the one it filled before — " +
	"point MONGODB_URI at another database (with no database in the URI, demo mode uses " + store.DemoDatabase + ")")

// Options configure demo mode.
type Options struct {
	// PhotoBase is the origin the sample users' profile photos are served
	// from (Photo) — the server as a browser on this machine reaches it,
	// e.g. http://localhost:8080. Empty keeps the photo addresses the
	// sample states, on hosts nobody serves, and the console shows
	// initials.
	PhotoBase string
	// Days, when positive, starts a new sample's traffic Days days back
	// (today included) instead of at the start of its history. Tests load
	// a short window this way.
	Days int
	// Now is the clock; time.Now when nil.
	Now func() time.Time
	// Logf receives the progress lines; log.Printf when nil.
	Logf func(format string, args ...any)
}

// Demo is a running demo: the sample company in the store's database,
// kept current by Tick.
type Demo struct {
	s    *store.Store
	q    *queue.Queue
	reg  *module.Registry
	opts Options

	// The dataset of the current UTC day, generated once a day: the
	// simulation takes a few hundred milliseconds.
	mu  sync.Mutex
	day time.Time
	ds  *Dataset
}

// Start opens demo mode on the store's database: on an empty database it
// sets the sample company up, and on one it filled before it writes the
// members again, so the sign-in form finds the account it is filled in
// with. Then it sends the traffic that happened since the last send (the
// whole history the first time) and processes the queue until it is
// empty. It returns once every screen shows the sample up to now. A
// database demo mode did not fill is refused with ErrRealInstallation
// before anything is written.
func Start(ctx context.Context, s *store.Store, reg *module.Registry, opts Options) (*Demo, error) {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Logf == nil {
		opts.Logf = log.Printf
	}
	d := &Demo{s: s, q: queue.New(s), reg: reg, opts: opts}
	started := time.Now()
	now := d.now()
	ds := d.dataset(now)

	conf, err := s.GetConfiguration(ctx)
	switch {
	case errors.Is(err, mongo.ErrNoDocuments):
		from := time.Time{}
		if opts.Days > 0 {
			from = now.Truncate(24*time.Hour).AddDate(0, 0, -(opts.Days - 1))
		}
		d.opts.Logf("demo: setting up %s", Company)
		if err := d.setup(ctx, ds, from, now); err != nil {
			return nil, fmt.Errorf("set up %s: %w", Company, err)
		}
	case err != nil:
		return nil, fmt.Errorf("read the configuration: %w", err)
	case conf.Demo == nil:
		return nil, ErrRealInstallation
	default:
		if err := d.writeMembers(ctx, ds); err != nil {
			return nil, fmt.Errorf("write the members of %s: %w", Company, err)
		}
	}

	n, err := d.send(ctx, ds, now)
	if err != nil {
		return nil, err
	}
	if n > 0 {
		d.opts.Logf("demo: %d requests of %s's traffic queued, processing them", n, Company)
	}
	if err := d.process(ctx); err != nil {
		return nil, err
	}
	if n > 0 {
		d.opts.Logf("demo: %s is up to date (%s)", Company, time.Since(started).Round(time.Second))
	}
	return d, nil
}

// Tick sends the sample's traffic since the last send. The minute tick runs
// it before it processes the queue, so the traffic is processed in the same
// tick. A failure is logged and the traffic is sent by a later tick.
func (d *Demo) Tick(ctx context.Context) {
	now := d.now()
	if _, err := d.send(ctx, d.dataset(now), now); err != nil {
		d.opts.Logf("demo: %v", err)
	}
}

// SignIn is what the sign-in form opens filled in with: the company, the
// demo account and the sample's public password.
func (d *Demo) SignIn() *handlers.DemoSignIn {
	return &handlers.DemoSignIn{Company: Company, Email: DemoEmail, Password: Password}
}

func (d *Demo) now() time.Time { return d.opts.Now().UTC() }

// dataset returns the sample generated for now's UTC day.
func (d *Demo) dataset(now time.Time) *Dataset {
	day := now.Truncate(24 * time.Hour)
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.ds == nil || !d.day.Equal(day) {
		d.ds, d.day = generate(day), day
	}
	return d.ds
}

// send queues the requests of everything the sample did after the last
// send and up to now, then records now as sent, and returns how many
// requests it queued. Requests of an app an admin switched off in the
// console are dropped, as ingest would refuse its key; an app the sample
// itself switches off keeps the history it sent while it was on. Nothing is
// sent while the store project is being deleted or its data purged: the
// traffic waits for a later send.
//
// The requests are queued before the send is recorded, so a send cut short
// is sent again whole: every occurrence carries its id and every record
// merges, so a resend moves no number.
func (d *Demo) send(ctx context.Context, ds *Dataset, now time.Time) (int, error) {
	conf, err := d.s.GetConfiguration(ctx)
	if err != nil {
		return 0, fmt.Errorf("read the configuration: %w", err)
	}
	if conf.Demo == nil {
		return 0, ErrRealInstallation
	}
	from := conf.Demo.SentUntil
	if !now.After(from) {
		return 0, nil
	}
	p, err := d.s.FindProject(ctx, storeProjectId)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return 0, nil // deleted from the console: nothing to send to
	}
	if err != nil {
		return 0, fmt.Errorf("read the project: %w", err)
	}
	if p.DeletingAt != nil || p.PurgingAt != nil {
		return 0, nil
	}
	apps, err := d.sendingApps(ctx, ds)
	if err != nil {
		return 0, fmt.Errorf("read the apps: %w", err)
	}
	n, err := enqueue(ctx, d.q, apps, plan(ds, from, now, d.opts.PhotoBase))
	if err != nil {
		return 0, fmt.Errorf("queue the traffic: %w", err)
	}
	if _, err := d.s.Platform(store.ColConfig).UpdateByID(ctx, models.ConfigurationId,
		bson.M{"$set": bson.M{"demo.sent_until": now}}); err != nil {
		return 0, fmt.Errorf("record the send: %w", err)
	}
	return n, nil
}

// sendingApps returns the store project's apps whose requests are sent, by
// id: all but the ones an admin switched off in the console.
func (d *Demo) sendingApps(ctx context.Context, ds *Dataset) (map[string]*models.App, error) {
	stated := map[string]bool{}
	for _, a := range ds.Apps {
		stated[a.Id] = a.Active
	}
	sc := store.Scope{ProjectId: storeProjectId}
	cur, err := d.s.Data(sc).C(store.ColApps).Find(ctx, bson.M{})
	if err != nil {
		return nil, err
	}
	var rows []models.App
	if err := cur.All(ctx, &rows); err != nil {
		return nil, err
	}
	out := make(map[string]*models.App, len(rows))
	for i := range rows {
		if rows[i].Active || !stated[rows[i].Id] {
			out[rows[i].Id] = &rows[i]
		}
	}
	return out, nil
}

// processEvery is how often process reports progress.
const processEvery = 10 * time.Second

// processWaitLimit is how long process waits for items released for a
// retry before it gives up on them; a later tick processes them.
const processWaitLimit = 5 * time.Minute

// process runs the worker until nothing is left to process, as the minute
// ticks would, only without waiting a minute between them. An item
// released for a retry is picked up once its delay has passed.
func (d *Demo) process(ctx context.Context) error {
	sc := store.Scope{ProjectId: storeProjectId}
	total, err := d.q.Waiting(ctx, sc)
	if err != nil || total == 0 {
		return err
	}
	w := worker.New(d.s, d.q, d.reg)
	failed, idleSince := 0, time.Time{}
	for {
		p, f, err := w.Drain(ctx, time.Now().Add(processEvery), worker.DrainParallel*2)
		failed += f
		if err != nil {
			return fmt.Errorf("process the traffic: %w", err)
		}
		waiting, err := d.q.Waiting(ctx, sc)
		if err != nil {
			return fmt.Errorf("process the traffic: %w", err)
		}
		if waiting == 0 {
			break
		}
		if p+f > 0 {
			idleSince = time.Time{}
			d.opts.Logf("demo: %d of %d requests processed", total-waiting, total)
			continue
		}
		// Only requests released for a retry are left: wait for them.
		if idleSince.IsZero() {
			idleSince = time.Now()
		} else if time.Since(idleSince) > processWaitLimit {
			d.opts.Logf("demo: %d requests wait for a retry; the minute tick will process them", waiting)
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(processEvery):
		}
	}
	if failed > 0 {
		d.opts.Logf("demo: %d requests failed — the sample's malformed requests, listed under Settings → Logs", failed)
	}
	return nil
}

// photoPath is where demo mode serves the sample users' profile photos.
const photoPath = "/demo/photos/"

// photoURL is the photo address a profile carries: a photo the sample
// states on a host under the reserved .example domain — which nobody can
// serve — is drawn by this server instead (Photo), under the same name.
func photoURL(stated, base string) string {
	if base == "" {
		return stated
	}
	host, file, ok := strings.Cut(strings.TrimPrefix(stated, "https://"), "/")
	if !ok || !strings.HasSuffix(host, ".example") {
		return stated
	}
	name := strings.TrimSuffix(file, ".png")
	name = strings.ToLower(strings.ReplaceAll(name, "/", "-"))
	if !photoName.MatchString(name) {
		return stated
	}
	return strings.TrimRight(base, "/") + photoPath + name + ".svg"
}
