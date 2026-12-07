package demo

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/modules/webstats"
	"github.com/mixdive/mixdive/queue"
)

// The sample's facts as requests: what the company's clients would have
// sent, in the shape the ingest handlers enqueue.

// request is one request a client of the sample sends, as its ingest
// handler would enqueue it.
type request struct {
	at    time.Time
	kind  string
	appId string
	meta  queue.Meta
	body  []byte
}

// runKey says which neighbours one bulk enqueue may take along: they share
// their kind, app and request context.
func (r *request) runKey() string {
	m := r.meta
	return strings.Join([]string{r.kind, r.appId, m.AppVersion, m.UserAgent, m.AcceptLanguage,
		m.GeoCountry, m.GeoCity, m.DeviceId, m.SessionId, string(m.Context)}, "\x00")
}

// User agents of the clients that are not browsers: the order service's
// HTTP client and the native apps' HTTP stacks.
const (
	serverUserAgent  = "Go-http-client/1.1"
	iosUserAgent     = "CFNetwork/1494.0.7 Darwin/23.4.0"
	androidUserAgent = "okhttp/4.12.0"
)

// plan turns what the sample did after from and up to to into requests,
// in time order:
//
//   - a web session's events (device and session ids) travel as the web
//     tag's track envelopes: device_id, session_id and the session's
//     context on the envelope, a browser user agent built from the
//     session's technology, its language and geography as headers, split
//     where a body would pass the size cap;
//   - other web and backend events as one-item track envelopes;
//   - mobile and help-desk events as flat /ingest/event bodies;
//   - records as /ingest/entity bodies with their users and links;
//   - profiles as user records on /ingest/entity — the merge /ingest/user
//     performs, with the profile's own time;
//   - the requests that fail as the bodies their clients sent.
//
// Records and profiles come from the order service. photoBase is where the
// profile photos are drawn (photoURL).
func plan(ds *Dataset, from, to time.Time, photoBase string) []request {
	in := func(t time.Time) bool { return t.After(from) && !t.After(to) }
	var reqs []request
	server := serverApp(ds)
	sessions := map[string]*Session{}
	deviceSession := map[string]*Session{}
	for i := range ds.Sessions {
		sess := &ds.Sessions[i]
		sessions[webstats.VisitorSessionId(sess.DeviceId, sess.SessionId)] = sess
		if deviceSession[sess.DeviceId] == nil {
			deviceSession[sess.DeviceId] = sess
		}
	}

	type group struct {
		appId, version  string
		device, session string
		events          []map[string]any
	}
	var groups []*group
	byKey := map[string]*group{}
	for i := range ds.Occurrences {
		o := &ds.Occurrences[i]
		if !in(o.Timestamp) {
			continue
		}
		switch {
		case o.Platform == models.PlatformWeb && o.DeviceId != "" && o.SessionId != "":
			key := webstats.VisitorSessionId(o.DeviceId, o.SessionId)
			g := byKey[key]
			if g == nil {
				g = &group{appId: o.AppId, version: o.Version, device: o.DeviceId, session: o.SessionId}
				byKey[key] = g
				groups = append(groups, g)
			}
			g.events = append(g.events, eventItem(o, "event"))
		case o.Platform == models.PlatformWeb || o.Platform == models.PlatformBackend:
			env := map[string]any{"items": []any{eventItem(o, "event")}}
			meta := queue.Meta{AppVersion: o.Version, UserAgent: serverUserAgent}
			if o.Platform == models.PlatformWeb {
				meta.UserAgent = browserUserAgent(nil)
			}
			if o.DeviceId != "" {
				env["device_id"], env["session_id"] = o.DeviceId, o.SessionId
				meta.DeviceId, meta.SessionId = o.DeviceId, o.SessionId
			}
			reqs = append(reqs, request{at: o.Timestamp, kind: "track", appId: o.AppId, meta: meta, body: marshal(env)})
		default:
			ev := eventItem(o, "event_key")
			if o.DeviceId != "" {
				ev["device_id"], ev["session_id"] = o.DeviceId, o.SessionId
			}
			ua := androidUserAgent
			if o.Platform == models.PlatformIOS {
				ua = iosUserAgent
			}
			reqs = append(reqs, request{at: o.Timestamp, kind: "event", appId: o.AppId,
				meta: queue.Meta{AppVersion: o.Version, UserAgent: ua}, body: marshal(ev)})
		}
	}

	for _, g := range groups {
		sess := sessions[webstats.VisitorSessionId(g.device, g.session)]
		if sess == nil {
			// An event naming a session the sample never described: the
			// same browser, as another of the device's sessions says.
			sess = deviceSession[g.device]
		}
		meta := queue.Meta{AppVersion: g.version, UserAgent: browserUserAgent(sess),
			DeviceId: g.device, SessionId: g.session}
		var sctx map[string]any
		if sess != nil {
			meta.AcceptLanguage = acceptLanguage(sess.Language)
			meta.GeoCountry, meta.GeoCity = sess.Country, sess.City
			if sctx = sessionContext(sess); sctx != nil {
				meta.Context = marshal(sctx)
			}
		}
		for _, chunk := range envelopeChunks(g.device, g.session, sctx, g.events) {
			at, _ := chunk[0]["timestamp"].(time.Time)
			env := map[string]any{"device_id": g.device, "session_id": g.session, "items": chunk}
			if sctx != nil {
				env["context"] = sctx
			}
			reqs = append(reqs, request{at: at, kind: "track", appId: g.appId, meta: meta, body: marshal(env)})
		}
	}

	serverMeta := queue.Meta{UserAgent: serverUserAgent}
	record := func(first, last time.Time, body map[string]any) {
		if in(first) {
			b := make(map[string]any, len(body)+1)
			for k, v := range body {
				b[k] = v
			}
			b["timestamp"] = first
			reqs = append(reqs, request{at: first, kind: "entity", appId: server.Id, meta: serverMeta, body: marshal(b)})
		}
		// A later sync of the same record: the merge changes nothing, the
		// last-seen bound moves.
		if last.After(first) && in(last) {
			b := make(map[string]any, len(body)+1)
			for k, v := range body {
				b[k] = v
			}
			b["timestamp"] = last
			reqs = append(reqs, request{at: last, kind: "entity", appId: server.Id, meta: serverMeta, body: marshal(b)})
		}
	}
	for i := range ds.Users {
		u := &ds.Users[i]
		body := map[string]any{"model": models.UserModelKey, "id": u.UserId}
		if data := profileData(u, photoBase); len(data) > 0 {
			body["data"] = data
		}
		record(u.FirstSeen, u.LastSeen, body)
	}
	for i := range ds.Entities {
		e := &ds.Entities[i]
		body := map[string]any{"model": e.ModelKey, "id": e.EntityId}
		if len(e.Data) > 0 {
			body["data"] = e.Data
		}
		if len(e.Users) > 0 {
			body["users"] = userRefs(e.Users)
		}
		if len(e.Refs) > 0 {
			refs := make([]map[string]any, 0, len(e.Refs))
			for _, r := range e.Refs {
				refs = append(refs, map[string]any{"model": r.Model, "id": r.Id})
			}
			body["models"] = refs
		}
		record(e.FirstSeen, e.LastSeen, body)
	}

	for _, f := range ds.Failed {
		if in(f.ReceivedAt) {
			reqs = append(reqs, request{at: f.ReceivedAt, kind: "event", appId: f.AppId,
				meta: queue.Meta{UserAgent: androidUserAgent}, body: []byte(f.Sample)})
		}
	}

	sort.SliceStable(reqs, func(i, j int) bool { return reqs[i].at.Before(reqs[j].at) })
	return reqs
}

