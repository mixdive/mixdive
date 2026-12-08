// Command mixdive runs Mixdive from one binary and one image: the ingest
// API, the console's API and the embedded web app, against one MongoDB.
//
// There is no other process and no background work. An ingest request
// stores what it received and answers; the minute tick — POST /api/tick,
// called once a minute by the installation's scheduler (the clock service
// in compose.yaml, a Cloud Scheduler job, a cron line) — processes the queue
// and does the housekeeping. The same binary therefore runs unchanged on a
// VM and on a server that only gets CPU while it answers a request.
//
// One switch, off by default: IS_DEMO=1 serves the console from a sample
// company kept in memory (package demo), read-only, with no MongoDB and
// nothing to call on a schedule.
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"github.com/mixdive/mixdive/config"
	"github.com/mixdive/mixdive/demo"
	"github.com/mixdive/mixdive/module"
	"github.com/mixdive/mixdive/modules/entities"
	"github.com/mixdive/mixdive/modules/events"
	"github.com/mixdive/mixdive/modules/feedback"
	"github.com/mixdive/mixdive/modules/users"
	"github.com/mixdive/mixdive/modules/webstats"
	"github.com/mixdive/mixdive/platform"
	"github.com/mixdive/mixdive/queue"
	"github.com/mixdive/mixdive/server"
	"github.com/mixdive/mixdive/store"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("mixdive: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if cfg.Demo {
		serveDemo(ctx, cfg)
		return
	}

	s, err := store.Connect(ctx, cfg.MongoURI)
	if err != nil {
		log.Fatalf("mixdive: cannot connect to MongoDB (set MONGODB_URI): %v", err)
	}
	defer func() { _ = s.Client.Disconnect(context.Background()) }()

	// The feature-module registry — THE explicit list of what this binary
	// carries, in presentation order. Everything else (routes, worker hooks,
	// seeding, the Modules settings screen) derives from it.
	reg := module.NewRegistry(
		events.Mod(s),
		webstats.Mod(s),
		users.Mod(s),
		entities.Mod(s),
		feedback.Mod(s),
	)
	if err := reg.EnsureIndexes(ctx, s.Database()); err != nil {
		log.Fatalf("mixdive: module indexes: %v", err)
	}
	// A database written by the single-project server is not opened.
	if err := s.CheckPlatform(ctx); err != nil {
		log.Fatalf("mixdive: %v", err)
	}
	// An opt-in module this binary brings for the first time starts
	// switched off in the projects that already exist.
	if err := platform.IntroduceModules(ctx, s, reg); err != nil {
		log.Fatalf("mixdive: %v", err)
	}

	serve(ctx, cfg, server.New(s, queue.New(s), reg, server.Options{}))
}

// serveDemo runs demo mode: the console over the sample company in memory.
// The registry is built without a store; the demo reads only the modules'
// names and descriptions. MONGODB_URI is not read.
func serveDemo(ctx context.Context, cfg config.Config) {
	reg := module.NewRegistry(events.Mod(nil), webstats.Mod(nil), users.Mod(nil), entities.Mod(nil), feedback.Mod(nil))
	src := demo.NewSource()
	started := time.Now()
	src.Snapshot()
	log.Printf("mixdive: demo: %s generated in %s; open http://localhost:%s, the sign-in form is filled in with %s and the password %q",
		demo.Company, time.Since(started).Round(time.Millisecond), cfg.Port, demo.DemoEmail, demo.Password)
	serve(ctx, cfg, demo.Server(reg, src))
}

// serve runs the HTTP server until ctx is cancelled, then shuts down
// gracefully: stop accepting requests and let in-flight ones finish — a
// tick working through the queue among them. The wait is bounded to fit
// typical stop windows (Docker and Cloud Run give 10 s before SIGKILL); an
// item a tick leaves unfinished keeps its lease and is taken over by the
// next tick once it runs out.
func serve(ctx context.Context, cfg config.Config, handler http.Handler) {
	srv := &http.Server{
		Addr:    ":" + cfg.Port,
		Handler: handler,
	}
	go func() {
		log.Printf("mixdive: listening on :%s", cfg.Port)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("mixdive: server error: %v", err)
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("mixdive: shutdown error: %v", err)
	}
}
