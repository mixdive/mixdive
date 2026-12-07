package demo

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"math"
	"math/rand/v2"
	"sort"
	"strings"
	"time"

	"github.com/mixdive/mixdive/models"
)

// The simulation: people and devices accumulate day by day over poolDays;
// the last historyDays of them also produce traffic — web sessions through
// the storefront funnel, mobile app sessions, the order service's lifecycle
// events, help-desk tickets — as raw occurrences and visitor sessions.
//
// Determinism: every day draws from its own generator seeded by the
// absolute date, and the pools are built in date order, so a given calendar
// day produces the same people, devices and activity whichever day the
// dataset is generated on. History stays stable as the window slides.

// orderBookOpened is where order numbers start counting (sim.checkout).
var orderBookOpened = time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)

// ---- random helpers ----

func dayRng(day time.Time) *rand.Rand {
	return rand.New(rand.NewPCG(seed, uint64(day.Unix()/86400)))
}

func pick(r *rand.Rand, w []weighted) string {
	var total float64
	for _, x := range w {
		total += x.w
	}
	x := r.Float64() * total
	for _, c := range w {
		x -= c.w
		if x < 0 {
			return c.v
		}
	}
	return w[len(w)-1].v
}

func chance(r *rand.Rand, p float64) bool { return r.Float64() < p }

func between(r *rand.Rand, lo, hi int) int { return lo + r.IntN(hi-lo+1) }

func hexId(r *rand.Rand, n int) string {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(r.IntN(256))
	}
	return hex.EncodeToString(b)
}

// uuidLike renders a random id in UUID shape — what a client generating
// its own ids sends.
func uuidLike(r *rand.Rand) string {
	return uuidShape(hexId(r, 16))
}

func uuidShape(h string) string {
	return h[0:8] + "-" + h[8:12] + "-4" + h[13:16] + "-a" + h[17:20] + "-" + h[20:32]
}