// enqueueRun caps one bulk enqueue.
const enqueueRun = 500

// enqueue hands the requests to the queue in order. Neighbours sharing
// their kind, app and request context go in one bulk insert, which the
// queue keeps in order; anything else is its own call, as its own request
// was. A request of an app apps does not hold is dropped (sendingApps).
// Returns how many requests were queued.
func enqueue(ctx context.Context, q *queue.Queue, apps map[string]*models.App, reqs []request) (int, error) {
	n := 0
	for i := 0; i < len(reqs); {
		key := reqs[i].runKey()
		j := i + 1
		for j < len(reqs) && j-i < enqueueRun && reqs[j].runKey() == key {
			j++
		}
		if app := apps[reqs[i].appId]; app != nil {
			bodies := make([][]byte, 0, j-i)
			for k := i; k < j; k++ {
				bodies = append(bodies, reqs[k].body)
			}
			if _, err := q.EnqueueBatch(ctx, reqs[i].kind, app, reqs[i].meta, bodies); err != nil {
				return n, err
			}
			n += len(bodies)
		}
		i = j
	}
	return n, nil
}

// eventItem renders an occurrence as the wire's event item; keyField is
// "event" on a track envelope and "event_key" on /ingest/event.
func eventItem(o *models.Occurrence, keyField string) map[string]any {
	ev := map[string]any{keyField: o.EventKey, "timestamp": o.Timestamp.UTC()}
	if o.Id != "" {
		ev["id"] = o.Id
	}
	if len(o.Users) == 1 && models.ActorRole(o.Users[0].Role) == models.RoleActor {
		ev["user_id"] = o.Users[0].Id
	} else if len(o.Users) > 0 {
		ev["users"] = userRefs(o.Users)
	} else if o.UserId != "" {
		ev["user_id"] = o.UserId
	}
	if len(o.Models) > 0 {
		refs := make([]map[string]any, 0, len(o.Models))
		for _, m := range o.Models {
			refs = append(refs, map[string]any{"model": m.Model, "id": m.Id})
		}
		ev["models"] = refs
	}
	if len(o.Properties) > 0 {
		ev["properties"] = o.Properties
	}
	if o.Count > 1 {
		ev["count"] = o.Count
	}
	if o.Sum != 0 {
		ev["sum"] = o.Sum
	}
	if o.Duration > 0 {
		ev["duration"] = o.Duration
	}
	return ev
}

