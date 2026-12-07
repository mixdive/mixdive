# Contributing to Mixdive

Thanks for wanting to help. Bug reports, fixes, docs and new integrations are all welcome.

Before you start on anything bigger than a small fix, open an issue (or comment on an existing one) so we can agree on the shape first. Mixdive keeps a deliberately small footprint, and some reasonable-looking features are left out on purpose; the list is under [Things Mixdive does not do](#things-mixdive-does-not-do).

## Running it locally

You need Go (the version in `go.mod`), Node.js 22 and Docker for MongoDB.

```bash
# A MongoDB for the server and the tests
docker run -d --name mixdive-dev-mongo -p 27017:27017 mongo:7

# Terminal 1: the server (API, processing and the embedded console)
go run .

# Terminal 2: the console with hot reload, proxying /api and /ingest to :8080
cd web && npm install && npm run dev
```

Open http://localhost:5173 for the hot-reloading console, or http://localhost:8080 for the one embedded in the binary (`cd web && npm run build` refreshes it).

To see every screen full of data, start the server with `IS_DEMO=1 go run .` instead. Demo mode loads a sample online store, Acme Ecommerce Company: six months of web and app traffic, orders, support tickets and a few thousand customers, sent through the real ingest path and processed by the real worker. The first start takes about a minute; later starts and every minute tick add whatever the store did in the meantime. The sign-in form opens filled in with a demo account, so signing in is one click, and the server is read-only: every change is refused with a notice. With no database named in `MONGODB_URI` it uses its own, `mixdive-demo`, and it refuses to start against a database holding a real installation, so it is safe to run next to your own data.


## Tests

```bash
cd web && npm run build && cd ..     # the console, embedded in the binary
MIXDIVE_TEST_MONGODB_URI=mongodb://localhost:27017 go test -race ./...
```

The store, queue, worker and router suites need a MongoDB. They create a throwaway database per test and drop it after, and they **skip** when nothing answers, so check the output for `SKIP` before trusting a green run. They read `MIXDIVE_TEST_MONGODB_URI`, never `MONGODB_URI`, so a sourced `.env` cannot point them at real data. CI runs the same suite and fails on a skipped test.

## Pull requests

- One change per pull request, with a test that fails without it.
- `gofmt -l .` and `go vet ./...` clean, `go test ./...` and `cd web && npm run build` passing.
- Sign off your commits (`git commit -s`), which certifies the [Developer Certificate of Origin](https://developercertificate.org/): you wrote the change or have the right to submit it under this project's license.
- Changed something a client sends? Update `docs/ingest-api.md` in the same pull request. It is the contract every SDK implements, and changes to it are additive only: a payload that worked before keeps working.

## How the code is laid out

The [README](README.md#layout) maps the packages. A few conventions keep the code base predictable, and reviews will ask for them:

- **Flat layout.** Packages sit at the repository root, `main.go` too. No `internal/`, no `cmd/`. The one subtree is `modules/<key>/` (one package per feature module).
- **One handler per file** under `handlers/` and in each module. A handler is a constructor that receives its dependencies and returns a `gin.HandlerFunc`.
- **One model per file** under `models/`, with its methods directly beneath the struct. A struct only one module reads lives in that module's package.
- **`Id`, never `ID`**, in Go names. Generated ids are sorted UUIDs from `models.NewId()`. Client-supplied ids (event keys, user ids, model keys, record ids) are kept as sent.
- **Feature modules own their surface.** An analytics route, worker hook, index or screen belongs to its module (`modules/<key>/` and `web/src/modules/<key>/`), never to `server.go`, `App.tsx` or the sidebar directly.
- **Everything collected is project-scoped.** A read filters with `sc.Filter(...)`, a write stamps with `sc.Stamp(...)`, and every id built from a client-supplied string goes through `sc.Id(...)`. The first project's `Id` is the identity function, so a forgotten call is invisible on a single-project install; `worker.TestProjectsIsolateCollectedData` is the test that catches it.
- **No new environment variables.** The server reads `MONGODB_URI` and `PORT`, plus `IS_DEMO` for demo mode. Anything a person might want to change is a setting with a screen.

The worker has a few invariants that are easy to break and expensive to notice. They are written down in [AGENTS.md](AGENTS.md#worker-and-read-invariants), which is the same briefing an AI coding assistant gets.

## Things Mixdive does not do

These are decisions, not gaps:

- **One container and one MongoDB.** No Redis, Kafka, ClickHouse or second storage system. The queue is a MongoDB collection.
- **No event definitions or schema validation.** Events, data models, records and roles register themselves on first receipt.
- **Store and answer.** An ingest request checks the key and the size, stores the body and answers 202. Nothing runs between requests: processing, retention and deletions are done by `POST /api/tick`, called once a minute from outside.
- **Accumulate, never correlate.** Each queued item merges data or moves a counter on its own. There is no correlation window and no ordering requirement, which is what makes late and out-of-order arrivals correct.
- **User ids come from the client.** Mixdive never invents a user id.

## Code of conduct

Everyone taking part follows the [Code of Conduct](CODE_OF_CONDUCT.md).

## License

Mixdive is licensed under the [GNU AGPL v3](LICENSE). By contributing you agree that your contribution is licensed under it too.
