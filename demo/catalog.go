package demo

// Static tables of the Acme Ecommerce Company case: the product catalog,
// coupons, campaigns, pages, acquisition channels, technology and geography
// distributions, and the name pools the simulation draws people from.
// Everything here is fictional; emails use reserved example domains and
// phone numbers reserved fictional ranges.

// product is one catalog item. weight is its browsing popularity.
type product struct {
	id, sku, name, slug, category, brand string
	price                                float64
	weight                               float64
	rating                               float64
}

var categories = []string{
	"Electronics", "Home & Kitchen", "Fashion", "Beauty", "Sports & Outdoors", "Toys & Games", "Books", "Grocery",
}

var products = []product{
	{"prd_1001", "ACM-EL-1001", "Aurora Wireless Headphones", "aurora-wireless-headphones", "Electronics", "Aurora", 149.00, 9, 4.6},
	{"prd_1002", "ACM-EL-1002", "Pulse Smartwatch S3", "pulse-smartwatch-s3", "Electronics", "Pulse", 229.00, 7, 4.4},
	{"prd_1003", "ACM-EL-1003", "Nimbus Bluetooth Speaker", "nimbus-bluetooth-speaker", "Electronics", "Nimbus", 79.90, 8, 4.5},
	{"prd_1004", "ACM-EL-1004", "Volt 65W USB-C Charger", "volt-65w-usb-c-charger", "Electronics", "Volt", 39.00, 10, 4.7},
	{"prd_1005", "ACM-EL-1005", "Orbit 4K Action Camera", "orbit-4k-action-camera", "Electronics", "Orbit", 299.00, 4, 4.3},
	{"prd_1006", "ACM-EL-1006", "Clarity Noise-Cancelling Earbuds", "clarity-earbuds", "Electronics", "Aurora", 119.00, 8, 4.5},
	{"prd_1007", "ACM-EL-1007", "Halo Smart Bulb (4-pack)", "halo-smart-bulb-4-pack", "Electronics", "Halo", 44.99, 6, 4.2},
	{"prd_1008", "ACM-EL-1008", "Keystone Mechanical Keyboard", "keystone-mechanical-keyboard", "Electronics", "Keystone", 129.00, 5, 4.6},
	{"prd_2001", "ACM-HK-2001", "Ember Cast-Iron Skillet 12\"", "ember-cast-iron-skillet", "Home & Kitchen", "Ember", 59.00, 8, 4.8},
	{"prd_2002", "ACM-HK-2002", "Brewly Pour-Over Coffee Set", "brewly-pour-over-set", "Home & Kitchen", "Brewly", 42.50, 9, 4.6},
	{"prd_2003", "ACM-HK-2003", "Nordic Linen Bedding Set", "nordic-linen-bedding", "Home & Kitchen", "Nordic Home", 189.00, 5, 4.5},
	{"prd_2004", "ACM-HK-2004", "Zen Aroma Diffuser", "zen-aroma-diffuser", "Home & Kitchen", "Zen", 34.00, 7, 4.3},
	{"prd_2005", "ACM-HK-2005", "Tidy Bamboo Drawer Organizers", "tidy-bamboo-organizers", "Home & Kitchen", "Tidy", 24.90, 6, 4.4},
	{"prd_2006", "ACM-HK-2006", "Glow Bedside Lamp", "glow-bedside-lamp", "Home & Kitchen", "Halo", 49.00, 6, 4.4},
	{"prd_2007", "ACM-HK-2007", "Chef's Knife 8\" Damascus", "chefs-knife-damascus", "Home & Kitchen", "Ember", 89.00, 5, 4.7},
	{"prd_2008", "ACM-HK-2008", "AirPure Compact Purifier", "airpure-compact-purifier", "Home & Kitchen", "AirPure", 139.00, 4, 4.2},
	{"prd_3001", "ACM-FA-3001", "Everyday Merino Crewneck", "everyday-merino-crewneck", "Fashion", "Meridian", 95.00, 7, 4.5},
	{"prd_3002", "ACM-FA-3002", "Coastal Linen Shirt", "coastal-linen-shirt", "Fashion", "Meridian", 68.00, 8, 4.4},
	{"prd_3003", "ACM-FA-3003", "Stride Running Sneakers", "stride-running-sneakers", "Fashion", "Stride", 129.00, 9, 4.6},
	{"prd_3004", "ACM-FA-3004", "Commuter Backpack 22L", "commuter-backpack-22l", "Fashion", "Terra", 84.00, 7, 4.5},
	{"prd_3005", "ACM-FA-3005", "Slim Leather Wallet", "slim-leather-wallet", "Fashion", "Terra", 39.00, 8, 4.7},
	{"prd_3006", "ACM-FA-3006", "Rainshell Packable Jacket", "rainshell-packable-jacket", "Fashion", "Summit", 110.00, 6, 4.3},
	{"prd_3007", "ACM-FA-3007", "Classic Denim Jacket", "classic-denim-jacket", "Fashion", "Meridian", 99.00, 6, 4.4},
	{"prd_3008", "ACM-FA-3008", "Polarized Aviator Sunglasses", "polarized-aviator-sunglasses", "Fashion", "Lumen", 75.00, 6, 4.2},
	{"prd_4001", "ACM-BE-4001", "Dew Vitamin C Serum", "dew-vitamin-c-serum", "Beauty", "Dew", 32.00, 9, 4.6},
	{"prd_4002", "ACM-BE-4002", "Velvet Matte Lipstick", "velvet-matte-lipstick", "Beauty", "Velvet", 19.00, 8, 4.4},
	{"prd_4003", "ACM-BE-4003", "Sol SPF 50 Daily Sunscreen", "sol-spf50-sunscreen", "Beauty", "Sol", 24.00, 8, 4.7},
	{"prd_4004", "ACM-BE-4004", "Rooted Argan Hair Oil", "rooted-argan-hair-oil", "Beauty", "Rooted", 27.50, 6, 4.5},
	{"prd_4005", "ACM-BE-4005", "Calm Night Repair Cream", "calm-night-repair-cream", "Beauty", "Dew", 45.00, 6, 4.5},
	{"prd_4006", "ACM-BE-4006", "Cedar & Sage Eau de Parfum", "cedar-sage-parfum", "Beauty", "Atelier", 88.00, 5, 4.6},
	{"prd_5001", "ACM-SP-5001", "Trail Yoga Mat 6mm", "trail-yoga-mat", "Sports & Outdoors", "Trail", 48.00, 7, 4.6},
	{"prd_5002", "ACM-SP-5002", "Summit Insulated Bottle 1L", "summit-insulated-bottle", "Sports & Outdoors", "Summit", 34.00, 9, 4.8},
	{"prd_5003", "ACM-SP-5003", "Peak Adjustable Dumbbells", "peak-adjustable-dumbbells", "Sports & Outdoors", "Peak", 249.00, 4, 4.5},
	{"prd_5004", "ACM-SP-5004", "Ridge 2-Person Tent", "ridge-2-person-tent", "Sports & Outdoors", "Summit", 199.00, 4, 4.4},
	{"prd_5005", "ACM-SP-5005", "Resistance Band Set", "resistance-band-set", "Sports & Outdoors", "Peak", 22.00, 7, 4.3},
	{"prd_5006", "ACM-SP-5006", "Glide Skateboard Complete", "glide-skateboard-complete", "Sports & Outdoors", "Glide", 89.00, 4, 4.2},
	{"prd_6001", "ACM-TG-6001", "Cosmos Building Blocks 500", "cosmos-building-blocks", "Toys & Games", "Cosmos", 54.00, 7, 4.7},
	{"prd_6002", "ACM-TG-6002", "Puzzle Quest 1000-piece", "puzzle-quest-1000", "Toys & Games", "Quest", 21.00, 6, 4.5},
	{"prd_6003", "ACM-TG-6003", "Robo Coding Kit", "robo-coding-kit", "Toys & Games", "Cosmos", 79.00, 5, 4.4},
	{"prd_6004", "ACM-TG-6004", "Plush Otter Companion", "plush-otter-companion", "Toys & Games", "Snug", 24.00, 6, 4.8},
	{"prd_6005", "ACM-TG-6005", "Family Strategy Board Game", "family-strategy-board-game", "Toys & Games", "Quest", 39.00, 5, 4.6},
	{"prd_7001", "ACM-BK-7001", "The Quiet Harbor (Novel)", "the-quiet-harbor", "Books", "Harbor Press", 16.00, 6, 4.5},
	{"prd_7002", "ACM-BK-7002", "Atlas of Everyday Cooking", "atlas-of-everyday-cooking", "Books", "Harbor Press", 34.00, 5, 4.7},
	{"prd_7003", "ACM-BK-7003", "Deep Work Notebook Set", "deep-work-notebook-set", "Books", "Margin", 18.00, 6, 4.4},
	{"prd_7004", "ACM-BK-7004", "Learning Go, 3rd Edition", "learning-go-3rd", "Books", "Margin", 44.00, 4, 4.8},
	{"prd_8001", "ACM-GR-8001", "Single-Origin Coffee Beans 1kg", "single-origin-coffee-1kg", "Grocery", "Brewly", 28.00, 10, 4.7},
	{"prd_8002", "ACM-GR-8002", "Organic Green Tea (100 bags)", "organic-green-tea-100", "Grocery", "Leaf", 14.50, 7, 4.5},
	{"prd_8003", "ACM-GR-8003", "Dark Chocolate 85% (6-pack)", "dark-chocolate-85-6pack", "Grocery", "Cacao", 19.00, 8, 4.6},
	{"prd_8004", "ACM-GR-8004", "Extra Virgin Olive Oil 750ml", "extra-virgin-olive-oil", "Grocery", "Oliva", 22.00, 7, 4.7},
	{"prd_8005", "ACM-GR-8005", "Protein Granola 900g", "protein-granola-900g", "Grocery", "Peak", 12.90, 7, 4.3},
	{"prd_8006", "ACM-GR-8006", "Wildflower Honey 500g", "wildflower-honey-500g", "Grocery", "Meadow", 15.00, 6, 4.6},
}