// userRefs renders related users with their roles.
func userRefs(users []models.OccurrenceUser) []map[string]any {
	out := make([]map[string]any, 0, len(users))
	for _, u := range users {
		ref := map[string]any{"id": u.Id}
		if u.Role != "" {
			ref["role"] = u.Role
		}
		out = append(out, ref)
	}
	return out
}

// envelopeChunks splits a session's items into envelopes under the body
// cap, in order — what a browser that batches would send.
func envelopeChunks(device, session string, sctx map[string]any, items []map[string]any) [][]map[string]any {
	base := len(marshal(map[string]any{"device_id": device, "session_id": session, "context": sctx, "items": []any{}}))
	limit := int(handlers.MaxBodyBytes) - 64
	var out [][]map[string]any
	var cur []map[string]any
	size := base
	for _, it := range items {
		n := len(marshal(it)) + 1
		if len(cur) > 0 && size+n > limit {
			out = append(out, cur)
			cur, size = nil, base
		}
		cur = append(cur, it)
		size += n
	}
	if len(cur) > 0 {
		out = append(out, cur)
	}
	return out
}

// sessionContext is the context object the web tag resends with a
// session's items.
func sessionContext(sess *Session) map[string]any {
	ctx := map[string]any{}
	set := func(k, v string) {
		if v != "" {
			ctx[k] = v
		}
	}
	set("resolution", sess.Resolution)
	set("language", sess.Language)
	if sess.ReferrerDomain != "" {
		ctx["referrer"] = "https://" + sess.ReferrerDomain + "/"
	}
	set("utm_source", sess.UtmSource)
	set("utm_medium", sess.UtmMedium)
	set("utm_campaign", sess.UtmCampaign)
	if len(ctx) == 0 {
		return nil
	}
	return ctx
}

// acceptLanguage is the header a browser set to the language sends.
func acceptLanguage(lang string) string {
	if lang == "" {
		return ""
	}
	base, _, _ := strings.Cut(lang, "-")
	if base == lang {
		return lang
	}
	return lang + "," + base + ";q=0.9"
}

// profileData renders a profile as a user record's data: the predefined
// fields by name, custom data beside them.
func profileData(u *models.User, photoBase string) map[string]any {
	data := map[string]any{}
	set := func(k, v string) {
		if v != "" {
			data[k] = v
		}
	}
	set("name", u.Name)
	set("username", u.Username)
	set("email", u.Email)
	set("organization", u.Organization)
	set("phone", u.Phone)
	if u.Picture != "" {
		set("picture", photoURL(u.Picture, photoBase))
	}
	set("gender", u.Gender)
	if u.BirthYear > 0 {
		data["birth_year"] = u.BirthYear
	}
	for k, v := range u.Custom {
		data[k] = v
	}
	return data
}

// serverApp is the app records and profiles come from: the sample's
// backend app.
func serverApp(ds *Dataset) *models.App {
	for i := range ds.Apps {
		if ds.Apps[i].Platform == models.PlatformBackend {
			return &ds.Apps[i]
		}
	}
	return &ds.Apps[0]
}

// marshal encodes a request body. A body is built from maps of plain
// values, so encoding cannot fail; HTML characters stay as they are, like
// a client's encoder leaves them.
func marshal(v any) []byte {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		panic(fmt.Sprintf("demo: encode a request: %v", err))
	}
	return bytes.TrimRight(b.Bytes(), "\n")
}