// factId names a fact the simulation mints while it simulates a day — an
// event, an order, a ticket, a browser — as a hash of the fact itself: a
// draw from the day's stream and what the fact is. The sample is generated
// again every day, and a day's stream is not always consumed the same way
// by the next day's generation (what is known about the future changes),
// so a bare draw can name one event in one generation and another event in
// the next. Sent by both, the second would read as a retry of the first.
// With the fact in the hash, one fact keeps its id across generations and
// two facts never share one.
func factId(draw string, fact ...any) string {
	h := sha1.New()
	h.Write([]byte(draw))
	for _, f := range fact {
		fmt.Fprintf(h, "\x00%v", f)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// clock picks a time of day on day following the activity curve.
func clock(r *rand.Rand, day time.Time) time.Time {
	var total float64
	for _, w := range hourWeights {
		total += w
	}
	x := r.Float64() * total
	hour := 23
	for h, w := range hourWeights {
		x -= w
		if x < 0 {
			hour = h
			break
		}
	}
	return day.Add(time.Duration(hour)*time.Hour + time.Duration(r.IntN(3600))*time.Second)
}

func money(v float64) float64 { return math.Round(v*100) / 100 }

// ---- simulation state ----

type simUser struct {
	id          string
	first, last string
	name        string
	username    string
	email       string
	gender      string
	birthYear   int
	phone       string
	picture     string
	org         string
	tier        string
	optIn       bool
	region      *region
	city        string
	language    string
	loginMethod string
	signedUp    time.Time
	channel     string
	activity    float64
	mobile      models.Platform // "" when the user never installed the app
	webDevice   *simDevice
	referredBy  *simUser
	rewarded    bool
	preOrders   int
	orders      []*simOrder
	isAgent     bool
}

type simDevice struct {
	id             string
	os, osVersion  string
	browser        string
	browserVersion string
	deviceType     string
	resolution     string
	language       string
	country, city  string
	created        time.Time
}

type simOrder struct {
	id       string
	number   string
	user     *simUser
	products []*product
	placed   time.Time
	total    float64
	status   string
}

type sim struct {
	today       time.Time
	windowStart time.Time
	ds          *Dataset

	users    []*simUser
	cum      []float64 // cumulative activity weights, users order
	eligible int       // users signed up before the day being simulated
	agents   []*simUser
	emails   map[string]bool

	anonDevices []*simDevice // anonymous devices, creation order
	anonBorn    []*simDevice // today's fresh anonymous devices, unused yet
	anonOld     int          // anonymous devices created before today

	productCum       []float64
	productViews     map[string]int64
	productPurchases map[string]int64
	productReviews   map[string][]int
	couponUses       map[string]int64
	orders           []*simOrder
	tickets          []*simTicket
}

type simTicket struct {
	id       string
	user     *simUser
	agent    *simUser
	opened   time.Time
	resolved time.Time
	category string
	channel  string
	priority string
	subject  string
}

// generate builds the whole dataset for today (midnight UTC).
func generate(today time.Time) *Dataset {
	today = today.UTC().Truncate(24 * time.Hour)
	s := &sim{
		today:            today,
		windowStart:      today.AddDate(0, 0, -(historyDays - 1)),
		emails:           map[string]bool{},
		productViews:     map[string]int64{},
		productPurchases: map[string]int64{},
		productReviews:   map[string][]int{},
		couponUses:       map[string]int64{},
	}
	s.ds = &Dataset{
		Organization: organization(today),
		Projects:     projects(today),
		ServerUrl:    serverUrl,
		Accounts:     accounts(today),
		Apps:         appsAt(today),
		Events:       eventDefs(),
		Models:       modelDefs(today),
	}
	var total float64
	for _, p := range products {
		total += p.weight
		s.productCum = append(s.productCum, total)
	}
	s.addAgents()
	for d := -poolDays; d <= 0; d++ {
		day := today.AddDate(0, 0, d)
		r := dayRng(day)
		s.eligible = len(s.users)
		s.anonOld = len(s.anonDevices)
		s.anonBorn = s.anonBorn[:0]
		newUsers := s.newDay(day, r)
		if d >= -(historyDays - 1) {
			s.simulateDay(day, r, newUsers)
		}
	}
	s.finish()
	return s.ds
}

// addAgents creates the help-desk staff — users too, with the agent role on
// tickets.
func (s *sim) addAgents() {
	r := rand.New(rand.NewPCG(seed, 1))
	names := [][2]string{{"Nadia", "Rahman"}, {"Tom", "Becker"}, {"Isla", "Fraser"}, {"Mateus", "Costa"}, {"Yuki", "Tanaka"}}
	genders := []string{"female", "male", "female", "male", "female"}
	created := s.today.AddDate(0, 0, -poolDays)
	for i, n := range names {
		u := &simUser{
			id: uuidLike(r), first: n[0], last: n[1], name: n[0] + " " + n[1],
			username: strings.ToLower(n[0] + "." + n[1]), email: strings.ToLower(n[0]+"."+n[1]) + "@acme-ecommerce.example",
			gender: genders[i], birthYear: 1984 + i*3, org: "Acme Ecommerce Company",
			picture: "https://avatars.acme-ecommerce.example/staff/" + strings.ToLower(n[0]) + ".png",
			region:  &regions[0], city: "Austin", language: "en-US", loginMethod: "google",
			signedUp: created.AddDate(0, 0, i*2), activity: 1, isAgent: true,
		}
		s.emails[u.email] = true
		s.agents = append(s.agents, u)
	}
}

// newDay creates the day's sign-ups and fresh anonymous devices, and
// returns the new users (for their sign-up sessions when the day is in the
// window).
func (s *sim) newDay(day time.Time, r *rand.Rand) []*simUser {
	// Identities must not depend on where the window sits: the day's
	// sign-ups and fresh devices draw from weekday shape and noise only,
	// never from the (today-relative) trend or campaign lifts.
	n := int(math.Round(signupsPerDay * weekdayFactor[int(day.Weekday())] * (0.7 + 0.6*r.Float64())))
	var out []*simUser
	for i := 0; i < n; i++ {
		u := s.newUser(day, r)
		out = append(out, u)
	}
	// Fresh anonymous browsers for the day.
	nd := int(math.Round(11 * weekdayFactor[int(day.Weekday())] * (0.7 + 0.6*r.Float64())))
	for i := 0; i < nd; i++ {
		d := s.newDevice(r, day, nil)
		s.anonDevices = append(s.anonDevices, d)
		s.anonBorn = append(s.anonBorn, d)
	}
	return out
}

// traffic is the day's traffic multiplier: weekday shape, a seasonal swing
// keyed on the calendar (stable as the window slides), and the campaign
// schedule's lifts.
func (s *sim) traffic(day time.Time) float64 {
	f := weekdayFactor[int(day.Weekday())]
	f *= 1 + 0.15*math.Sin(2*math.Pi*float64(day.YearDay())/365)
	for _, c := range s.activeCampaigns(day) {
		if c.lift > 1 {
			f *= c.lift
		}
	}
	return f
}

// activeCampaigns lists the campaigns running on the day.
func (s *sim) activeCampaigns(day time.Time) []*campaign {
	ago := int(s.today.Sub(day).Hours() / 24)
	var out []*campaign
	for i := range campaigns {
		c := &campaigns[i]
		if ago > c.from || ago < c.to {
			continue
		}
		if c.fridaysOnly && day.Weekday() != time.Friday {
			continue
		}
		if c.name == "weekly_deals" && day.Weekday() != time.Tuesday {
			continue
		}
		out = append(out, c)
	}
	return out
}

// newUser creates one customer with a coherent profile.
func (s *sim) newUser(day time.Time, r *rand.Rand) *simUser {
	reg := &regions[weightedIndex(r, regionWeights())]
	u := &simUser{
		id:       uuidLike(r),
		region:   reg,
		signedUp: clock(r, day),
		activity: math.Pow(r.Float64(), 2.5)*4 + 0.15,
	}
	if chance(r, 0.52) {
		u.first, u.gender = femaleNames[r.IntN(len(femaleNames))], "female"
	} else {
		u.first, u.gender = maleNames[r.IntN(len(maleNames))], "male"
	}
	u.last = lastNames[r.IntN(len(lastNames))]
	u.name = u.first + " " + u.last
	base := strings.ToLower(ascii(u.first) + "." + ascii(u.last))
	u.username = base
	domain := pick(r, emailDomains)
	u.email = base + "@" + domain
	for n := 2; s.emails[u.email]; n++ {
		u.username = fmt.Sprintf("%s%d", base, n)
		u.email = fmt.Sprintf("%s%d@%s", base, n, domain)
	}
	s.emails[u.email] = true
	u.city = pick(r, reg.cities)
	u.language = pick(r, reg.language)
	u.loginMethod = pick(r, loginMethods)
	u.tier = pick(r, loyaltyTiers)
	u.optIn = chance(r, 0.62)
	if !chance(r, 0.5) {
		u.gender = "" // not every sign-up shares it
	}
	if chance(r, 0.45) {
		u.birthYear = between(r, 1958, 2006)
	}
	if chance(r, 0.65) {
		u.phone = reg.phone + fmt.Sprintf("%03d", r.IntN(1000))
	}
	if chance(r, 0.4) {
		u.picture = "https://avatars.acme-ecommerce.example/" + u.username + ".png"
	}
	if chance(r, 0.08) {
		u.org = organizations[r.IntN(len(organizations))]
	}
	if chance(r, 0.45) {
		if chance(r, 0.55) {
			u.mobile = models.PlatformIOS
		} else {
			u.mobile = models.PlatformAndroid
		}
	}
	u.channel = pick(r, []weighted{{"organic", 40}, {"paid_social", 18}, {"newsletter", 12}, {"referral", 10}, {"app_store", 12}, {"search_ads", 8}})
	if u.channel == "referral" && s.eligible > 0 {
		u.referredBy = s.users[r.IntN(s.eligible)]
	}
	// Drawn unconditionally so the RNG sequence is the same whether the
	// day is in the window or before it.
	pre := int(math.Pow(r.Float64(), 3) * 9)
	if day.Before(s.windowStart) {
		u.preOrders = pre
	}
	u.webDevice = s.newDevice(r, day, u)
	s.users = append(s.users, u)
	var prev float64
	if len(s.cum) > 0 {
		prev = s.cum[len(s.cum)-1]
	}
	s.cum = append(s.cum, prev+u.activity)
	return u
}

// ascii folds the few non-ASCII letters the name pools carry for
// usernames and emails.
func ascii(v string) string {
	rep := strings.NewReplacer("ş", "s", "ç", "c", "ı", "i", "ğ", "g", "ö", "o", "ü", "u", "é", "e", "í", "i", "ó", "o", "á", "a", "ú", "u", "Ş", "S", "Ç", "C", "İ", "I", "Ğ", "G", "Ö", "O", "Ü", "U", "ü", "u", "ß", "ss", " ", "")
	return rep.Replace(v)
}

func regionWeights() []float64 {
	out := make([]float64, len(regions))
	for i, r := range regions {
		out[i] = r.w
	}
	return out
}

func weightedIndex(r *rand.Rand, w []float64) int {
	var total float64
	for _, x := range w {
		total += x
	}
	x := r.Float64() * total
	for i, c := range w {
		x -= c
		if x < 0 {
			return i
		}
	}
	return len(w) - 1
}

// newDevice creates a browser device: technology from the OS table,
// geography from its owner (or a fresh draw for anonymous ones). Devices
// born before the window are declared on the dataset so the snapshot knows
// they are old.
func (s *sim) newDevice(r *rand.Rand, day time.Time, owner *simUser) *simDevice {
	osw := make([]float64, len(osTable))
	for i, o := range osTable {
		osw[i] = o.w
	}
	o := osTable[weightedIndex(r, osw)]
	d := &simDevice{id: hexId(r, 12), os: o.name, created: clock(r, day)}
	if o.versions != nil {
		d.osVersion = o.name + " " + pick(r, o.versions)
	}
	d.browser = pick(r, o.browsers)
	d.browserVersion = d.browser + " " + pick(r, browserVersions[d.browser])
	d.deviceType = pick(r, o.device)
	d.resolution = pick(r, o.resolutions)
	if owner != nil {
		d.language, d.country, d.city = owner.language, owner.region.country, owner.city
		d.created = owner.signedUp
	} else {
		reg := &regions[weightedIndex(r, regionWeights())]
		d.language, d.country, d.city = pick(r, reg.language), reg.country, pick(r, reg.cities)
	}
	ownerId := ""
	if owner != nil {
		ownerId = owner.id
	}
	d.id = "d_" + factId(d.id, d.created.UnixNano(), ownerId, d.os, d.browserVersion, d.city)[:24]
	if day.Before(s.windowStart) {
		s.ds.Devices = append(s.ds.Devices, Device{Id: d.id, FirstSeen: d.created})
	}
	return d
}

// pickUser draws an established customer, activity-weighted.
func (s *sim) pickUser(r *rand.Rand) *simUser {
	if s.eligible == 0 {
		return nil
	}
	x := r.Float64() * s.cum[s.eligible-1]
	i := sort.SearchFloat64s(s.cum[:s.eligible], x)
	if i >= s.eligible {
		i = s.eligible - 1
	}
	return s.users[i]
}

// pickProduct draws a catalog item, popularity-weighted.
func (s *sim) pickProduct(r *rand.Rand) *product {
	x := r.Float64() * s.productCum[len(s.productCum)-1]
	i := sort.SearchFloat64s(s.productCum, x)
	if i >= len(products) {
		i = len(products) - 1
	}
	return &products[i]
}

// ---- the day ----

func (s *sim) simulateDay(day time.Time, r *rand.Rand, newUsers []*simUser) {
	f := s.traffic(day)
	ago := int(s.today.Sub(day).Hours() / 24)

	// Sign-ups: web or in the app, each a session ending in sign_up.
	for _, u := range newUsers {
		if u.mobile != "" && chance(r, 0.4) {
			s.mobileSession(day, r, u, true)
		} else {
			s.webSession(day, r, u.webDevice, u, true)
		}
	}

	nWeb := int(math.Round(webSessionsPerDay * f * (0.85 + 0.3*r.Float64())))
	for i := 0; i < nWeb; i++ {
		if chance(r, 0.55) {
			u := s.pickUser(r)
			if u == nil {
				continue
			}
			dev := u.webDevice
			if chance(r, 0.1) {
				dev = s.newDevice(r, day, u) // a second browser — a new visitor
			}
			s.webSession(day, r, dev, u, false)
			continue
		}
		var dev *simDevice
		if s.anonOld > 0 && chance(r, 0.5) {
			dev = s.anonDevices[r.IntN(s.anonOld)]
		} else if len(s.anonBorn) > 0 {
			dev, s.anonBorn = s.anonBorn[0], s.anonBorn[1:]
		} else {
			dev = s.newDevice(r, day, nil)
			s.anonDevices = append(s.anonDevices, dev)
		}
		s.webSession(day, r, dev, nil, false)
	}

	nMobile := int(math.Round(mobileSessionsPerDay * f * (0.85 + 0.3*r.Float64())))
	for i := 0; i < nMobile; i++ {
		u := s.pickUser(r)
		if u == nil || u.mobile == "" {
			continue
		}
		s.mobileSession(day, r, u, false)
	}

	nTickets := int(math.Round(ticketsPerDay * (0.6 + 0.8*r.Float64())))
	if day.Weekday() == time.Saturday || day.Weekday() == time.Sunday {
		nTickets = nTickets / 2
	}
	for i := 0; i < nTickets; i++ {
		if u := s.pickUser(r); u != nil {
			s.ticket(day, r, u, s.agents[r.IntN(len(s.agents))])
		}
	}

	// Junk keys: the typo from the legacy storefront's last days, and a
	// developer's test event.
	if ago >= historyDays-9 {
		for i := 0; i < between(r, 2, 5); i++ {
			p := s.pickProduct(r)
			o := s.occ(r, evTypo, clock(r, day), apps[5].Id, models.PlatformWeb, "", nil, nil,
				map[string]any{"product_id": p.id})
			o.DeviceId = s.anonDevices[r.IntN(len(s.anonDevices))].id
		}
	}
	if ago == historyDays-12 {
		for i := 0; i < 5; i++ {
			s.occ(r, evTest, day.Add(time.Duration(9*3600+i*40)*time.Second), appBackend, models.PlatformBackend,
				"2026.03.1", nil, nil, map[string]any{"debug": true, "attempt": i + 1})
		}
	}
}

// ---- occurrences ----

// occ appends one raw occurrence and returns it for stamping measures and
// visitor ids. The main actor mirror follows the worker's rule: the first
// actor, else the first related user.
func (s *sim) occ(r *rand.Rand, key string, ts time.Time, appId string, platform models.Platform, version string,
	users []models.OccurrenceUser, refs []models.ModelRef, props map[string]any) *models.Occurrence {
	o := models.Occurrence{
		Id: uuidShape(factId(uuidLike(r), key, ts.UnixNano(), appId)), EventKey: key, Users: users, Models: refs,
		AppId: appId, Platform: platform, Version: version,
		Properties: props, Timestamp: ts,
	}
	for _, u := range users {
		if o.UserId == "" || models.ActorRole(u.Role) == models.RoleActor {
			o.UserId = u.Id
		}
		if models.ActorRole(u.Role) == models.RoleActor {
			break
		}
	}
	s.ds.Occurrences = append(s.ds.Occurrences, o)
	return &s.ds.Occurrences[len(s.ds.Occurrences)-1]
}

func actor(u *simUser) []models.OccurrenceUser {
	if u == nil {
		return nil
	}
	return []models.OccurrenceUser{{Id: u.id, Role: models.RoleActor}}
}

func ref(model, id string) []models.ModelRef { return []models.ModelRef{{Model: model, Id: id}} }

func productProps(p *product) map[string]any {
	return map[string]any{"product_id": p.id, "name": p.name, "category": p.category, "price": p.price}
}

// versionFor picks a client app version for the day — newer builds take
// over as the window approaches today.
func (s *sim) versionFor(r *rand.Rand, platform models.Platform, day time.Time) string {
	ago := int(s.today.Sub(day).Hours() / 24)
	switch platform {
	case models.PlatformIOS:
		switch {
		case ago > 60:
			return pick(r, []weighted{{"3.4.2", 80}, {"3.4.1", 20}})
		case ago > 20:
			return pick(r, []weighted{{"3.5.0", 65}, {"3.4.2", 35}})
		default:
			return pick(r, iosVersions)
		}
	case models.PlatformAndroid:
		switch {
		case ago > 60:
			return pick(r, []weighted{{"3.4.9", 75}, {"3.4.7", 25}})
		case ago > 20:
			return pick(r, []weighted{{"3.5.1", 60}, {"3.4.9", 40}})
		default:
			return pick(r, androidVersions)
		}
	default:
		if ago > 25 {
			return "2026.08.2"
		}
		return pick(r, backendVersions)
	}
}

// ---- web sessions ----

// webSession plays one storefront visit through the funnel and records its
// visitor session. user nil = anonymous browsing; signup = the visit ends
// in the account creation.
func (s *sim) webSession(day time.Time, r *rand.Rand, dev *simDevice, user *simUser, signup bool) {
	start := clock(r, day)
	if signup {
		start = user.signedUp.Add(-time.Duration(between(r, 120, 900)) * time.Second)
	}
	sessId := "s_" + hexId(r, 8)
	sess := Session{
		DeviceId: dev.id, SessionId: sessId, AppId: appWeb, Platform: models.PlatformWeb,
		Started: start, LastSeen: start,
		Os: dev.os, OsVersion: dev.osVersion, Browser: dev.browser, BrowserVersion: dev.browserVersion,
		DeviceType: dev.deviceType, Resolution: dev.resolution, Language: dev.language,
		Country: dev.country, City: dev.city,
	}
	if user != nil {
		sess.UserId = user.id
	}

	// Acquisition: a running campaign tags a share of sessions; the rest
	// arrive organically.
	var camp *campaign
	if active := s.activeCampaigns(day); len(active) > 0 && chance(r, 0.16) {
		camp = active[r.IntN(len(active))]
		sess.UtmSource, sess.UtmMedium, sess.UtmCampaign = camp.source, camp.medium, camp.name
		if camp.source != "newsletter" {
			sess.ReferrerDomain = camp.source + ".com"
		}
	} else {
		sess.ReferrerDomain = pick(r, referrers)
	}

	t := start
	var events, views int64
	emit := func(key string, props map[string]any, refs []models.ModelRef, users []models.OccurrenceUser) *models.Occurrence {
		if users == nil {
			users = actor(user)
		}
		o := s.occ(r, key, t, appWeb, models.PlatformWeb, "", users, refs, props)
		o.DeviceId, o.SessionId = dev.id, sessId
		if key == models.BuiltinPageView {
			views++
		} else {
			events++
		}
		return o
	}
	pageView := func(url, title string) {
		props := map[string]any{"url": url, "title": title}
		if views == 0 && sess.ReferrerDomain != "" {
			props["referrer"] = "https://" + sess.ReferrerDomain + "/"
		}
		emit(models.BuiltinPageView, props, nil, nil)
		t = t.Add(time.Duration(between(r, 8, 90)) * time.Second)
	}
	step := func() { t = t.Add(time.Duration(between(r, 3, 45)) * time.Second) }

	// Landing page.
	switch {
	case camp != nil && camp.name == "new_arrivals":
		pageView("/collections/new-arrivals", "New arrivals — Acme Store")
	case camp != nil:
		pageView("/sale", "Sale — Acme Store")
	case sess.ReferrerDomain == "":
		pageView(pick(r, []weighted{{"/", 70}, {"/account", 12}, {"/products", 18}}), "Acme Store")
	default:
		p := s.pickProduct(r)
		if chance(r, 0.5) {
			pageView("/products/"+p.slug, p.name+" — Acme Store")
			s.viewProduct(r, emit, &t, p, "search", dev, sessId)
		} else {
			pageView("/c/"+slug(p.category), p.category+" — Acme Store")
		}
	}

	// Identity.
	if user != nil {
		if signup {
			users := actor(user)
			if user.referredBy != nil {
				users = append(users, models.OccurrenceUser{Id: user.referredBy.id, Role: roleReferrer})
			}
			pageView("/account/register", "Create account — Acme Store")
			o := emit(models.BuiltinSignUp, map[string]any{"method": user.loginMethod}, nil, users)
			o.Id = "signup:" + user.id
			o.Timestamp = user.signedUp
			t = user.signedUp
			step()
		} else if chance(r, 0.45) {
			emit(models.BuiltinLogin, map[string]any{"method": user.loginMethod}, nil, nil)
			step()
		}
	}

	// Browsing.
	nViews := 0
	for chance(r, 0.62) && nViews < 7 {
		nViews++
	}
	var viewed []*product
	for i := 0; i < nViews; i++ {
		p := s.pickProduct(r)
		if i > 0 && chance(r, 0.5) && len(viewed) > 0 {
			// stay in the category
			cat := viewed[len(viewed)-1].category
			for tries := 0; tries < 4 && p.category != cat; tries++ {
				p = s.pickProduct(r)
			}
		}
		if chance(r, 0.3) {
			pageView("/c/"+slug(p.category), p.category+" — Acme Store")
		}
		pageView("/products/"+p.slug, p.name+" — Acme Store")
		s.viewProduct(r, emit, &t, p, pick(r, viewSources), dev, sessId)
		viewed = append(viewed, p)
	}
	if chance(r, 0.28) {
		q := pick(r, searchQueries)
		pageView("/search", "Search — Acme Store")
		emit(evSearch, map[string]any{"query": q, "results": between(r, 0, 48)}, nil, nil)
		step()
	}
	if len(viewed) > 0 && chance(r, 0.08) {
		p := viewed[r.IntN(len(viewed))]
		emit(evWishlistAdded, productProps(p), ref(mdProduct, p.id), nil)
		step()
	}

	// Cart and checkout.
	if len(viewed) > 0 && chance(r, 0.32) {
		var cart []cartLine
		n := 1
		if len(viewed) > 1 && chance(r, 0.4) {
			n = 2
		}
		for i := 0; i < n && i < len(viewed); i++ {
			p := viewed[len(viewed)-1-i]
			qty := pick(r, []weighted{{"1", 70}, {"2", 22}, {"3", 8}})
			q := int(qty[0] - '0')
			props := productProps(p)
			props["quantity"] = q
			o := emit(evAddToCart, props, ref(mdProduct, p.id), nil)
			o.Count = int64(q)
			cart = append(cart, cartLine{p, q})
			step()
		}
		pageView("/cart", "Your cart — Acme Store")
		if len(cart) > 1 && chance(r, 0.18) {
			removed := cart[len(cart)-1]
			cart = cart[:len(cart)-1]
			emit(evRemoveFromCart, productProps(removed.p), ref(mdProduct, removed.p.id), nil)
			step()
		}
		checkoutP := 0.55
		if user == nil {
			checkoutP = 0.22
		}
		if chance(r, checkoutP) {
			s.checkout(day, r, emit, pageView, &t, cart, user, camp, models.PlatformWeb, "", func(key string, props map[string]any, refs []models.ModelRef, users []models.OccurrenceUser) *models.Occurrence {
				return emit(key, props, refs, users)
			})
		}
	}

	if chance(r, 0.03) {
		emit(evNewsletter, map[string]any{"source": pick(r, newsletterSources)}, nil, nil)
		step()
	}
	reviewRoll := r.Float64() // drawn regardless, for a stable sequence
	if user != nil && len(user.orders) > 0 && reviewRoll < 0.05 {
		o := user.orders[r.IntN(len(user.orders))]
		if o.placed.Before(day) {
			p := o.products[r.IntN(len(o.products))]
			rating := int(pick(r, []weighted{{"5", 45}, {"4", 30}, {"3", 12}, {"2", 7}, {"1", 6}})[0] - '0')
			pageView("/products/"+p.slug+"/review", "Write a review — Acme Store")
			// The review widget sends the product as a plain property; the
			// admin linked product_id to Products, so the engine
			// relates each review to its product, as the worker would.
			emit(evReview, map[string]any{"product_id": p.id, "rating": rating, "verified_purchase": true},
				nil, nil)
			s.productReviews[p.id] = append(s.productReviews[p.id], rating)
			step()
		}
	}

	// The end beacon — most sessions send it.
	t = t.Add(time.Duration(between(r, 5, 60)) * time.Second)
	sess.LastSeen = t
	if chance(r, 0.92) {
		d := int64(t.Sub(start).Seconds())
		o := emit(models.BuiltinSessionEnd, map[string]any{"duration": d}, nil, nil)
		o.Id = sessId + ":end"
		sess.DurationSeconds = d
	}
	s.ds.Sessions = append(s.ds.Sessions, sess)
}

type cartLine struct {
	p   *product
	qty int
}

type emitFn func(key string, props map[string]any, refs []models.ModelRef, users []models.OccurrenceUser) *models.Occurrence

// viewProduct emits product_viewed with time-on-page as its duration.
func (s *sim) viewProduct(r *rand.Rand, emit emitFn, t *time.Time, p *product, source string, dev *simDevice, sessId string) {
	props := productProps(p)
	props["source"] = source
	o := emit(evProductViewed, props, ref(mdProduct, p.id), nil)
	dwell := between(r, 12, 240)
	o.Duration = float64(dwell)
	*t = t.Add(time.Duration(dwell) * time.Second)
	s.productViews[p.id]++
}

// checkout plays the checkout half of the funnel: checkout_started with
// the cart value and time spent, an optional coupon, a possible payment
// failure, and the order itself with its lifecycle scheduled on the order
// service.
func (s *sim) checkout(day time.Time, r *rand.Rand, emit emitFn, pageView func(url, title string), t *time.Time,
	cart []cartLine, user *simUser, camp *campaign, platform models.Platform, version string, _ emitFn) {
	var value float64
	var items int
	for _, l := range cart {
		value += l.p.price * float64(l.qty)
		items += l.qty
	}
	value = money(value)
	if pageView != nil {
		pageView("/checkout", "Checkout — Acme Store")
	}
	o := emit(evCheckout, map[string]any{"cart_value": value, "items": items, "currency": "USD"}, nil, nil)
	o.Sum = value
	dwell := between(r, 60, 420)
	o.Duration = float64(dwell)
	*t = t.Add(time.Duration(dwell) * time.Second)

	var cp *coupon
	if chance(r, 0.35) {
		code := ""
		if camp != nil && camp.couponCode != "" && chance(r, 0.7) {
			code = camp.couponCode
		} else if platform != models.PlatformWeb && chance(r, 0.5) {
			code = "APP10"
		} else if user != nil && user.tier == "gold" && chance(r, 0.5) {
			code = "VIP15"
		} else if user != nil && len(user.orders) == 0 && user.preOrders == 0 {
			code = "WELCOME10"
		} else {
			code = coupons[r.IntN(len(coupons))].code
		}
		for i := range coupons {
			if coupons[i].code == code {
				cp = &coupons[i]
			}
		}
		emit(evCouponApplied, map[string]any{"code": cp.code, "discount_pct": cp.pct, "cart_value": value}, ref(mdCoupon, cp.id), nil)
		s.couponUses[cp.id]++
		*t = t.Add(time.Duration(between(r, 5, 40)) * time.Second)
	}
	payment := pick(r, paymentMethods)
	if platform == models.PlatformIOS && chance(r, 0.4) {
		payment = "apple_pay"
	}
	if chance(r, 0.07) {
		emit(evPaymentFailed, map[string]any{"reason": pick(r, failureReasons), "payment_method": payment, "amount": value}, nil, nil)
		*t = t.Add(time.Duration(between(r, 20, 120)) * time.Second)
		if !chance(r, 0.5) {
			return
		}
		payment = "card"
	}
	completeP := 0.78
	if user == nil {
		completeP = 0.4
	}
	if !chance(r, completeP) {
		return
	}

	// The order.
	discount := 0.0
	if cp != nil {
		discount = money(value * float64(cp.pct) / 100)
	}
	shipping := pick(r, shippingMethods)
	shipCost := map[string]float64{"standard": 4.99, "express": 12.99, "pickup": 0}[shipping]
	if value-discount > 75 && shipping == "standard" {
		shipCost = 0
	}
	total := money(value - discount + shipCost)
	country := "US"
	if user != nil {
		country = user.region.country
	} else {
		country = regions[weightedIndex(r, regionWeights())].country
	}
	// The order number counts the minutes since the store opened its
	// order book, so numbers rise with time the same in every generation.
	buyerId := ""
	if user != nil {
		buyerId = user.id
	}
	ord := &simOrder{
		id:     "ord_" + factId(hexId(r, 6), t.UnixNano(), buyerId, total)[:12],
		number: fmt.Sprintf("A-%07d", int(t.Sub(orderBookOpened).Minutes())),
		user:   user, placed: *t, total: total, status: "placed",
	}
	for _, l := range cart {
		ord.products = append(ord.products, l.p)
		s.productPurchases[l.p.id] += int64(l.qty)
	}
	props := map[string]any{
		"order_id": ord.number, "total": total, "items": items, "currency": "USD",
		"payment_method": payment, "shipping_method": shipping, "shipping_country": country,
	}
	if cp != nil {
		props["coupon_code"] = cp.code
	}
	users := actor(user)
	var recipient *simUser
	if user != nil {
		users = []models.OccurrenceUser{{Id: user.id, Role: roleBuyer}}
		if chance(r, 0.06) && s.eligible > 1 {
			recipient = s.users[r.IntN(s.eligible)]
			if recipient != user {
				users = append(users, models.OccurrenceUser{Id: recipient.id, Role: roleRecipient})
				props["gift"] = true
			} else {
				recipient = nil
			}
		}
	}
	refs := []models.ModelRef{{Model: mdOrder, Id: ord.id}}
	for _, l := range cart {
		refs = append(refs, models.ModelRef{Model: mdProduct, Id: l.p.id})
	}
	oc := emit(evOrderCompleted, props, refs, users)
	oc.Count = int64(items)
	oc.Sum = total
	if pageView != nil {
		pageView("/checkout/success", "Thank you — Acme Store")
	}
	s.orders = append(s.orders, ord)
	if user != nil {
		user.orders = append(user.orders, ord)
	}

	// Order entity: owned by the buyer (and the recipient of a gift).
	data := map[string]any{
		"order_number": ord.number, "total": total, "currency": "USD", "items": items,
		"payment_method": payment, "shipping_method": shipping, "shipping_country": country,
		"placed_at": ord.placed.Format(time.RFC3339), "channel": string(platform),
	}
	if cp != nil {
		data["coupon"] = cp.code
		data["discount"] = discount
	}
	ent := models.Entity{ModelKey: mdOrder, EntityId: ord.id, Data: data, FirstSeen: ord.placed, LastSeen: ord.placed}
	// The order service syncs the coupon as a link: the coupon's
	// screen lists every order that used it.
	if cp != nil {
		ent.Refs = []models.ModelRef{{Model: mdCoupon, Id: cp.id}}
	}
	if user != nil {
		ent.Users = []models.OccurrenceUser{{Id: user.id, Role: roleBuyer}}
		if recipient != nil {
			ent.Users = append(ent.Users, models.OccurrenceUser{Id: recipient.id, Role: roleRecipient})
		}
	}
	entIdx := len(s.ds.Entities)
	s.ds.Entities = append(s.ds.Entities, ent)

	// Referral reward on a referred customer's first order.
	if user != nil && user.referredBy != nil && !user.rewarded {
		user.rewarded = true
		s.occ(r, evReferralReward, t.Add(time.Duration(between(r, 60, 600))*time.Second), appBackend, models.PlatformBackend,
			s.versionFor(r, models.PlatformBackend, day),
			[]models.OccurrenceUser{{Id: user.referredBy.id, Role: models.RoleActor}, {Id: user.id, Role: roleReferred}},
			ref(mdOrder, ord.id), map[string]any{"reward": 10, "currency": "USD", "order_id": ord.number})
	}

	// Lifecycle on the order service.
	buyer := []models.OccurrenceUser{}
	if user != nil {
		buyer = []models.OccurrenceUser{{Id: user.id, Role: roleBuyer}}
	}
	bref := ref(mdOrder, ord.id)
	shippedAt := t.Add(time.Duration(between(r, 8, 40)) * time.Hour)
	deliveredAt := shippedAt.Add(time.Duration(between(r, 24, 120)) * time.Hour)
	if shipping == "express" {
		deliveredAt = shippedAt.Add(time.Duration(between(r, 18, 48)) * time.Hour)
	}
	carrier := pick(r, carriers)
	if shipping != "pickup" {
		s.occ(r, evOrderShipped, shippedAt, appBackend, models.PlatformBackend, s.versionFor(r, models.PlatformBackend, shippedAt),
			buyer, bref, map[string]any{"order_id": ord.number, "carrier": carrier, "shipping_method": shipping})
	} else {
		deliveredAt = t.Add(time.Duration(between(r, 20, 72)) * time.Hour)
	}
	days := deliveredAt.Sub(*t).Hours() / 24
	s.occ(r, evOrderDelivered, deliveredAt, appBackend, models.PlatformBackend, s.versionFor(r, models.PlatformBackend, deliveredAt),
		buyer, bref, map[string]any{"order_id": ord.number, "shipping_method": shipping, "days_in_transit": math.Round(days*10) / 10})
	status := "placed"
	if shippedAt.Before(s.today.AddDate(0, 0, 1)) && shipping != "pickup" {
		status = "shipped"
	}
	if deliveredAt.Before(s.today.AddDate(0, 0, 1)) {
		status = "delivered"
	}
	if chance(r, 0.04) {
		refundAt := deliveredAt.Add(time.Duration(between(r, 24, 240)) * time.Hour)
		amount := total
		if chance(r, 0.4) && len(cart) > 1 {
			amount = money(cart[0].p.price * float64(cart[0].qty))
		}
		o := s.occ(r, evOrderRefunded, refundAt, appBackend, models.PlatformBackend, s.versionFor(r, models.PlatformBackend, refundAt),
			buyer, bref, map[string]any{"order_id": ord.number, "amount": amount, "reason": pick(r, refundReasons)})
		o.Sum = -amount
		if refundAt.Before(s.today.AddDate(0, 0, 1)) {
			status = "refunded"
			data["refunded"] = amount
		}
	}
	data["status"] = status
	s.ds.Entities[entIdx].Data = data
}

// ---- mobile sessions ----

// mobileSession plays one app visit: app open, maybe a push, browsing,
// and the same checkout as the web — without a device or session id (the
// apps report through the SDK, not the web tag), with the app version.
func (s *sim) mobileSession(day time.Time, r *rand.Rand, user *simUser, signup bool) {
	platform := user.mobile
	appId := appIOS
	if platform == models.PlatformAndroid {
		appId = appAndroid
	}
	version := s.versionFor(r, platform, day)
	t := clock(r, day)
	if signup {
		t = user.signedUp.Add(-time.Duration(between(r, 60, 300)) * time.Second)
	}
	emit := func(key string, props map[string]any, refs []models.ModelRef, users []models.OccurrenceUser) *models.Occurrence {
		if users == nil {
			users = actor(user)
		}
		return s.occ(r, key, t, appId, platform, version, users, refs, props)
	}
	step := func() { t = t.Add(time.Duration(between(r, 3, 40)) * time.Second) }

	source := pick(r, appOpenSources)
	emit(evAppOpened, map[string]any{"source": source, "os": string(platform)}, nil, nil)
	step()
	if source == "push" {
		camp := "weekly_deals"
		if active := s.activeCampaigns(day); len(active) > 0 {
			camp = active[r.IntN(len(active))].name
		}
		emit(evPushOpened, map[string]any{"campaign": camp}, nil, nil)
		step()
	}
	if signup {
		users := actor(user)
		if user.referredBy != nil {
			users = append(users, models.OccurrenceUser{Id: user.referredBy.id, Role: roleReferrer})
		}
		o := emit(models.BuiltinSignUp, map[string]any{"method": user.loginMethod}, nil, users)
		o.Id = "signup:" + user.id
		o.Timestamp = user.signedUp
		t = user.signedUp
		step()
	} else if chance(r, 0.3) {
		emit(models.BuiltinLogin, map[string]any{"method": user.loginMethod}, nil, nil)
		step()
	}
	var viewed []*product
	for i := 0; i < between(r, 1, 3); i++ {
		p := s.pickProduct(r)
		src := pick(r, viewSources)
		if source == "push" && i == 0 {
			src = "push"
		}
		s.viewProduct(r, emit, &t, p, src, nil, "")
		viewed = append(viewed, p)
	}
	if chance(r, 0.26) {
		p := viewed[len(viewed)-1]
		q := int(pick(r, []weighted{{"1", 75}, {"2", 20}, {"3", 5}})[0] - '0')
		props := productProps(p)
		props["quantity"] = q
		o := emit(evAddToCart, props, ref(mdProduct, p.id), nil)
		o.Count = int64(q)
		step()
		if chance(r, 0.6) {
			s.checkout(day, r, emit, nil, &t, []cartLine{{p, q}}, user, nil, platform, version, nil)
		}
	}
}

// ---- help desk ----

// ticket opens a support ticket for the customer, assigned to an agent,
// and resolves it later — two events, two roles each, one record.
func (s *sim) ticket(day time.Time, r *rand.Rand, user, agent *simUser) {
	opened := clock(r, day)
	category := pick(r, ticketCategories)
	channel := pick(r, ticketChannels)
	priority := pick(r, ticketPriorities)
	subjects := map[string][]string{
		"delivery":         {"Where is my order?", "Parcel marked delivered but not received", "Delivery address change"},
		"returns":          {"How do I return an item?", "Return label not received", "Exchange for a different size"},
		"payment":          {"Charged twice", "Refund not showing", "Coupon did not apply"},
		"product_question": {"Is this in stock again soon?", "Does it ship with a plug adapter?", "Material and care question"},
		"account":          {"Cannot sign in", "Update my email address", "Delete my account"},
	}
	subj := subjects[category][r.IntN(len(subjects[category]))]
	tk := &simTicket{id: "tk_" + factId("", opened.UnixNano(), user.id, agent.id, category, subj)[:10], user: user, agent: agent,
		opened: opened, category: category, channel: channel, priority: priority, subject: subj}
	var hours int
	switch priority {
	case "urgent":
		hours = between(r, 1, 8)
	case "high":
		hours = between(r, 2, 24)
	default:
		hours = between(r, 4, 72)
	}
	tk.resolved = opened.Add(time.Duration(hours)*time.Hour + time.Duration(r.IntN(3600))*time.Second)
	s.tickets = append(s.tickets, tk)

	tref := ref(mdTicket, tk.id)
	s.occ(r, evTicketOpened, opened, appDesk, models.PlatformOther, "",
		[]models.OccurrenceUser{{Id: user.id, Role: models.RoleActor}, {Id: agent.id, Role: roleAgent}},
		tref, map[string]any{"ticket_id": tk.id, "category": category, "channel": channel, "priority": priority})
	resolution := pick(r, ticketResolutions)
	o := s.occ(r, evTicketResolved, tk.resolved, appDesk, models.PlatformOther, "",
		[]models.OccurrenceUser{{Id: agent.id, Role: models.RoleActor}, {Id: user.id, Role: roleCustomer}},
		tref, map[string]any{"ticket_id": tk.id, "category": category, "resolution": resolution})
	o.Duration = tk.resolved.Sub(opened).Seconds()

	status := "open"
	if tk.resolved.Before(s.today.AddDate(0, 0, 1)) {
		status = "resolved"
	}
	// A delivery, returns or payment ticket names the customer's latest
	// order placed before it opened, as a link — chosen without a
	// random draw, so the day's sequence is unchanged.
	var orderLink []models.ModelRef
	if category == "delivery" || category == "returns" || category == "payment" {
		for i := len(user.orders) - 1; i >= 0; i-- {
			if user.orders[i].placed.Before(opened) {
				orderLink = []models.ModelRef{{Model: mdOrder, Id: user.orders[i].id}}
				break
			}
		}
	}
	s.ds.Entities = append(s.ds.Entities, models.Entity{
		ModelKey: mdTicket, EntityId: tk.id,
		Data: map[string]any{"subject": subj, "category": category, "channel": channel, "priority": priority,
			"status": status, "agent": agent.name},
		Users:     []models.OccurrenceUser{{Id: user.id, Role: roleCustomer}, {Id: agent.id, Role: roleAgent}},
		Refs:      orderLink,
		FirstSeen: opened, LastSeen: opened,
	})
}

// ---- wrap-up ----

// finish materializes what the simulation only counted: product and coupon
// records with their derived counters, every user's profile, and the
// failed queue items.
func (s *sim) finish() {
	created := s.today.AddDate(0, 0, -poolDays)
	synced := s.today.Add(-21 * time.Hour) // last catalog sync, yesterday
	if synced.After(s.today) {
		synced = s.today
	}
	for i := range products {
		p := &products[i]
		rating := p.rating
		if rs := s.productReviews[p.id]; len(rs) > 0 {
			sum := 0
			for _, v := range rs {
				sum += v
			}
			rating = math.Round((rating*4+float64(sum)/float64(len(rs)))/5*10) / 10
		}
		s.ds.Entities = append(s.ds.Entities, models.Entity{
			ModelKey: mdProduct, EntityId: p.id,
			Data: map[string]any{
				"name": p.name, "sku": p.sku, "category": p.category, "brand": p.brand,
				"price": p.price, "currency": "USD", "in_stock": i%9 != 4, "rating": rating,
				"views": s.productViews[p.id], "purchases": s.productPurchases[p.id],
			},
			FirstSeen: created.AddDate(0, 0, i%30), LastSeen: synced,
		})
	}
	for i, c := range coupons {
		s.ds.Entities = append(s.ds.Entities, models.Entity{
			ModelKey: mdCoupon, EntityId: c.id,
			Data: map[string]any{
				"code": c.code, "discount_pct": c.pct, "channel": c.channel,
				"valid_until": s.today.AddDate(0, 0, 30+i*7).Format("2006-01-02"),
				"uses":        s.couponUses[c.id],
			},
			FirstSeen: created.AddDate(0, 0, 10+i), LastSeen: created.AddDate(0, 0, 10+i),
		})
	}

	for _, u := range s.agents {
		s.ds.Users = append(s.ds.Users, models.User{
			Id: u.id, UserId: u.id, Name: u.name, Username: u.username, Email: u.email,
			Organization: u.org, Picture: u.picture, Gender: u.gender, BirthYear: u.birthYear,
			Custom:    map[string]any{"role": "support_agent", "team": "Customer Care"},
			FirstSeen: u.signedUp, LastSeen: u.signedUp,
		})
	}
	for _, u := range s.users {
		custom := map[string]any{
			"loyalty_tier":        u.tier,
			"marketing_opt_in":    u.optIn,
			"preferred_language":  u.language,
			"lifetime_orders":     u.preOrders + len(u.orders),
			"acquisition_channel": u.channel,
			"city":                u.city,
		}
		if u.mobile != "" {
			custom["app_platform"] = string(u.mobile)
		}
		s.ds.Users = append(s.ds.Users, models.User{
			Id: u.id, UserId: u.id, Name: u.name, Username: u.username, Email: u.email,
			Organization: u.org, Phone: u.phone, Picture: u.picture, Gender: u.gender, BirthYear: u.birthYear,
			Custom: custom, FirstSeen: u.signedUp, LastSeen: u.signedUp,
		})
	}

	// A few rejected items, so the failed-items table has rows: a mobile
	// build truncating payloads, and one malformed record from the order
	// service.
	y := s.today.AddDate(0, 0, -1)
	s.ds.Failed = []FailedItem{
		{AppId: appAndroid, Reason: "malformed JSON: unexpected end of JSON input",
			Sample: `{"event":"add_to_cart","properties":{"product_id":"prd_3003","price":`, ReceivedAt: y.Add(22*time.Hour + 40*time.Minute)},
		{AppId: appAndroid, Reason: "malformed JSON: unexpected end of JSON input",
			Sample: `{"event":"product_viewed","properties":{"product_id":"prd_1001","na`, ReceivedAt: y.Add(23*time.Hour + 5*time.Minute)},
		{AppId: appBackend, Reason: "malformed payload: missing required field",
			Sample: `{"items":[{"model":"order","data":{"status":"shipped"}}]}`, ReceivedAt: s.today.Add(2*time.Hour + 15*time.Minute)},
	}
}

func slug(v string) string {
	v = strings.ToLower(v)
	v = strings.NewReplacer(" & ", "-", " ", "-", "&", "and").Replace(v)
	return v
}