// coupon is one promotion code.
type coupon struct {
	id, code string
	pct      int
	channel  string
}

var coupons = []coupon{
	{"cpn_welcome10", "WELCOME10", 10, "onboarding"},
	{"cpn_summer25", "SUMMER25", 25, "campaign"},
	{"cpn_school15", "SCHOOL15", 15, "campaign"},
	{"cpn_flash20", "FLASH20", 20, "campaign"},
	{"cpn_vip15", "VIP15", 15, "loyalty"},
	{"cpn_newsletter5", "NEWS5", 5, "newsletter"},
	{"cpn_app10", "APP10", 10, "mobile"},
	{"cpn_referral10", "FRIEND10", 10, "referral"},
}

// campaign is a marketing push active over a window of days-ago (from..to,
// inclusive, to ≤ from), lifting traffic and tagging sessions.
type campaign struct {
	name        string
	from, to    int // days ago
	lift        float64
	source      string
	medium      string
	fridaysOnly bool
	couponCode  string
}

var campaigns = []campaign{
	{name: "summer_sale", from: 64, to: 48, lift: 1.55, source: "newsletter", medium: "email", couponCode: "SUMMER25"},
	{name: "back_to_school", from: 34, to: 21, lift: 1.3, source: "instagram", medium: "paid_social", couponCode: "SCHOOL15"},
	{name: "flash_friday", from: 28, to: 0, lift: 1.35, source: "facebook", medium: "paid_social", fridaysOnly: true, couponCode: "FLASH20"},
	{name: "new_arrivals", from: 12, to: 0, lift: 1.15, source: "google", medium: "cpc"},
	{name: "weekly_deals", from: 180, to: 0, lift: 1.0, source: "newsletter", medium: "email", couponCode: "NEWS5"},
}