// browserUserAgent builds the User-Agent a browser of the session's
// technology sends, so the worker reads the session's operating system,
// browser and device type back from it. Two things a real user agent
// cannot say come back differently: Windows 11 sends "Windows NT 10.0"
// like Windows 10, so both read as Windows 10.0; and the parser names
// Samsung's browser "Samsung Browser". Browser versions are kept to their
// major part, as the worker keeps them. Nil (no session known) is a desktop
// Chrome.
func browserUserAgent(sess *Session) string {
	osName, osVersion, browser, browserVersion, deviceType := "Windows", "", "Chrome", "", "desktop"
	if sess != nil {
		osName, browser, deviceType = sess.Os, sess.Browser, sess.DeviceType
		osVersion = strings.TrimSpace(strings.TrimPrefix(sess.OsVersion, sess.Os))
		browserVersion = strings.TrimSpace(strings.TrimPrefix(sess.BrowserVersion, sess.Browser))
	}
	major, _, _ := strings.Cut(browserVersion, ".")
	if major == "" {
		major = "128"
	}
	tablet, mobile := deviceType == "tablet", deviceType == "mobile"
	underscored := strings.ReplaceAll(osVersion, ".", "_")

	if browser == "Firefox" {
		var platform string
		switch osName {
		case "Windows":
			platform = "Windows NT 10.0; Win64; x64"
		case "macOS":
			platform = "Macintosh; Intel Mac OS X " + orDefault(osVersion, "10.15")
		case "Android":
			kind := "Mobile"
			if tablet {
				kind = "Tablet"
			}
			return fmt.Sprintf("Mozilla/5.0 (Android %s; %s; rv:%s.0) Gecko/%s.0 Firefox/%s.0", orDefault(osVersion, "14"), kind, major, major, major)
		default:
			platform = "X11; Linux"
		}
		return fmt.Sprintf("Mozilla/5.0 (%s; rv:%s.0) Gecko/20100101 Firefox/%s.0", platform, major, major)
	}

	if osName == "iOS" {
		device := "iPhone; CPU iPhone OS " + orDefault(underscored, "17_6") + " like Mac OS X"
		if tablet {
			device = "iPad; CPU OS " + orDefault(underscored, "17_6") + " like Mac OS X"
		}
		engine := "AppleWebKit/605.1.15 (KHTML, like Gecko)"
		switch browser {
		case "Safari":
			return fmt.Sprintf("Mozilla/5.0 (%s) %s Version/%s.0 Mobile/15E148 Safari/604.1", device, engine, major)
		case "Chrome":
			return fmt.Sprintf("Mozilla/5.0 (%s) %s CriOS/%s.0.0.0 Mobile/15E148 Safari/604.1", device, engine, major)
		default:
			return fmt.Sprintf("Mozilla/5.0 (%s) %s Mobile/15E148 %s/%s", device, engine, strings.ReplaceAll(browser, " ", ""), browserVersion)
		}
	}

	var platform string
	switch osName {
	case "Windows":
		platform = "Windows NT 10.0; Win64; x64"
	case "macOS":
		if browser == "Safari" {
			return fmt.Sprintf("Mozilla/5.0 (Macintosh; Intel Mac OS X %s) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/%s.0 Safari/605.1.15",
				orDefault(underscored, "10_15_7"), major)
		}
		platform = "Macintosh; Intel Mac OS X " + orDefault(underscored, "10_15_7")
	case "Android":
		// The parser calls an Android device a tablet only when its user
		// agent says so; a tablet's model string here does.
		model := "Pixel 8"
		if tablet {
			model = "SM-X710 Tablet"
		}
		platform = "Linux; Android " + orDefault(osVersion, "14") + "; " + model
	default:
		platform = "X11; Linux"
	}
	tail := "Safari/537.36"
	if mobile {
		tail = "Mobile Safari/537.36"
	}
	switch browser {
	case "Chrome":
		return fmt.Sprintf("Mozilla/5.0 (%s) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/%s.0.0.0 %s", platform, major, tail)
	case "Edge":
		return fmt.Sprintf("Mozilla/5.0 (%s) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/%s.0.0.0 %s Edg/%s.0.0.0", platform, major, tail, major)
	case "Samsung Internet":
		return fmt.Sprintf("Mozilla/5.0 (%s) AppleWebKit/537.36 (KHTML, like Gecko) SamsungBrowser/%s.0 Chrome/122.0.0.0 %s", platform, major, tail)
	default:
		// A Chromium browser that names itself after the engine's tokens.
		return fmt.Sprintf("Mozilla/5.0 (%s) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/129.0.0.0 %s %s/%s",
			platform, tail, strings.ReplaceAll(browser, " ", ""), orDefault(browserVersion, major))
	}
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}
