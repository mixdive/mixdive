# Changelog

The full release history is at [docs.mixdive.com/reference/version-history](https://docs.mixdive.com/reference/version-history/). This file records what changes for people upgrading.

## Unreleased

### Added

- **Demo mode.** `IS_DEMO=1` (with Docker: `docker run -e IS_DEMO=1 -p 8080:8080 mixdive/mixdive`) serves the console with a sample online store kept in memory, so every screen has data. It needs no MongoDB and nothing calling the minute tick, and today's activity keeps arriving as the day goes on. A demo is read-only: its sign-in form opens filled in with a demo account, and every change, ingest included, is refused with a notice. Off unless set; any value other than `1`/`0` or `true`/`false` stops the server at startup.

- **Feedback analytics, a fifth module, off until a project turns it on.** It opens a feedback portal at `<server URL>/feedback/<address>` where your users post requests and vote, signed in by your own app: the portal sends them to a sign-in page of your app, which sends them back with a short-lived token signed with a secret you share (the earlier Mixdive feedback platform's token, unchanged). The console's Requests screen ranks the requests by votes and shows who asked, with when each person was last seen in your product; members mark each request Backlog, Evaluating, Planned, In progress, Done or Cancelled, and the portal shows it. Settings → Feedback portal holds the address, the title, the sign-in page and the secret. A portal can also have a domain of its own, like `feedback.example.com`: point it at the server and the portal answers there, with the bundled proxy getting its certificate on the first visit and the `/feedback/<address>` link forwarding to it from then on. Requests, votes and the people who signed in are kept by "Delete all collected data" and never pruned by retention; deleting a user removes their votes and portal profile and leaves their requests without an author. Projects that existed before this version start with the module off.

### Fixed

- **Building the image without BuildKit.** Docker's legacy builder, which Cloud Build's docker step and Cloud Run's deploy-from-a-repository use by default, stopped at the first line with "failed to parse platform". The Dockerfile now builds with either builder.

## 0.3.0, 3 December 2026: the first open-source release

Mixdive's server is open source under the GNU AGPL v3, free, with every feature in this repository. One server now holds an organization with as many projects as you need, each with its own apps, keys, modules, retention and data.

### Upgrading from 0.1.x or 0.2.x

**There is no in-place upgrade yet.** This server keeps projects apart and refuses a database written by the single-project 0.2 server, with a message saying so. Keep running 0.2.1 on that database, or start this release on a new, empty one (point `MONGODB_URI` at another database name) and send new data there.

### Added

- **Organization, projects and members.** The setup form creates the organization, its first project and your account, the organization's first owner. Owners and admins create more projects and add people under Settings → Members: name, email, role (owner, admin or member) and a first password, which the person changes under Account after signing in. A role covers every project. Nobody signs up, and Mixdive sends no email: a forgotten password is replaced under Settings → Members, and removing someone deletes their account.
- **Settings → Server**, for owners and admins: the server URL (where every app sends data, and the one host name the bundled proxy gets a certificate for), the sign-in captcha, the new-version check, the version and build, and the server's totals.
- **Sign-in protection.** After 10 wrong passwords for one email address within 15 minutes, that address gets `429` until the 15 minutes are over, the right password included. Nothing to configure.
- **An optional sign-in captcha** (Cloudflare Turnstile), off until an owner or admin enters a site key and a secret key under Settings → Server. Turning it on takes one solved test widget, checked with the new keys, so a wrong pair cannot lock anybody out.

### Changed

- **No worker.** An ingest request stores what it received and answers 202, as before. There is no separate worker process and no background work: processing, retention pruning and deletions are done by `POST /api/tick`, which something must call once a minute. Reports trail the data by up to about a minute. `compose.yaml` gains a `clock` service that does it; with plain `docker run`, add a cron line (`* * * * * curl -fsS -X POST http://localhost:8080/api/tick`). The endpoint is public and harmless: one tick runs at a time, and a call within a minute of the last does nothing.
- **Deletions run in the next minute.** Deleting a project, a project's collected data or a user hides it at once, as before; the data itself is removed by the next tick.
- **The received log** no longer shows a sequence number; items are ordered by their id.
- **Settings are grouped** into the project's (General, Apps & API keys, Modules, Data models, Storage, Logs) and the organization's (General, Members, Server), and the page title says which one you are in. The server URL moved from the project's General panel to Settings → Server.

### Removed

- **`MIXDIVE_MODE` and `MIXDIVE_DEMO`.** The server reads `MONGODB_URI` and `PORT` and nothing else. The `api` and `worker` modes are gone with the worker; a deployment that ran them runs one service and calls `POST /api/tick` once a minute instead.
- **Demo mode** and its three sample companies.
- **The processing-frequency setting.** Processing runs in the tick, once a minute.
- **Usage data.** 0.2 sent basic usage data (which console screens were opened, the project name, the version, the enabled modules) to a Mixdive server, switchable under Settings → General. This release sends nothing of the kind, and the switch is gone. The only outbound call Mixdive makes on its own is the new-version check under Settings → Server, which sends nothing about the installation and can be switched off.
- **The database fallback.** 0.2 kept using the `mixdive` database when `MONGODB_URI` named another, empty one while `mixdive` held an installation. This release always uses the database the URI names, or `mixdive` when it names none. If your URI names a database and your data is in `mixdive`, remove the name from the URI or copy the data across (`mongodump`/`mongorestore`) before upgrading.

### Fixed

- When a visitor signed in, the events their device had sent anonymously were credited to them once each, even when an event carried a `count` above 1. They now count by their `count`, as they would have had they arrived signed in.
