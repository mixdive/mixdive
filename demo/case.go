package demo

import (
	"time"

	"github.com/mixdive/mixdive/models"
)

// The sample company: Acme Ecommerce Company, an online store with a web
// storefront, iOS and Android apps, an order service and a help desk,
// simulated day by day for the last six months (sim.go, catalog.go).
//
// What it exercises, on purpose — demo mode exists to show every screen
// full of data:
//
//   - Event analytics: the four built-ins (login, sign_up, page_view,
//     session_end) plus a full storefront vocabulary — product views,
//     searches, cart, checkout, orders, refunds, reviews, coupons,
//     newsletter, mobile app opens and push, support tickets, referral
//     rewards; two hidden junk keys (a typo and a test event); favorites;
//     flagged property breakdowns on most events; a property linked to a
//     data model; all three measures (count = units, sum = money incl.
//     negative refunds, duration = time on page / checkout / ticket
//     resolution); client app versions from the mobile apps and the order
//     service.
//   - User analytics: thousands of profiles with every predefined field,
//     drawn profile photos and custom data, multi-user roles —
//     buyer/recipient on gift orders, customer/agent on support tickets,
//     actor/referrer on referred sign-ups — so one user page separates what
//     they did from what was done to them; five support agents as staff
//     users.
//   - Data models: product, order, coupon and support_ticket, with merged
//     data, owners, counters moved by events, records linking records,
//     references from several apps.
//   - Web analytics: devices and sessions with technology, geography,
//     language, referrers and UTM campaigns on a schedule, page views with
//     titles, session-end beacons (some lost), new vs returning visitors,
//     anonymous browsing claimed by a later sign-in.
//   - Core: an organization with two projects (the store, and a wholesale
//     project created this week that has not chosen its modules or sent
//     anything yet), four members across the three roles, six apps across
//     all five platforms (one switched off), and a few requests that fail.

// Simulation window and volume knobs. historyDays is how far back raw
// occurrences exist (twice the retention window, so 90-day ranges have a
// full previous period to compare against); poolDays is how far back
// people and devices exist before any raw data — the permanent user and
// device pools a real installation would have accumulated.
const (
	historyDays = 180
	poolDays    = 540

	webSessionsPerDay    = 58.0
	mobileSessionsPerDay = 26.0
	ticketsPerDay        = 4.5
	signupsPerDay        = 5.0
)

// The seed every per-day generator derives from — the constant that makes
// the whole history deterministic.
const seed = 0x41434d45 // "ACME"

// The organization, its projects and the address its clients send to.
// Fixed ids, not models.NewId(): the dataset is generated again every UTC
// day, and everything it states must be the same each time.
const (
	companyName      = "Acme Ecommerce Company"
	orgId            = "0199a1de-0000-7000-8000-acme0000000a"
	storeProjectId   = "0199a1de-0000-7000-8000-acme00000001"
	storeProjectName = "Acme Store"
	// The wholesale project was created this week and nothing has been
	// sent to it yet: its first visit shows the welcome screen, then the
	// getting-started screens.
	wholesaleProjectId   = "0199a1de-0000-7000-8000-acme00000002"
	wholesaleProjectName = "Acme Wholesale"
	serverUrl            = "https://analytics.acme-ecommerce.example"
)

// organization is the company the server belongs to.
func organization(today time.Time) models.Organization {
	return models.Organization{Id: orgId, Name: companyName, CreatedAt: today.AddDate(0, 0, -poolDays)}
}

// projects are the organization's projects, the store first: every
// request the case sends goes to it.
func projects(today time.Time) []models.Project {
	return []models.Project{
		{Id: storeProjectId, OrgId: orgId, Name: storeProjectName, RetentionDays: models.DefaultRetentionDays,
			ModulesChosen: true, CreatedAt: today.AddDate(0, 0, -poolDays)},
		{Id: wholesaleProjectId, OrgId: orgId, Name: wholesaleProjectName, RetentionDays: models.DefaultRetentionDays,
			CreatedAt: today.AddDate(0, 0, -3)},
	}
}