// weighted is one weighted choice.
type weighted struct {
	v string
	w float64
}

// Organic referrer domains (empty = direct).
var referrers = []weighted{
	{"", 40}, {"google.com", 24}, {"instagram.com", 8}, {"facebook.com", 6}, {"tiktok.com", 5},
	{"pinterest.com", 3}, {"bing.com", 3}, {"youtube.com", 3}, {"reddit.com", 2},
	{"duckduckgo.com", 2}, {"t.co", 2}, {"news.ycombinator.com", 1}, {"producthunt.com", 1},
}

// osChoice is one operating system with its versions, browsers and device
// types.
type osChoice struct {
	name     string
	w        float64
	versions []weighted
	browsers []weighted
	// browserVersions maps a browser to its majored versions.
	device      []weighted // desktop | mobile | tablet
	resolutions []weighted
}

var browserVersions = map[string][]weighted{
	"Chrome":           {{"128", 45}, {"127", 35}, {"126", 15}, {"125", 5}},
	"Safari":           {{"17", 60}, {"18", 30}, {"16", 10}},
	"Firefox":          {{"129", 50}, {"128", 35}, {"127", 15}},
	"Edge":             {{"128", 50}, {"127", 40}, {"126", 10}},
	"Samsung Internet": {{"26", 60}, {"25", 40}},
}

