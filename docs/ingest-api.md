# Mixdive ingest API: the wire contract

**This document is the single source of truth for everything clients send to
Mixdive.** SDKs (`mixdive-go`, `mixdive-js`) implement exactly this
contract and never invent payload fields it does not define. Any change to
the server's `/ingest/*` surface is made together with a change to this
file and to the SDKs.

Scope: the public ingestion HTTP API only. The console's API under `/api/*`
is internal to the web app and out of scope. A rendered copy of this
contract lives at https://docs.mixdive.com/reference/ingest-api/.

## Authentication

Every ingest call carries an **app API key**, created by an admin in
Settings → Apps. Two transports, checked in this order:

1. `X-Api-Key: <key>` request header (preferred)
2. `?api_key=<key>` query parameter (for clients that cannot set headers)

A missing key, an unknown key, or a revoked key gets `401` and nothing is
stored. The server stamps every accepted item with the **app and
platform resolved from the key**. Neither `app_id` nor `platform` ever appears
in a payload, and both would be ignored if sent.

The key also decides which **project** the data is stored under. Nothing
about the project is on the wire: clients never name one, the key decides.

The web tag and the Google Tag Manager setup use this query-parameter
transport. Guides: https://docs.mixdive.com/integrations/web-tag/ and
https://docs.mixdive.com/integrations/google-tag-manager/.

## App version (optional)

Any ingest request may carry an **`X-App-Version` header** naming the
client build that produced it:

- Free-form string, **max 64 characters**. Longer values are truncated, never
  rejected.
- The server stamps it on every occurrence in the request and maintains
  per-version daily buckets (`agg_version`). No header → no version, and
  nothing else changes. Web analytics → Technology charts the buckets as
  App versions.
- It is a header rather than a payload field. A version belongs to the running
  client, the way the API key does, and not to any one item.
- SDKs send it automatically where they can: the Go SDK defaults to the
  host binary's VCS revision (short commit hash, `+dirty` when the tree was
  modified at build time) and offers `WithAppVersion` to override or
  disable.

## Device, session and context

Any item may carry three optional fields that power visitor, session and
dimension analytics. On `/ingest/track` and `/ingest/batch` they may also
appear at the **envelope level**, applying to every item in the call. An item-level value overrides the envelope's.