// App ids and keys are constants: they are identities, not data, and a key
// must read the same on every load.
var apps = []models.App{
	{Id: "0191a1e0-0000-7000-8000-000000000001", Name: "Web Store", Platform: models.PlatformWeb, APIKey: "mx_3f9c2a71b4d8e6f0a1c2b3d4e5f6a7b8", Active: true},
	{Id: "0191a1e0-0000-7000-8000-000000000002", Name: "iOS App", Platform: models.PlatformIOS, APIKey: "mx_7a1b2c3d4e5f60718293a4b5c6d7e8f9", Active: true},
	{Id: "0191a1e0-0000-7000-8000-000000000003", Name: "Android App", Platform: models.PlatformAndroid, APIKey: "mx_c4d5e6f708192a3b4c5d6e7f8091a2b3", Active: true},
	{Id: "0191a1e0-0000-7000-8000-000000000004", Name: "Order Service", Platform: models.PlatformBackend, APIKey: "mx_9e8d7c6b5a4f30211f2e3d4c5b6a7980", Active: true},
	{Id: "0191a1e0-0000-7000-8000-000000000005", Name: "Help Desk", Platform: models.PlatformOther, APIKey: "mx_5b6a79806f5e4d3c2b1a09f8e7d6c5b4", Active: true},
	{Id: "0191a1e0-0000-7000-8000-000000000006", Name: "Legacy Web Store", Platform: models.PlatformWeb, APIKey: "mx_1029384756abcdef1029384756abcdef", Active: false},
}

const (
	appWeb     = "0191a1e0-0000-7000-8000-000000000001"
	appIOS     = "0191a1e0-0000-7000-8000-000000000002"
	appAndroid = "0191a1e0-0000-7000-8000-000000000003"
	appBackend = "0191a1e0-0000-7000-8000-000000000004"
	appDesk    = "0191a1e0-0000-7000-8000-000000000005"
)

// appsAt stamps the apps' creation dates relative to today and puts them
// in the store project.
func appsAt(today time.Time) []models.App {
	out := make([]models.App, len(apps))
	copy(out, apps)
	created := today.AddDate(0, 0, -poolDays)
	for i := range out {
		out[i].CreatedAt = created.AddDate(0, 0, i*9)
		out[i].ProjectId = storeProjectId
	}
	// The legacy storefront predates everything and was switched off when
	// the new one launched.
	out[5].CreatedAt = created.AddDate(0, 0, -60)
	return out
}

// Password is every sample account's password. The accounts are public by
// design: a demo's sign-in form opens filled in with DemoEmail and it.
const Password = "demo"

// DemoEmail is the demo account the sign-in form opens filled in with: the
// organization's owner, so every screen and setting is there to look at.
const DemoEmail = "demouser@acme-ecommerce.example"

// accounts are the organization's members, owner first.
func accounts(today time.Time) []Account {
	created := today.AddDate(0, 0, -poolDays)
	acct := func(id, name, email string, role models.Role, days int) Account {
		return Account{
			Account: models.Account{
				Id: id, Name: name, Email: email,
				Active: true, LastProjectId: storeProjectId, CreatedAt: created.AddDate(0, 0, days),
			},
			Role: role,
		}
	}
	return []Account{
		acct("0191a1e0-0000-7000-8000-00000000a001", "Demo User", DemoEmail, models.RoleOwner, 0),
		acct("0191a1e0-0000-7000-8000-00000000a002", "Priya Natarajan", "priya@acme-ecommerce.example", models.RoleAdmin, 3),
		acct("0191a1e0-0000-7000-8000-00000000a003", "Sam Okafor", "sam@acme-ecommerce.example", models.RoleMember, 40),
		acct("0191a1e0-0000-7000-8000-00000000a004", "Jordan Lee", "jordan@acme-ecommerce.example", models.RoleMember, 90),
	}
}

// Event keys.
const (
	evProductViewed  = "product_viewed"
	evSearch         = "search"
	evAddToCart      = "add_to_cart"
	evRemoveFromCart = "remove_from_cart"
	evWishlistAdded  = "wishlist_added"
	evCheckout       = "checkout_started"
	evCouponApplied  = "coupon_applied"
	evPaymentFailed  = "payment_failed"
	evOrderCompleted = "order_completed"
	evOrderShipped   = "order_shipped"
	evOrderDelivered = "order_delivered"
	evOrderRefunded  = "order_refunded"
	evReview         = "review_submitted"
	evNewsletter     = "newsletter_subscribed"
	evAppOpened      = "app_opened"
	evPushOpened     = "push_opened"
	evTicketOpened   = "support_ticket_opened"
	evTicketResolved = "support_ticket_resolved"
	evReferralReward = "referral_reward_earned"
	evTypo           = "prodcut_viewed"
	evTest           = "test_event"
)

// Model keys.
const (
	mdProduct = "product"
	mdOrder   = "order"
	mdCoupon  = "coupon"
	mdTicket  = "support_ticket"
)

// Roles beyond the default actor.
const (
	roleBuyer     = "buyer"
	roleRecipient = "recipient"
	roleAgent     = "agent"
	roleCustomer  = "customer"
	roleReferrer  = "referrer"
	roleReferred  = "referred"
)