var osTable = []osChoice{
	{name: "Windows", w: 33,
		versions:    []weighted{{"11", 62}, {"10", 38}},
		browsers:    []weighted{{"Chrome", 68}, {"Edge", 24}, {"Firefox", 8}},
		device:      []weighted{{"desktop", 100}},
		resolutions: []weighted{{"1920x1080", 55}, {"2560x1440", 20}, {"1536x864", 15}, {"1366x768", 10}}},
	{name: "macOS", w: 17,
		versions:    []weighted{{"14.6", 50}, {"15.0", 35}, {"13.6", 15}},
		browsers:    []weighted{{"Safari", 52}, {"Chrome", 40}, {"Firefox", 8}},
		device:      []weighted{{"desktop", 100}},
		resolutions: []weighted{{"1440x900", 40}, {"1728x1117", 30}, {"2560x1440", 20}, {"1920x1080", 10}}},
	{name: "iOS", w: 27,
		versions:    []weighted{{"17.6", 45}, {"18.0", 35}, {"17.5", 15}, {"16.7", 5}},
		browsers:    []weighted{{"Safari", 86}, {"Chrome", 14}},
		device:      []weighted{{"mobile", 88}, {"tablet", 12}},
		resolutions: []weighted{{"390x844", 40}, {"393x852", 30}, {"430x932", 15}, {"820x1180", 10}, {"375x667", 5}}},
	{name: "Android", w: 20,
		versions:    []weighted{{"14", 55}, {"15", 25}, {"13", 20}},
		browsers:    []weighted{{"Chrome", 80}, {"Samsung Internet", 16}, {"Firefox", 4}},
		device:      []weighted{{"mobile", 94}, {"tablet", 6}},
		resolutions: []weighted{{"412x915", 45}, {"360x800", 30}, {"384x854", 15}, {"800x1280", 10}}},
	{name: "Linux", w: 3,
		versions:    nil,
		browsers:    []weighted{{"Firefox", 55}, {"Chrome", 45}},
		device:      []weighted{{"desktop", 100}},
		resolutions: []weighted{{"1920x1080", 70}, {"2560x1440", 30}}},
}

// region is one country with its cities, language and phone prefix.
type region struct {
	country  string
	w        float64
	cities   []weighted
	language []weighted
	phone    string // fictional prefix
}

