# Agent instructions

The briefing for AI coding assistants working in this repository. Humans: [CONTRIBUTING.md](CONTRIBUTING.md) says the same in fewer words.

## What Mixdive is

Product analytics you run yourself, free and open source under the AGPL-3.0: send an event, get its report screen. One Go binary (ingest API, console API, embedded React console) and one MongoDB serve one organization and as many projects as it needs. There is no second process: ingest requests store, and a minute tick processes (below). The setup form creates the organization, its first project and its first owner; owners and admins add everyone else; projects send data with their own API keys. There is no hosted edition and no paid one: every feature is in this repository. The client SDKs live in sibling repositories and implement [`docs/ingest-api.md`](docs/ingest-api.md).

## Decisions that are not up for change in a pull request

- **One container, one database.** Never add Redis, Kafka, ClickHouse or a second storage system. The queue is a MongoDB collection.
- **No event definitions, no schema validation.** Events, data models, records and user roles register themselves on first receipt.
- **Receiving is isolated from processing.** An ingest request checks the API key and the size, stores the raw body in the queue and answers 202, nothing more. Receiving therefore costs one insert however far behind processing is, and nothing acknowledged is ever lost. Processing is the minute tick's job, at least once and idempotent; reports trail ingest by up to about a minute, longer while a backlog is worked off.
- **No work between requests.** The server runs no worker loop, no ticker and no goroutine that outlives a request. Processing, retention and deletions are done by the minute tick, `POST /api/tick`, which something outside the server calls once a minute (the `clock` service in `compose.yaml`, a Cloud Scheduler job, a cron line). The same binary therefore runs unchanged on a VM and on a server that only gets CPU while it answers a request.
- **Accumulate, never correlate.** Each queue item merges data or moves a counter on its own. No correlation window, no ordering requirement, no cross-item coordination in the worker. The tick processes several items at once, so two items of one request may be processed in either order.
- **User ids are always client-supplied.** Mixdive never generates a user id. Every other id may be generated when a payload omits one.
- **An item may relate to several users, each with a role** (default `actor`). Roles are free text. "Likes I gave" (`actor`) and "likes I received" (`owner`) stay two numbers.
- **The wire contract only grows.** Anything a client sends is defined in `docs/ingest-api.md`; changes are additive, and an SDK never sends a field the contract does not define.
- **Three environment variables.** The server reads `MONGODB_URI` and `PORT`, plus `IS_DEMO`, nothing else. Anything a person might change is a setting with a screen. Every server is the same product; `IS_DEMO=1` (below), off unless set, fills the database with a sample company and changes nothing else about the server. A value `config.Load` cannot read stops the server at startup.
- **No project ever sees another's data.** Isolation is enforced by the store, not by care in each handler (below). A change that weakens any of its layers is not up for a pull request.
- **Nothing leaves the server unasked.** The one outbound call the server makes on its own is the new-version check (below). Once an owner or admin turns on the sign-in captcha, each sign-in also asks Cloudflare (below). The console loads nothing from a third party except the captcha widget, and only while the captcha is on.
- **Nobody signs up.** Accounts are created by the setup form (the first owner) and by owners and admins under Settings → Members. There is no public route that creates an account, an organization or a project.

## Code conventions

- **Flat layout.** Packages at the repository root, `main.go` at the root. No `internal/`, no `cmd/`. One subtree: `modules/<key>/` (one Go package per feature module).
- **One handler per file.** A handler is a constructor that receives every dependency as an argument and returns `gin.HandlerFunc`, e.g. `func Setup(s *store.Store, reg *module.Registry) gin.HandlerFunc`. Shared helpers live in `handlers/handlers.go`, which also holds the route map.
- **One model per file** under `models/`, with any method directly beneath the struct. A struct only one module reads lives in that module.
- **`Id`, never `ID`** in Go names. Generated ids are sorted UUIDs (UUIDv7) from `models.NewId()`; session tokens and API keys use `handlers.NewToken` (crypto/rand). Client-supplied ids are kept as sent: `Event.Key`, `User.UserId`, `EntityModel.Key`, `Entity.EntityId`, and an occurrence id when the payload carried one.
- The product word is "data model" (a kind of thing, "post") and "record" (one of them, "p1"). In Go they are `EntityModel` and `Entity`, because `models` already names the package of data structs.
- **Comments explain the code as it is.** No requirement codes, ticket numbers, dates of decisions or names of people. A TODO says what is missing, and cites a GitHub issue when there is one: `// TODO(#123): …`.
- Stack: Go + Gin, `mongo-driver`, bcrypt, `google/uuid`, `mileusna/useragent`. Console: React + react-router + Vite + TypeScript, embedded through `web/embed.go`. An empty `web/dist/.gitkeep` is committed so `go build` works before the first console build (such a binary answers every console page with a note to build it); everything else the build writes to `web/dist` is ignored.