// eventDefs are the registered events with their console settings: what an
// admin would have named and described, which junk keys they hid, which
// reports they pinned, which properties they flagged for breakdowns and
// which they linked to a data model.
func eventDefs() []EventDef {
	def := func(key, name, desc string, report ...string) EventDef {
		return EventDef{Event: models.Event{Key: key, DisplayName: name, Description: desc}, ReportProperties: report}
	}
	builtin := func(b models.BuiltinEvent, report ...string) EventDef {
		return EventDef{Event: models.Event{Key: b.Key, DisplayName: b.DisplayName, Description: b.Description, Hidden: b.Hidden, Builtin: true}, ReportProperties: report}
	}
	fav := func(d EventDef) EventDef { d.Favorite = true; return d }
	// link marks a property the admin linked to a data model.
	link := func(d EventDef, prop, model string) EventDef {
		d.PropertyLinks = map[string]string{prop: model}
		return d
	}
	hidden := func(d EventDef) EventDef { d.Hidden = true; return d }
	return []EventDef{
		builtin(models.BuiltinEventLogin, "method"),
		fav(builtin(models.BuiltinEventSignUp, "method")),
		builtin(models.BuiltinEventPageView),
		builtin(models.BuiltinEventSessionEnd),
		def(evProductViewed, "Product viewed", "A product detail page or screen was opened. Duration is the time spent on it; source says where the visitor came from.", "category", "source"),
		def(evSearch, "Search", "A storefront search was submitted; results is how many products matched.", "results"),
		fav(def(evAddToCart, "Add to cart", "A product was added to the cart. Count carries the quantity, so totals read in units.", "category")),
		def(evRemoveFromCart, "Remove from cart", "A cart line was removed before checkout.", "category"),
		def(evWishlistAdded, "Wishlist add", "A product was saved to the wishlist.", "category"),
		def(evCheckout, "Checkout started", "The checkout flow was opened. Sum carries the cart value, duration the time spent in checkout.", "items"),
		def(evCouponApplied, "Coupon applied", "A promotion code was accepted at checkout.", "code"),
		def(evPaymentFailed, "Payment failed", "The payment provider declined the payment; reason is the provider's code.", "reason", "payment_method"),
		fav(def(evOrderCompleted, "Order completed", "An order was placed and paid. Sum is the order total (revenue), count the number of units. Relates the buyer — and the recipient on gift orders.", "payment_method", "shipping_country", "shipping_method")),
		def(evOrderShipped, "Order shipped", "The warehouse handed the parcel to the carrier (order service).", "carrier"),
		def(evOrderDelivered, "Order delivered", "The carrier confirmed delivery (order service).", "shipping_method"),
		def(evOrderRefunded, "Order refunded", "A refund was issued. Sum is negative — it subtracts from revenue.", "reason"),
		link(def(evReview, "Review submitted", "A verified buyer reviewed a product. The review widget sends the product as a plain product_id property, linked to Products in the event's settings.", "rating"), "product_id", mdProduct),
		def(evNewsletter, "Newsletter subscribed", "An email address joined the newsletter.", "source"),
		def(evAppOpened, "App opened", "The mobile app was brought to the foreground.", "source"),
		def(evPushOpened, "Push opened", "A push notification was tapped.", "campaign"),
		def(evTicketOpened, "Support ticket opened", "A customer opened a ticket; the assigned agent is related with the agent role.", "category", "channel", "priority"),
		def(evTicketResolved, "Support ticket resolved", "An agent closed a ticket; duration is the time to resolution. The customer is related with the customer role.", "resolution", "category"),
		def(evReferralReward, "Referral reward earned", "A referrer earned credit because someone they invited placed a first order.", "reward"),
		hidden(def(evTypo, "prodcut_viewed", "Typo from an early storefront build — hidden, the fixed key is product_viewed.")),
		hidden(def(evTest, "test_event", "Sent by developers while wiring the SDK — hidden.")),
	}
}

// modelDefs are the registered data models with their console settings.
func modelDefs(today time.Time) []models.EntityModel {
	created := today.AddDate(0, 0, -poolDays)
	m := func(key, name, desc string) models.EntityModel {
		return models.EntityModel{Key: key, DisplayName: name, Description: desc, FirstSeen: created, LastSeen: created}
	}
	return []models.EntityModel{
		m(mdProduct, "Products", "Catalog items. Data comes from the product service; counters move with storefront events (views, cart adds, orders, reviews)."),
		m(mdOrder, "Orders", "One record per order, owned by the buyer. Status follows the order service's lifecycle events."),
		m(mdCoupon, "Coupons", "Promotion codes and how often each was applied."),
		m(mdTicket, "Support tickets", "Help desk tickets, related to the customer who opened them and the agent who handled them."),
	}
}