var regions = []region{
	{"US", 36, []weighted{{"New York", 30}, {"Los Angeles", 22}, {"Chicago", 15}, {"Austin", 12}, {"Seattle", 11}, {"Miami", 10}}, []weighted{{"en-US", 92}, {"es-US", 8}}, "+1 555 01"},
	{"GB", 14, []weighted{{"London", 55}, {"Manchester", 20}, {"Birmingham", 13}, {"Edinburgh", 12}}, []weighted{{"en-GB", 100}}, "+44 7700 900"},
	{"DE", 11, []weighted{{"Berlin", 40}, {"Munich", 30}, {"Hamburg", 18}, {"Cologne", 12}}, []weighted{{"de-DE", 90}, {"en-US", 10}}, "+49 30 555 0"},
	{"TR", 9, []weighted{{"Istanbul", 60}, {"Ankara", 22}, {"Izmir", 18}}, []weighted{{"tr-TR", 94}, {"en-US", 6}}, "+90 555 000 0"},
	{"FR", 7, []weighted{{"Paris", 60}, {"Lyon", 22}, {"Marseille", 18}}, []weighted{{"fr-FR", 100}}, "+33 6 55 55 0"},
	{"NL", 5, []weighted{{"Amsterdam", 55}, {"Rotterdam", 25}, {"Utrecht", 20}}, []weighted{{"nl-NL", 70}, {"en-US", 30}}, "+31 6 5555 0"},
	{"ES", 5, []weighted{{"Madrid", 50}, {"Barcelona", 40}, {"Valencia", 10}}, []weighted{{"es-ES", 100}}, "+34 655 55 0"},
	{"CA", 5, []weighted{{"Toronto", 50}, {"Vancouver", 30}, {"Montreal", 20}}, []weighted{{"en-CA", 75}, {"fr-CA", 25}}, "+1 555 02"},
	{"AU", 4, []weighted{{"Sydney", 50}, {"Melbourne", 40}, {"Brisbane", 10}}, []weighted{{"en-AU", 100}}, "+61 4 5555 0"},
	{"IT", 2, []weighted{{"Milan", 55}, {"Rome", 45}}, []weighted{{"it-IT", 100}}, "+39 3 5555 0"},
	{"SE", 2, []weighted{{"Stockholm", 70}, {"Gothenburg", 30}}, []weighted{{"sv-SE", 80}, {"en-US", 20}}, "+46 70 555 0"},
}

var femaleNames = []string{
	"Emma", "Olivia", "Ava", "Sophia", "Isabella", "Mia", "Charlotte", "Amelia", "Harper", "Evelyn",
	"Lena", "Hannah", "Greta", "Klara", "Elif", "Zeynep", "Ayşe", "Defne", "Chloé", "Camille",
	"Lucía", "Sofía", "Sanne", "Fleur", "Giulia", "Freya", "Priya", "Aisha", "Mei", "Yara",
}

var maleNames = []string{
	"Liam", "Noah", "Elijah", "Lucas", "Mason", "Ethan", "Logan", "James", "Benjamin", "Jacob",
	"Jonas", "Finn", "Felix", "Paul", "Mehmet", "Emre", "Can", "Kerem", "Louis", "Hugo",
	"Mateo", "Diego", "Daan", "Bram", "Marco", "Oscar", "Arjun", "Omar", "Kenji", "Tomás",
}

var lastNames = []string{
	"Johnson", "Williams", "Brown", "Miller", "Davis", "Garcia", "Wilson", "Anderson", "Taylor", "Thomas",
	"Moore", "Martin", "Clark", "Lewis", "Walker", "Hall", "Young", "King", "Wright", "Scott",
	"Schmidt", "Müller", "Weber", "Fischer", "Wagner", "Becker", "Hoffmann", "Koch", "Yılmaz", "Kaya",
	"Demir", "Şahin", "Çelik", "Arslan", "Dubois", "Bernard", "Petit", "Moreau", "Laurent", "García",
	"Rodríguez", "Fernández", "López", "de Vries", "Jansen", "Bakker", "Visser", "Rossi", "Ricci", "Conti",
	"Lindqvist", "Berg", "Patel", "Sharma", "Khan", "Hassan", "Chen", "Nakamura", "Haddad", "Silva",
}