## Feature modules

Mixdive is a core (ingest, queue, processing, the minute tick, apps and keys, accounts, the organization, settings, the console shell) with four modules on top: `events` (event analytics), `web` (web analytics, requires `events`), `users` (user analytics) and `entities` (data models). Modules are chosen per project, on the welcome screen of a new project and under Settings → Modules.

- **Disabled means not processed and not shown.** Ingest always accepts and ignores (clients never branch on configuration), the worker moves nothing, routes answer 404 "module disabled", screens leave the menu. Stored data stays and ages out through retention; retention pruning and user deletion run for every module regardless.
- The registry is built once in `main.go` and injected everywhere. Each module lives in `modules/<key>/` (handlers, worker hooks, indexes, its own structs) and `web/src/modules/<key>/` (pages beside the manifest). **An analytics route or screen goes into its module's `Routes` hook and web manifest, never into `server.go`, `App.tsx` or `Sidebar.tsx`.**
- The worker is a core skeleton: dispatch, wire normalization into `module.EventContext`/`RecordContext`, the occurrence write and exactly-once guard, gates, then the module hooks in registry order (events, webstats, users, entities). Every write beyond the occurrence belongs to a module hook. Hooks run concurrently — the tick processes several items at once — so a hook keeps no unsynchronized state.
- Structs read by two or more modules stay in `models/`; HTTP helpers several modules use are exported from `handlers`. `handlers` never imports a module package.

## The organization, projects and isolation

A server holds **one organization**, created by the setup form together with its first project and its first **owner** (the person filling in the form). The organization cannot be deleted, only renamed; nothing creates a second one. **Accounts** are its members, each with a role (`owner`, `admin`, `member`) that covers every project. A **project** has its own apps and keys, modules, retention and data. The server's own settings (server URL, the captcha, the update check) live in the one configuration document and belong to the organization's owners and admins.

