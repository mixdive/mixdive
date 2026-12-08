<p align="center">
  <img src="docs/brand/mixdive-logo-rounded.svg" width="72" height="72" alt="Mixdive">
</p>

<h1 align="center">Mixdive</h1>

<p align="center">
  <b>Product analytics that answers questions about your product, your customers<br>and the orders, accounts or tickets they create. Free, open source, and running on your own servers.</b>
</p>

<p align="center">
  <a href="https://mixdive.com/?utm_source=github&utm_medium=referral&utm_campaign=readme&utm_content=header">Website</a> ·
  <a href="https://docs.mixdive.com/?utm_source=github&utm_medium=referral&utm_campaign=readme&utm_content=header">Documentation</a> ·
  <a href="https://docs.mixdive.com/operate/install/?utm_source=github&utm_medium=referral&utm_campaign=readme&utm_content=header">Install</a> ·
  <a href="https://demo.mixdive.com/">Live demo</a> ·
  <a href="https://hub.docker.com/r/mixdive/mixdive">Docker Hub</a>
</p>

<p align="center">
  <img src="docs/screenshots/event-report.webp" alt="An event's report in the Mixdive console: totals, daily trend, top customers, top products and a breakdown by payment method" width="900">
</p>

## What you get

Most teams have the same handful of questions. Is the new feature used? Who are our most active customers, and what did they do last week? Which products sell, where do visitors come from, did yesterday's release change anything? Mixdive is built to answer those without a data team.

- **A report for every event, from the first one.** Send `order_completed` and its screen exists: totals, a daily trend, the customers who did it most, the records it touched and a breakdown of any property you switch on. No tracking plan to approve first; you name and describe events later, in the console.
- **A page for every customer.** Everything one person did, across your website, apps and backend, with the roles that matter to you kept apart: the likes someone *gave* and the likes they *received* are two numbers, not one.
- **A page for every order, account or ticket.** Your own business objects ("data models") get their own screens, so "what happened to order 20481" or "how active is the Acme workspace" is one click away.
- **Website and product in one place.** Visitors, pages and technology beside your product events, from the same web tag, without cookies.
- **A feedback portal, if you want one.** Your users sign in with their account in your app, post requests and vote, on a domain of yours if you like. You see every request ranked by votes, next to what Mixdive knows about each person who asked.
- **Built for teams.** Owners, admins and members; as many projects as you need, each with its own keys, settings and data, and none of them able to see another's.
- **Your data stays with you.** Mixdive runs on your own infrastructure, and nothing you collect leaves your network.
- **Free, with nothing held back.** Every feature is in this repository under the AGPL-3.0. No paid edition, no limits on events, projects or people.

## A look inside

| | |
|---|---|
| <img src="docs/screenshots/events.webp" alt="The events list: every event with its volume, platforms and unique users" width="440"><br>**Events.** Every event your apps send, with volume, platforms and reach. | <img src="docs/screenshots/user-detail.webp" alt="A customer's page: profile data and everything they did" width="440"><br>**Customers.** One page per person: their data and every event, by role. |
| <img src="docs/screenshots/visitors.webp" alt="Web analytics: total, new and returning visitors per day" width="440"><br>**Visitors.** New and returning visitors, pages and technology. | <img src="docs/screenshots/record.webp" alt="A product's page: the events that named it, related customers and related orders" width="440"><br>**Your records.** A screen per product, order or workspace, with who touched it. |

*Screenshots show a sample home-goods store.*