var emailDomains = []weighted{{"example.com", 55}, {"example.org", 20}, {"example.net", 15}, {"mail.example", 10}}

var loginMethods = []weighted{{"email", 55}, {"google", 30}, {"apple", 10}, {"facebook", 5}}

var searchQueries = []weighted{
	{"headphones", 10}, {"running shoes", 8}, {"coffee", 9}, {"gift", 6}, {"skillet", 4}, {"sunscreen", 5},
	{"smartwatch", 6}, {"backpack", 5}, {"yoga mat", 4}, {"lego", 3}, {"olive oil", 3}, {"jacket", 5},
	{"serum", 4}, {"speaker", 5}, {"tent", 2}, {"keyboard", 4}, {"lamp", 3}, {"chocolate", 3},
	{"birthday present", 3}, {"summer sale", 4},
}

var paymentMethods = []weighted{{"card", 62}, {"paypal", 18}, {"apple_pay", 12}, {"google_pay", 5}, {"bank_transfer", 3}}

var shippingMethods = []weighted{{"standard", 64}, {"express", 28}, {"pickup", 8}}

var carriers = []weighted{{"UPS", 40}, {"DHL", 30}, {"FedEx", 20}, {"USPS", 10}}

var failureReasons = []weighted{{"insufficient_funds", 40}, {"card_declined", 30}, {"3ds_failed", 18}, {"expired_card", 12}}

var refundReasons = []weighted{{"damaged", 35}, {"not_as_described", 25}, {"changed_mind", 25}, {"late_delivery", 15}}

var ticketCategories = []weighted{{"delivery", 35}, {"returns", 25}, {"payment", 15}, {"product_question", 15}, {"account", 10}}

var ticketChannels = []weighted{{"email", 45}, {"chat", 40}, {"phone", 15}}

var ticketPriorities = []weighted{{"normal", 70}, {"high", 22}, {"urgent", 8}}

var ticketResolutions = []weighted{{"resolved", 60}, {"refunded", 15}, {"replaced", 15}, {"no_action", 10}}

var newsletterSources = []weighted{{"footer", 45}, {"checkout", 35}, {"popup", 20}}

var viewSources = []weighted{{"category", 35}, {"search", 25}, {"home", 20}, {"recommendation", 12}, {"push", 8}}

var appOpenSources = []weighted{{"icon", 70}, {"push", 22}, {"deeplink", 8}}

var loyaltyTiers = []weighted{{"bronze", 55}, {"silver", 30}, {"gold", 15}}

var organizations = []string{
	"Northwind Traders", "Contoso Ltd", "Fabrikam Inc", "Globex Corporation", "Initech", "Umbrella Retail",
	"Wayne Enterprises", "Stark Industries", "Bluth Company", "Vandelay Industries",
}

var iosVersions = []weighted{{"3.5.0", 60}, {"3.4.2", 30}, {"3.6.0", 10}}
var androidVersions = []weighted{{"3.5.1", 55}, {"3.4.9", 30}, {"3.6.0", 15}}
var backendVersions = []weighted{{"2026.09.1", 70}, {"2026.08.2", 30}}

// hourWeights is the time-of-day distribution of activity (UTC hours).
var hourWeights = []float64{2, 1, 1, 1, 1, 2, 3, 5, 7, 8, 9, 10, 10, 10, 10, 10, 11, 12, 12, 11, 10, 8, 6, 4}

// weekdayFactor lifts or damps daily traffic per weekday (Sunday = 0).
var weekdayFactor = []float64{1.08, 1.02, 0.98, 0.96, 0.97, 1.05, 1.12}
