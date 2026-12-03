package webstats

// The dimension names agg_dims buckets sessions under. Values are
// derived by the worker (User-Agent, geo headers, Accept-Language) or taken
// from the client context object (docs/ingest-api.md).
const (
	DimOs             = "os"
	DimOsVersion      = "os_version" // majored: "iOS 17.5"
	DimBrowser        = "browser"
	DimBrowserVersion = "browser_version" // majored: "Chrome 126"
	DimDeviceType     = "device_type"     // desktop | mobile | tablet | bot | other
	DimResolution     = "resolution"
	DimLanguage       = "language"
	DimCountry        = "country"
	DimCity           = "city"
	DimReferrer       = "referrer" // domain only
	DimUtmSource      = "utm_source"
	DimUtmMedium      = "utm_medium"
	DimUtmCampaign    = "utm_campaign"
)

// AggDim is a permanent per-dimension per-value per-day session counter
// (the agg_version pattern): incremented once per session, at session
// creation — dimensions measure audiences, not event volume.
//
// TODO: no cap bounds distinct values per dimension yet (city and
// resolution are the unbounded ones); joins agg_version's explosion TODO.
type AggDim struct {
	Id        string `bson:"_id"` // scoped AggDimId(…)
	ProjectId string `bson:"project_id,omitempty"`
	Dim       string `bson:"dim"`
	Value     string `bson:"value"`
	Day       string `bson:"day"`
	Sessions  int64  `bson:"sessions"`
}

// AggDimId builds the storage id of a dimension bucket.
func AggDimId(dim, value, day string) string {
	return dim + "|" + value + "|" + day
}