To click through it before installing anything, open the [live demo](https://demo.mixdive.com/): a running Mixdive with a made-up online store's data in it. The sign-in form is already filled in, and nothing you change is saved.

## Send your first event

Create an app under **Settings → Apps & API keys** to get a key, then:

```bash
curl -X POST https://mixdive.example.com/ingest/event \
  -H "X-Api-Key: <your app key>" \
  -H "Content-Type: application/json" \
  -d '{"event": "order_completed", "user_id": "cus_1042", "sum": 59.0, "properties": {"payment": "card"}}'
```

Use your own server's address. The event registers itself, and its report fills in within about a minute.

Send an event *and* the thing it concerns in one call, and Mixdive relates them:

```bash
curl -X POST https://mixdive.example.com/ingest/track \
  -H "X-Api-Key: <your app key>" \
  -H "Content-Type: application/json" \
  -d '{"items": [
        {"event": "post_liked", "id": "like-u9-p1",
         "users": [{"id": "u9"}, {"id": "u_author", "role": "owner"}],
         "models": [{"model": "post", "id": "p1"}]},
        {"model": "post", "id": "p1", "data": {"title": "Autumn table ideas"}}
      ]}'
```

That one call answers three questions: how many likes `u9` gave, how many `u_author` received, and how many post `p1` received.

**Integrations:** a web tag, React, Next.js, Node.js, Go, Google Tag Manager and a plain HTTP API, all in the [docs](https://docs.mixdive.com/integrations/web-tag/?utm_source=github&utm_medium=referral&utm_campaign=readme&utm_content=integrations). The SDKs live in their own repositories ([mixdive-js](https://github.com/mixdive/mixdive-js), [mixdive-go](https://github.com/mixdive/mixdive-go), [mixdive-gtm](https://github.com/mixdive/mixdive-gtm)) under Apache-2.0. The wire contract is [`docs/ingest-api.md`](docs/ingest-api.md).

## Install

```bash
curl -O https://docs.mixdive.com/compose.yaml
docker compose up -d
```

Open http://localhost:8080. The setup form asks for your organization's name, its first project, the address your apps will send to and your own account, which becomes the organization's **owner**. Then you pick the project's modules and create an app to get a key.

A server holds one organization and as many projects as you like. Nobody signs up: owners and admins add people under **Settings → Members**, each with a first password they change after signing in, and set a new one for anyone who forgets theirs (Mixdive sends no email). The server's own settings (its address, the optional sign-in captcha and the version check) are under **Settings → Server**, for owners and admins.

| Shape | How |
|---|---|
| A VM or a laptop | [`compose.yaml`](compose.yaml): Mixdive, MongoDB with a persistent volume, Caddy for HTTPS, and a small clock service that calls Mixdive once a minute. |
| Your own MongoDB | `docker run -d -p 8080:8080 -e MONGODB_URI="mongodb://…" mixdive/mixdive`, plus a cron line: `* * * * * curl -fsS -X POST http://localhost:8080/api/tick` |
| A request-billed platform (Cloud Run) | one service, and a scheduler job that sends `POST /api/tick` every minute. Nothing runs between requests, so it costs nothing idle. |

**HTTPS with Compose** needs no configuration file: point a DNS record at the machine, open ports 80 and 443, and give the setup form the `https://` address. Caddy asks Mixdive (`GET /api/tls/allow`) before requesting a certificate, and only the configured host is allowed.

**Configuration** is two environment variables, [`MONGODB_URI`](.env.example) and `PORT`. The URI may name the database (`mongodb://host/acme`); without one it is `mixdive`. Everything else is a setting with a screen. A third, `IS_DEMO=1`, serves a read-only demo of a sample company from memory, with no MongoDB (see [Development](#development)). Probes: `GET /health` (liveness, with the version) and `GET /ready` (MongoDB reachable).

The one outbound call the server makes on its own is a new-version check when an owner or admin opens Settings → Server. It sends nothing about the installation and can be switched off. Turning on the sign-in captcha (Cloudflare Turnstile) adds a call to Cloudflare per sign-in; it is off until someone enters its keys.

**Sign-in protection** needs no setup: after 10 wrong passwords for one email address, that address waits 15 minutes.

Full guide: [docs.mixdive.com/operate/install](https://docs.mixdive.com/operate/install/?utm_source=github&utm_medium=referral&utm_campaign=readme&utm_content=self-hosting).

## How it works

- **Receiving is separate from processing.** An ingest request checks the key and the size, stores the raw body and answers `202`. Processing, retention and deletions happen in `POST /api/tick`, called once a minute, so a traffic spike only ever grows a queue and reports trail by about a minute.
- **Counted once.** Every event has an id (sent or derived), and an occurrence moves its counters exactly once however often it is delivered or retried.
- **Few moving parts.** A Go server with the console embedded, and MongoDB for everything, the queue included.
- **Projects kept apart by the store.** Every read and write goes through a scoping layer that adds the project, refuses anything naming another, and is tested by walking every route from several projects.

## Development

```bash
docker run -d -p 27017:27017 mongo:7    # a MongoDB
go run .                                # the server on :8080
cd web && npm install && npm run dev    # the console with hot reload on :5173
IS_DEMO=1 go run .                      # or: a demo with a sample company, no MongoDB needed
```

`IS_DEMO=1` serves the console with a sample online store kept in memory, so every screen has data for trying things out and taking screenshots. It needs no MongoDB and no clock. The sign-in form opens filled in with a demo account, and the demo is read-only: nothing anyone changes is saved. `npm run build` in `web/` writes `web/dist`, which `go build` embeds into the binary. `go test ./...` needs a MongoDB at `MIXDIVE_TEST_MONGODB_URI` (default `mongodb://localhost:27017`). [CONTRIBUTING.md](CONTRIBUTING.md) covers tests, conventions and pull requests; [AGENTS.md](AGENTS.md) is the architecture briefing.

```
main.go        entry point: connect, build the router, serve
config/        environment variables, the version and the build stamp
models/        data structs, one per file
store/         the MongoDB connection, collections, indexes and project scoping
queue/         the ingestion queue: leases, oldest-first claims, retries
worker/        processing: decoding, the exactly-once guard, module hooks, the minute tick
handlers/      core HTTP handlers, one per file
module/        the feature-module contract and registry
modules/       one package per feature module: events, webstats, users, entities, feedback
captcha/       the optional sign-in captcha (Cloudflare Turnstile)
platform/      creating the organization and its projects, deleting projects
server/        the router and the embedded console
update/        the new-version check (reads docs.mixdive.com/version.json)
demo/          demo mode (IS_DEMO=1): a simulated sample company served from memory, read-only
web/           the console, React + Vite, embedded at build time
docs/          the ingest wire contract, brand assets and screenshots
```

## License

Mixdive is free software under the [GNU Affero General Public License v3](LICENSE). The client SDKs are Apache-2.0. See [NOTICE](NOTICE) for third-party software and the trademark note.