- **People** are added under Settings → Members (`OrgMemberAdd`): name, email, role and a first password, which creates the account. Owners and admins set a new password for anyone else (`OrgMemberUpdate` with `password`, which ends that person's sessions) — the only way back in after a forgotten password, since Mixdive sends no mail — and remove people, which deletes the account (`OrgMemberRemove`). Only an owner makes, changes or removes an owner; the last owner cannot be demoted; nobody removes themselves; your own password is changed under Account, where the current one is asked.
- **Settings → Server** (`web/src/pages/settings/Server.tsx`, `GET`/`PUT /api/server`, `handlers.RequireServerAdmin`): the server URL (always editable), the captcha, the version and the new-version check, and the server's totals. Owners and admins only; everyone else, signed-in members included, gets an unknown path's 404 (`server.TestServerRoutes`).

The console's Settings are grouped by scope, and the subnav and page title say which: **Project** (General, Apps & API keys, Modules, Data models, Storage, Logs) and **Organization** (General, Members, Server). A new panel goes into the group whose data it changes.

## Sign-in protection

- **The failed-sign-in limit** is always on: `handlers.SignInLimit` (10) wrong passwords for one normalized email within `handlers.SignInWindow` (15 min, from the first failure) answer `429` until the window ends, the right password included, unknown emails alike (`sign_in_failures`, TTL on `expires_at`). A successful sign-in clears it. It is checked before anything else in `Login`.
- **The captcha** (Cloudflare Turnstile, package `captcha`) is off until an owner or admin saves a site key and a secret key under Settings → Server; `handlers.SignInGuard.CaptchaPasses` then requires a token on sign-in. Saving the keys takes a token the widget produced with them and verifies it first, so a mismatched pair can never lock everyone out. A token Cloudflare refuses fails the form; Cloudflare unreachable, or no longer accepting the secret key, lets the form through and logs it (nobody signing in can cause either, and the limit still stands). The secret key is never answered by any request. The visitor's address is never sent.

Isolation has five layers; keep every one:

1. **No raw database handle outside `store`.** Code reaches data through `s.Data(sc)` (one project's collections, scoped), `s.Platform(col)` (accounts, the organization, memberships, projects, sessions, config, counters) or `s.AllProjects(col)` (a project collection across every project). `store/access_test.go` lists the only files allowed to call `AllProjects` or `Database`, each with its reason; a new caller needs an entry there.
2. **The scoping layer** (`store/project_data.go`) adds `project_id` to every filter, insert, upsert, update, delete, count, distinct, bulk write and aggregation (with its `$unionWith`/`$lookup`/`$facet` sub-pipelines), refuses a filter or document naming another project, and refuses the stages that could leave the project (`$graphLookup`, `$out`, `$merge`…). Pipeline-style updates may only `$set`/`$addFields`/`$unset` fields other than the project.
3. **Every client-supplied id carries its project**: `sc.Id(eventKey)`, `sc.Id(userId)`, `sc.Id(models.EntityId(m, id))`, occurrence, device and session ids, and every composite aggregate id. There is no unprefixed "first project".
4. **The project comes from the request and membership.** The console sends `X-Project-Id`; `handlers.RequireProject` loads the project and checks the signed-in account is a member of its organization, answering 404 otherwise. The membership check stays even though a server holds one organization: a database can still hold more, and the check costs nothing. Handlers read it as `handlers.ProjectScope(c)` and reach data only through `handlers.Data(c, s)`. Ingest takes the project from the API key's app (`QueueItem.ProjectId`), the worker from that stamp.
5. **Tests.** `server/isolation_test.go` feeds three projects identical traffic (two in one organization, one in another) and walks every GET route the router has (from `r.Routes()`), as each owner, in their own project and in the others'; no answer may carry a sibling project's data, and naming another organization's project answers 404. `TestNoProjectChangesAnother` aims every write at the other projects. A new route with a parameter fails `fillPath` until it says what to call it with. `worker.TestProjectsIsolateCollectedData` and `store.TestProjectDataIsolation` cover the worker and the store.

Deleting a project, a project's collected data or a user is only marked by the request (`deleting_at`, `purging_at`, a user's `deleting` — gone from every screen and key at once); the next minute tick does the deleting (`platform.Runner.Continue`, the users module's `Maintain` hook). Every step is idempotent, so a run the tick's budget cuts short is finished by the next tick. Retention is per project: the tick prunes each project on its own window once an hour. Queue pruning, increment-marker pruning and the queue claim are deliberately cross-project.

## Receiving and processing

- **Ingest** (`handlers.accept`): resolve the API key, check the size, store the items (`queue.EnqueueBatch`, one insert), answer 202. Nothing in the request path processes, so a burst only costs inserts: a busy moment grows the queue and slows reports down, never the answers. Do not add work to this path.
- **The tick** (`worker.Worker.Tick`, `POST /api/tick`): one at a time across the platform and at most once a minute (a lock document in `ticks`; a call sooner does nothing, so the endpoint is public and needs no secret). It gives every project the built-in events of a new version once, prunes once an hour, finishes deletions, then claims and processes the queue, `worker.DrainParallel` items at a time, for the rest of its 50 s budget. All of it inside the request. A backlog larger than one tick gets through carries over to the next.
- **Ids without an id of their own are derived from the queue item**: `<queue item id>:<position>` (`worker.derivedId`). Processing an item twice — a retry, or a tick taking over from one that died — lands on the same occurrences and records, so the guard keeps every counter from moving twice. A generated id there would count the events again (`worker.TestRetriedItemCountsOnce`).
- **No shared sequence counter.** The queue is ordered by its sorted-UUID ids; a counter document every request had to update was the busiest document in the database.
- **Concurrent upserts are retried in the scoping layer.** Two items upserting the same new document both insert, and MongoDB refuses one with a duplicate key (it retries on its own only when the filter is exactly the unique key, never ours, which also names the project). The refused write applied nothing, so `store.Coll` runs it once more; for a bulk write, only the refused upserts. Without it, the retried occurrence would skip its counters for good (`store.TestConcurrentUpsertsLoseNothing`).

## Worker and read invariants

Easy to break, expensive to notice:

- **Only an occurrence moves a report counter** (event totals, per-user and per-record counts). A model record merges data and materializes references, idempotent by construction. The one exception is a record's `data_inc`, which adds to data fields and is therefore guarded by its `inc_id` marker (`inc_markers`, guard-first like the occurrence dedup). Never apply `data_inc` outside `store.ApplyDataInc`, and keep its failure path: when the `$inc` fails the marker is deleted again, or the retry would settle the item with the increment lost (`worker.TestFailedIncrementLeavesNoMarker`).
- **`itemId` and `resolveRefs` normalize ids identically** (both trim). An id stored one way and referenced another splits one record into a data-only and a counter-only document.
- **`processTrack` decodes items one at a time.** Decoding the array in one call would let one bad item fail the whole envelope after its 202 was sent.
- **Every wire id decodes through `models.WireId`**: a JSON string or number, read as its decimal value and trimmed. A new id field on any payload struct must use it too, or `42` and `"42"` split one person. Numbers decoded as `float64` before anyone knew they were ids go through `models.IdFromNumber`.
- **A `$group` key built from several fields is a `bson.D`, never a `bson.M`,** whenever two pipeline branches must meet on it (`$unionWith`, a second `$group`). Go randomizes map order and MongoDB compares sub-documents field by field in order, so `{m, i}` and `{i, m}` are different keys (`server/relations_test.go` catches it).
- `server.New` sets `UseRawPath`/`UnescapePathValues`, so keys and ids containing a slash still route to their screens.

## The new-version check

Package `update` reads `https://docs.mixdive.com/version.json` and compares it with `config.Version`. It is the only outbound call Mixdive makes on its own, and four properties must survive any change:

1. It sends **nothing** about the installation: no version, no id, no query string; the User-Agent is the bare word `Mixdive`.
2. It runs **only when an owner or admin opens Settings → Server** and the cached answer is stale (24 h after a success, 1 h after a failure): `ServerGet` calls `State`, inside that request. No ticker, nothing at startup, nothing in the minute tick.
3. An admin can switch it **off** (`Configuration.UpdateCheckDisabled`, absent means on), and then nothing outbound happens at all.
4. A failure is a cached, quiet state, never an error: servers without internet access are a supported way to run Mixdive.

## Demo mode

`IS_DEMO=1` (`IS_DEMO=1 go run .`, `make demo`, `docker run -e IS_DEMO=1 … mixdive/mixdive`) fills the database with a sample company, Acme Ecommerce Company, so every screen has data to test against and to take screenshots of, and makes the server read-only. Package `demo`:

- **The sample is generated, then sent through the real ingest path.** `case.go`, `catalog.go` and `sim.go` simulate six months of an online store (web and app sessions, orders, refunds, support tickets, a few thousand customers) as the raw facts its clients sent. `requests.go` turns them into the requests those clients would have made, queued exactly as the ingest handlers queue them, and the real worker processes them. Every number on every screen is computed by production code; demo mode adds no read path of its own, so a new or changed screen needs no demo change. A new *feature* should be exercised by the sample, though: extend the simulation so the screen that shows it has something to show.
- **What a request cannot carry is written directly** (`setup.go`), the way the setup form and the sample's admins would have: the organization, two projects (the store, and a new one still on its welcome screen), four members (the owner is the demo account, `demo.DemoEmail`, beside an admin and two members; password `demo`), six apps, the events' and models' names and flags, property breakdowns and links, and the visitor devices older than the history. The configuration goes in last: until it is there the database counts as empty, so a setup cut short starts again. The members are written again on every start, with their failed sign-ins cleared, so the account the sign-in form is filled in with exists even in a database an older build filled.
- **It never touches a real installation.** A configured database without the demo mark (`Configuration.Demo`) is refused before anything is written. With no database named in `MONGODB_URI`, demo mode uses its own, `mixdive-demo` (`store.DemoDatabase`), never `mixdive`.
- **It stays current.** `Configuration.Demo.SentUntil` records how far the sample's traffic has been sent. Starting sends everything since and processes it before the server listens (about a minute the first time: some 29,000 requests); every minute tick sends the minute that passed, through `worker.Worker.SetTickHook`, before it processes the queue. The sample is generated again for every UTC day. An inactive app stops sending and a deleted or purging project is skipped (the console cannot do either in a demo; the database can).
- **Ids name facts, not draws.** Everything the simulation mints while it simulates a day (events, orders, tickets, browsers) gets an id hashed from the fact itself (`factId`). A day's random stream is consumed differently by the next day's generation, so a bare draw could name a new event with the id of an old one already sent, and the worker would take it for a retry. `TestIdsNeverNameTwoFacts` and `TestEveryMomentIsSentOnce` hold this.
- **Profile photos** of the sample's users are drawn by the server at `/demo/photos/<name>.svg` (registered only in demo mode); the profiles point at `http://localhost:<PORT>`, so they show on that address and fall back to initials elsewhere.
- **It is read-only.** `handlers.DemoReadOnly`, which `server.New` installs only in demo mode, answers every request that would change something, console writes and ingest alike, with `403` and `"demo": true` before any handler runs; the console shows the message as a notice (`components/ReadOnlyNotice.tsx`), and the one write it makes on its own (the last opened project) is sent `quiet`. Sign-in, sign-out and the minute tick stay open: the tick is how the demo sends its own traffic. The data therefore comes from the demo alone, while every read is still a production handler. `TestEveryScreenHasData` walks every write route the router has, so a new one is covered without a change.
- **The sign-in form opens filled in** with the demo account and its password, so signing in is one click; only on a server started with `IS_DEMO=1` (`handlers.SetupStatus`'s `demo` block); a server without it says nothing about a demo, whatever its database holds, and is never read-only (`TestRealServerOffersNoDemo`).

## Tests

`go test ./...`. The store, queue, worker, handlers, update, demo and router suites need a MongoDB at `MIXDIVE_TEST_MONGODB_URI` (default `mongodb://localhost:27017`, never `MONGODB_URI`), create a throwaway database per test, and skip when nothing answers, so count skips before trusting a green run (the load test skips on purpose). Tests reach the database through `s.Database()` (allowed in test files) and build scoped ids with the test project's `Scope`. A test for a bug should fail without the fix; check that it does. Run with `-race`: processing is concurrent.

The load test (`server/load_test.go`, `MIXDIVE_LOADTEST=1 … go test ./server -run TestLoad -v`) sends real traffic over HTTP from many clients and reports receiving (requests per second, answer times) and processing (items per second, and so how much one tick gets through) separately, with MongoDB's write conflicts and the write time per collection for each — where the database slows down first. `MIXDIVE_LOADTEST_PARALLEL` overrides the tick's parallelism. Run it against the database being sized.

## Documentation

The public documentation is https://docs.mixdive.com, maintained outside this repository. A change to anything a user sees or sends (wire fields, console screens, settings, limits, SDK surface) says so in its pull request, so the docs can follow. `docs/ingest-api.md` in this repository is the binding contract; its public rendering is Reference → Ingest API on the docs site, and the two change together.

## Releasing

`config.Version` in `config/version.go` is the one place the version is written. A `v<version>` tag runs `.github/workflows/release.yml`, which publishes the image; `https://docs.mixdive.com/version.json` then tells running installations. [RELEASING.md](RELEASING.md) has the whole sequence.