| Field | Rules |
|---|---|
| `device_id` | Persistent anonymous device identity, **client-generated** (the web tag stores one in localStorage). Mixdive never generates one, exactly as it never generates a user id. Max 64 characters; longer values are **ignored, never truncated** (a truncated identity could collide). |
| `session_id` | Client-generated session identity, renewed by the client after 30 minutes of inactivity. Max 64 characters. Meaningless without `device_id`: a `session_id` arriving alone is ignored. Sessions are keyed per device server-side, so ids need only be unique per device. |
| `context` | Reserved object of client context, sent on every item of a session (attribution survives lost first items). Keys: `resolution` ("1920x1080"), `density` (number), `language` (≤16 chars), `referrer` (the **session's** external landing referrer, query-stripped, ≤512), `utm_source` / `utm_medium` / `utm_campaign` (≤128 each). Unknown keys are ignored. |

An item carrying both `device_id` and a main-actor user id **identifies**
the device: the server links it to that user (latest wins) and retroactively
attributes the device's stored anonymous occurrences to them.
`/ingest/user` also accepts `device_id`, for an identify with no event.

The server additionally derives, per request: OS, browser and device type
from the `User-Agent` header (no browser unless the user agent starts with
`Mozilla/`, or the legacy `Opera/`, and for iOS and Android keys the app's platform fills in an OS
and device type the header leaves out); language from `Accept-Language`
when no `context.language` was sent; and country/city from trusted proxy headers:
`CF-IPCountry` (which Cloudflare adds by itself) or `X-Mixdive-Country`,
and `X-Mixdive-City`. Those names are fixed; whatever sits in front of the
server must set them, and must overwrite rather than forward a client's
copy. The client IP is never read or stored, and raw header values are
scrubbed from the queue once the item is processed.

## Delivery semantics

The request path checks the API key and the size, stores the body and
answers `202`. It does nothing else: no validation and no processing.

- `202` means **stored**: nothing acknowledged is lost. Processing happens
  afterwards, normally within about a minute, so reports trail the answer by
  that much. A large backlog takes longer to work through.
- Processing is **at-least-once**, with no ordering guarantee between
  requests. Aggregates are applied exactly once per item id (see `id`).
- A syntactically invalid body inside the size cap is still `202`-accepted
  and then marked `failed`, visible under Settings → Storage and, with its
  payload, under Settings → Logs. Nothing acknowledged is ever silently lost.
- Request bodies over the size cap get `413`. The cap is **32 768 bytes**
  and applies per request, batches included. It is the same on every
  installation: a fixed number a client can batch against, never a
  per-installation setting.

Status codes: `202` accepted · `400` unreadable body · `401` bad API key ·
`413` payload too large · `503` the body could not be stored (safe to
retry). Error bodies are `{"error": "<message>"}`.

**Feature modules never change this contract**
(https://docs.mixdive.com/concepts/modules/): a server with a module
disabled still accepts every endpoint and field described here and answers
exactly as above. The disabled module's data is not processed, and that is
the only difference. Clients and SDKs must never branch on a server's
module configuration.

## CORS

`/ingest/*` answers preflight `OPTIONS` and serves
`Access-Control-Allow-Origin: *` with allowed headers
`Content-Type, X-Api-Key, X-App-Version`, so browser SDKs can post directly. Ingestion
authenticates by API key alone and never by cookie, which is what makes the
wildcard safe.

---

## Concepts

A **model** is a kind of thing being tracked (`post`, `order`); an
**entity** is one instance of it (post `p1`). `user` is the built-in model
with its own endpoint. Models, entities, event keys and user roles all
**auto-register on first receipt**. Nothing is ever defined in advance, and
there is no schema validation.

Two kinds of item cross the wire:

- an **event occurrence**, meaning something happened,
- a **model record**, meaning this is what an entity looks like now.

**Built-in events.** Like the built-in `user` model, some event keys are
defined at the Mixdive level: every installation has them out of the box,
named in the panel before their first occurrence. They follow Google
Analytics 4's recommended events and are ordinary events on the wire.
Currently: `login` and `sign_up`, each with one recommended string property,
`method` ("google", "email", …); `page_view` with reserved properties
`url`, `title` and `referrer` (sent automatically by the web tag,
https://docs.mixdive.com/integrations/web-tag/); and `session_end`, the
session-duration beacon below. SDKs ship a constructor per key
(`mixdive.Login(method)`, `mixdive.SignUp(method)`,
`mixdive.PageView(url)`). Nothing about them is special on the wire or in
reports. They are a shared vocabulary, so send them through the
constructors rather than inventing your own keys for the same moments.

**`session_end`** reports a session's duration, best-effort, from the
browser's unload path. It is an ordinary event item carrying `device_id`,
`session_id` and the integer property `duration` in seconds. Its `id` **must**
be the deterministic string `<session_id>:end`, so repeated beacons collapse
at the occurrence guard. The server applies the duration to the session
with `$max`, so late or repeated beacons only ever widen it. Seeded hidden:
it is telemetry, not a product event, and browser SDKs send it
automatically. Backend SDKs have no session lifecycle and no constructor
for it.

## Item fields

These fields are shared by every item, whichever endpoint carries it.

| Field | Required | Rules |
|---|---|---|
| `id` | no | The item's own identity, max 128 characters. Absent → the server generates a sorted UUID. **Re-sending a known id updates that record instead of creating a second one** (see below). Longer than 128 characters → ignored, server-generated instead, item still accepted. |
| `user_id` | no | The item's **main user (main actor)**, the one who did the thing. A client-supplied identity, typically a UUID. Mixdive never generates one. |
| `users` | no | **Additional related users**, each with the relation role that says why: `[{"id": "u9"}, {"id": "u_author", "role": "owner"}]`. `role` is free text and defaults to `actor`. Merges with `user_id` when both are sent, and the main actor stays first. An item with no user at all is anonymous and counts toward totals only. |
| `models` | no | References to entities this item touches: `[{"model": "post", "id": "p1"}]`. References carry no data. On an event they relate and they count. On a model record they are kept as the record's **links** (a card's account, a project's workspace) and bring the referenced entity into existence, but move no counter, since a record moves none; a record referencing itself links nothing, and at most 32 links are kept per record payload. On a `model: "user"` record they are ignored. Referencing an entity that does not exist yet **creates** it, with no data, to be filled in whenever data arrives. |
| `device_id`, `session_id`, `context` | no | See **Device, session and context** above. On a model record they are accepted and ignored, since a record moves no counter and belongs to no session. |

**Ids may be strings or numbers.** Every id
field in this document — an item's `id` and `occurrence_id`, `user_id`,
`users[].id`, `models[].id`, `inc_id`, `device_id`, `session_id`, and
`/ingest/user`'s `user_id` and `id`, at item and envelope level — accepts a
JSON string or a JSON number. A number is read as its decimal value, so `42`,
`42.0` and `"42"` are one id, and a fraction keeps its digits (`12.5` is
`"12.5"`). Every id is trimmed of surrounding whitespace. `null` reads as
absent; any other JSON type fails the item.

**What "re-sending a known id" means, precisely:**

- On a **model record**, `data` is merged key by key into the stored entity. Absent
  keys are kept. This is the same merge `/ingest/user` performs. A `data_inc`
  riding on the record is deduplicated on its `inc_id`, so the resent record
  re-merges its data but adds nothing twice.
- On an **event occurrence**, the stored occurrence is replaced, so corrected
  properties take effect, but **every counter it already moved stays put**.
  Retrying a `503` or a network error can never double-count.

## POST /ingest/track

The general endpoint: one call carrying every fact that belongs to one moment.

```json
{
  "items": [
    { "event": "post_created", "id": "post-created-p1", "user_id": "u_author",
      "properties": { "kind": "photo" } },
    { "model": "post", "id": "p1",
      "data": { "kind": "photo", "topic": "cooking" } }
  ]
}
```

Note the two ids differ. **Occurrence ids share one namespace across every
event key**, so an event's `id` must be unique per occurrence. Namespace it
with the event key, as above. The record's `id` is the post's real id. The two
are related because they arrived together, not because they match.

An item is an **event** when it carries `event`, a **model record** when it
carries `model`. Carrying both, or neither, fails that item.

**Items in one `/ingest/track` call are related to one another**: every event
in the call is attached to every model record in the call, without either
naming the other. That is what makes the example above enough to put the
`post_created` occurrence on post `p1`'s screen. Use `/ingest/batch` for
independent moments, since it creates no implicit relations.

Response `202 {"queued": <n>}`. Items are processed in array order, and each
succeeds or fails individually. An envelope that does not parse as
`{"items": [ … ]}` is stored whole (`{"queued": 1}`) and fails visibly.

### Event item

| Field | Required | Rules |
|---|---|---|
| `event` | yes | The event key. Unique, immutable, auto-registers on first receipt. |
| `id` | no | See **Item fields**. This is the occurrence id. |
| `occurrence_id` | no | Deprecated alias for `id`, still accepted. `id` wins when both are sent. |
| `timestamp` | no | RFC 3339. When absent, the server's receive time is used. Currently trusted verbatim. |
| `count` | no | How many times the event happened, folded into one occurrence, so that "bought 3 items" is a single occurrence with a count of 3. A positive whole number up to 1 000 000; absent or anything else reads as **1**. It multiplies every counter the occurrence moves. |
| `sum` | no | A number accumulated into the event's sum total: the money of a purchase, the points of a score. Any finite number; negative values subtract. The report shows the range's total and per-event average. |
| `duration` | no | How long the event took, in **seconds** (fractions allowed), accumulated into the event's duration total. Zero and negative values are ignored. Unrelated to `session_end`, whose session duration stays the reserved integer *property* `duration`. |
| `properties` | no | JSON object, stored as sent: strings, numbers, booleans, nested objects and arrays alike. Only top-level keys up to 128 characters register as the event's properties, the ones a breakdown can be built on. A key containing `.` or `$` is stored but never registered, since no breakdown could read it back. |
| `user_id`, `users`, `models` | no | See **Item fields**. |

`count`, `sum` and `duration` are the **measures**. They are per-item
only and never envelope-level. On a model record they are accepted and
ignored, like `device_id` and `session_id`, because a record moves no counter.

### Model record item

| Field | Required | Rules |
|---|---|---|
| `model` | yes | The model key: `post`, `order`. Unique, immutable, auto-registers on first receipt. `user` is the built-in model, described below. |
| `id` | no | See **Item fields**. This is the entity id. **Required when `model` is `user`**: Mixdive never invents a user id. |
| `data` | no | JSON object merged key by key into the entity. Send only what changed; absent keys are kept. Same value rules as event `properties`. |
| `data_inc` | no | JSON object of numbers **added** to the named data fields server-side: `{"like_count": 1, "score": -0.5}`. The stored field must be a number or absent (absent counts from 0); anything else fails the item. A key in both `data` and `data_inc` is set first, then incremented. |
| `inc_id` | no | The increment's idempotency id, max 128 characters. The server applies each `inc_id` **once**, so a retry carrying the same one adds nothing. Meaningless without `data_inc`. When `data_inc` is sent without it, the increment applies on every delivery, and a verbatim retry then double-counts, which is on the sender. |
| `timestamp` | no | RFC 3339: when the change happened. It sets the record's first and last seen (a profile's, for `model: "user"`) and the first seen of records it references. When absent, the server's receive time is used. |
| `user_id`, `users`, `models` | no | See **Item fields**. |

**`model: "user"` updates a profile**, so one call can carry an event and the
user changes that go with it. A follow moving two follower counts is one
call. `id` is the user id. String `data` keys named `name`, `username`,
`email`, `organization`, `phone`, `picture` and `gender` land on the
profile's predefined fields (a `picture` only when it is a photo URL the
`/ingest/user` rules accept), and a numeric `birth_year` likewise. Every
other key merges into its custom data, as do all `data_inc` keys, which
always increment custom data. The semantics are `/ingest/user`'s,
unchanged, because it is literally the same write path. A `user` item is
never an entity and never appears in a `models` reference list.

**Properties can relate too, once an admin says so.** In the console, an
admin can link a collected event property to a data model. From then on the property's value on every new occurrence of that
event (a string or a number, read as an id) relates the occurrence to that
entity exactly as a `models` reference would. Nothing changes on the wire,
nothing is linked without that decision, and occurrences received before the
link are left as they were. Sending `models` remains the way to relate an
item without configuration.

A model record **never moves a report counter**. Occurrence totals, per-user
and per-entity event counts all move on events only. Its `data`/`users` merge
is idempotent by construction, which is what makes it safe under
at-least-once redelivery without an id; `data_inc` is the one non-idempotent
thing a record can carry, which is exactly why it has its own `inc_id` guard.

## POST /ingest/event

One event occurrence per request. Exactly the **event item** above, sent
bare:

```json
{
  "event_key": "checkout_completed",
  "user_id": "9f1c53de-6f0e-4a0b-9f2a-1c53de6f0e4a",
  "id": "0d9c2f66-5a1e-4d5b-8c3f-66a1e4d5b8c3",
  "timestamp": "2026-08-05T14:03:22Z",
  "properties": { "plan": "team", "seats": 4 }
}
```

`event_key` is the original field name and remains the required one here;
`event` is accepted as an alias so an item can move between endpoints
unchanged. There are no implicit relations on this endpoint, since a
single item has nothing to be related to.

## POST /ingest/entity

One model record per request, for migrations and nightly syncs:

```json
{ "model": "post", "id": "p1", "data": { "topic": "cooking" },
  "data_inc": { "view_count": 1 }, "inc_id": "b1946ac92492d2347c6235b4d2611184" }
```

Exactly the **model record item** above, sent bare: merge semantics,
`data_inc` deduplicated on `inc_id`, no report counters, no implicit
relations.

## POST /ingest/batch

Many independent items in one request. The envelope accepts `items` (any
mix), and keeps `events` as its original name:

```json
{ "items": [ { "event": "app_opened", "id": "…" },
             { "model": "post", "id": "p2", "data": { "topic": "travel" } } ] }
```

```json
{ "events": [ { "event_key": "app_opened", "occurrence_id": "…" },
              { "event_key": "search_run", "occurrence_id": "…" } ] }
```

- Response is `202 {"queued": <n>}`. Items are stored in array order and each
  is processed on its own, so two items of one batch may be processed in
  either order; each succeeds or fails individually.
- **No implicit relations.** A batch carries independent moments; use
  `models` references, or `/ingest/track`, to relate items.
- The whole request shares one size cap, with `413` above it, so SDKs split large
  batches client-side.
- An envelope that parses as neither is stored whole (`{"queued": 1}`) and
  fails visibly, which is consistent with never losing an acknowledged body
  silently.

## POST /ingest/user

Creates or updates a user profile on the built-in `user` model. Merge semantics: send
only what changed.

```json
{
  "user_id": "9f1c53de-6f0e-4a0b-9f2a-1c53de6f0e4a",
  "name": "Ada Lovelace",
  "username": "ada",
  "email": "ada@example.com",
  "organization": "Analytical Engines Ltd",
  "phone": "+44 20 7946 0958",
  "picture": "https://example.com/avatars/ada.jpg",
  "gender": "F",
  "birth_year": 1815,
  "custom": { "plan": "team", "followers": 1204 }
}
```

| Field | Required | Rules |
|---|---|---|
| `user_id` | yes | Same identity rules as on events. `id` is accepted as an alias. |
| `name`, `username`, `email`, `organization`, `phone`, `gender` | no | Strings, the predefined profile fields. An absent or empty string leaves the stored value untouched (there is no way to clear a field in this version). `username` is free text and need not be unique: two users may share one, and the user id is what tells them apart. `gender` is free text. |
| `picture` | no | The profile photo: the URL of the image file, absolute `https://` (or `http://`), at most 2048 characters, without a user name or password in it. The console shows it beside the user's name in every user list and on the user page. Anything else (a relative path, a `data:` URL, an unparseable string) is ignored, never failed, and never moved into custom data, so the stored photo stays as it was. |
| `birth_year` | no | The user's year of birth, as a positive whole number. Anything else is ignored. |
| `custom` | no | JSON object, merged key-by-key into the stored custom data (existing keys not present in the payload are kept). Same value rules as event `properties`. |
| `device_id` | no | Identifies the sending device as this user, an identify with no event. Same rules as on items. |

The server maintains `first_seen` and `last_seen` itself, from user calls and
from identified event occurrences alike, so a profile row exists even for users
who only ever turn up on events.

The same merge is reachable from `/ingest/track` as a `"model": "user"` item
(see above). One write path, two ways in. Relating a user to an event or a
record is a different thing and uses `user_id`/`users`.

---

## POST /ingest/timeline

Puts something the team did on the project's timeline: a deploy, a release,
a campaign, an incident, an experiment. Ask cites these entries when they
explain a change in the numbers, and every chart in the console shows them
as markers. It is meant for deploy scripts and CI pipelines.

Only the key of an app whose platform is `backend` or `other` may write the
timeline: a `web`, `ios` or `android` key ships inside a client anyone can
read, and the timeline is the team's own record. Any other key answers
`403`.

```json
{
  "id": "deploy-4812",
  "kind": "release",
  "title": "Web app 2.3.0",
  "description": "Onboarding step 2 now asks for the team size and the company domain.",
  "timestamp": "2026-11-23T09:00:00Z",
  "app_version": "2.3.0",
  "link": "https://github.com/acme/app/releases/tag/v2.3.0"
}
```

| Field | Required | Rules |
|---|---|---|
| `title` | yes | What happened, 1 to 140 characters. |
| `kind` | no | One of `release`, `campaign`, `pricing`, `incident`, `experiment`, `announcement`, `other`. Default `release`. |
| `description` | no | What changed, at most 2,000 characters. Answers quote it when they cite the entry. |
| `id` | no | Up to 128 characters, a string or a number. The same id updates the entry instead of adding another, so a pipeline can send its deploy again; an entry a member removed stays removed. Without one, the entry is keyed by its queue item (a retry still lands on the same entry). |
| `timestamp` | no | RFC 3339. Default: when the request arrived. |
| `until` | no | RFC 3339, not before `timestamp`: an entry that lasts, such as a campaign. |
| `app_version` | no | The version the entry is about, at most 64 characters. Default: the `X-App-Version` header. A version Mixdive detected on its own and was waiting for a description is settled by an entry that names it. |
| `link` | no | An `http(s)` URL, at most 512 characters. |

The entry is attributed to the app whose key sent it. Like every ingest
endpoint it answers `202` once the request is stored, and the minute tick
writes the entry; a malformed one (an unknown `kind`, a missing `title`)
fails its queue item, visible under Settings → Logs.

---

## Worked example: a social product

A like, where the liker and the post's author are both related to the
occurrence in different roles, and the post's own counters move:

```json
POST /ingest/track
{
  "items": [
    { "event": "post_liked",
      "id": "like-u9-p1",
      "users": [ { "id": "u9" },
                 { "id": "u_author", "role": "owner" } ],
      "models": [ { "model": "post", "id": "p1" } ] },
    { "model": "post", "id": "p1", "data": { "like_count": 313 } }
  ]
}
```

This answers, with no configuration and no query language:

- how many likes `u9` gave, from their `actor` counter on `post_liked`,
- how many likes `u_author` received, from their `owner` counter,
- how many likes post `p1` received, from `p1`'s own counter.

`id` is `like-u9-p1` and not `p1`: an event's id must be unique per
occurrence, or every like would overwrite the last. The post is reached
through `models`, not through the id.

## What SDKs must implement

- Set `Content-Type: application/json`; send the API key in `X-Api-Key`.
- Send the client's app version in `X-App-Version` when one is known,
  defaulting to the build's VCS revision where the platform exposes one.
- Generate an `id` per event (UUID or equivalent random id) and reuse it
  across retries of that event. That is what makes retrying `503` and network
  errors safe.
- Generate an `inc_id` whenever a record carries `data_inc`, reused across
  retries of that send for the same reason. Warn users that replaying the
  same action as a *new* send counts as a new increment. Exactly-once across
  application-level redelivery needs an absolute set instead.
- Treat `202` as success, `503` and transport errors as retryable, all
  other non-2xx as permanent failures surfaced to the caller.
- Respect the 32 KB request cap; split batches to stay under it.
- Offer setters for the event measures (`count`, `sum`, `duration`) and for
  every predefined profile field, so callers never spell wire field names.
- Server-side SDKs offer a call for `POST /ingest/timeline` (a deploy, an
  incident), taking the same fields; browser and mobile SDKs do not, since
  their keys cannot write the timeline.
- Offer a constructor per built-in event (`login`, `sign_up`, `page_view`,
  see **Concepts**) that pre-fills the key and takes the event's recommended
  parameter. `session_end` is the exception: browser SDKs send it
  automatically from the unload path, and backend SDKs skip it entirely.
- Browser SDKs additionally maintain the device id, the session (30-minute
  idle renewal), and the `context` object, and send `page_view` and
  `session_end` automatically. The web tag (`@mixdive/browser`, documented at
  https://docs.mixdive.com/integrations/web-tag/) is the reference behavior.
  Backend SDKs expose `device_id`/`session_id` as optional per-item
  passthrough only: a process-wide default device would merge every user's
  traffic into one visitor.
- Send only fields defined in this document.
