package feedback

import (
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/module"
	"github.com/mixdive/mixdive/store"
)

// settingsSaveRequest changes what it names; a field left out keeps its
// value. NewSecret replaces the signing secret with a fresh one.
type settingsSaveRequest struct {
	On          *bool   `json:"on"`
	Public      *bool   `json:"public"`
	Slug        *string `json:"slug"`
	Domain      *string `json:"domain"`
	Title       *string `json:"title"`
	Intro       *string `json:"intro"`
	Logo        *string `json:"logo"`
	SignInURL   *string `json:"sign_in_url"`
	SignInLabel *string `json:"sign_in_label"`
	Secret      *string `json:"secret"`
	NewSecret   bool    `json:"new_secret"`
}

// SettingsSave changes the project's portal settings. The portal opens
// only with an address and a connected sign-in, so a save that would leave
// it open without them is refused; an address or a domain another project
// uses is a 409. A domain can never be the server's own host, nor the one
// the console is being used on, which would take the console off it.
func SettingsSave(s *store.Store, names *domains) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req settingsSaveRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
			return
		}
		ctx := c.Request.Context()
		sc := handlers.ProjectScope(c)
		st, err := loadSettings(ctx, s, sc)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		serverUrl := ""
		if cfg, err := s.GetConfiguration(ctx); err == nil {
			serverUrl = cfg.ServerUrl
		}
		domainChanged := false
		bad := func(msg string) { c.JSON(http.StatusBadRequest, gin.H{"error": msg}) }
		if req.On != nil {
			st.On = *req.On
		}
		if req.Public != nil {
			st.Public = *req.Public
		}
		if req.Slug != nil {
			slug := strings.ToLower(strings.TrimSpace(*req.Slug))
			if slug != "" && !slugPattern.MatchString(slug) {
				bad("The address takes 2 to 40 lowercase letters, digits and dashes, starting and ending with a letter or a digit.")
				return
			}
			st.Slug = slug
		}
		if req.Domain != nil {
			domain, ok := normalizeDomain(*req.Domain)
			switch {
			case !ok:
				bad("Write the domain as a host name, like feedback.example.com.")
				return
			case domain != "" && (domain == hostOf(serverUrl) || domain == module.HostName(c.Request.Host)):
				bad("That is this server's own address. The portal takes a name of its own, like feedback.example.com.")
				return
			}
			if domain != st.Domain {
				st.Domain, st.DomainSeenAt, domainChanged = domain, nil, true
			}
		}
		text := func(v *string, max int, name string, dst *string) bool {
			if v == nil {
				return true
			}
			t := strings.TrimSpace(*v)
			if len([]rune(t)) > max {
				bad(name + " is too long.")
				return false
			}
			*dst = t
			return true
		}
		if !text(req.Title, maxSettingTextLen, "The title", &st.Title) ||
			!text(req.Intro, maxIntroLen, "The introduction", &st.Intro) ||
			!text(req.SignInLabel, maxSettingTextLen, "The button text", &st.SignInLabel) {
			return
		}
		if req.Logo != nil {
			logo := strings.TrimSpace(*req.Logo)
			if logo != "" && models.PictureURL(logo) == "" {
				bad("The logo needs a full http or https address.")
				return
			}
			st.Logo = logo
		}
		if req.SignInURL != nil {
			u, ok := webURL(*req.SignInURL)
			if !ok {
				bad("The sign-in page needs a full http or https address.")
				return
			}
			st.SignInURL = u
		}
		if req.Secret != nil {
			sec := strings.TrimSpace(*req.Secret)
			if sec != "" && len(sec) < minSecretLen {
				bad("The secret takes at least 16 characters.")
				return
			}
			st.Secret = sec
		}
		if req.NewSecret {
			st.Secret = newSecret()
		}
		if st.On && (st.Slug == "" || !st.signInReady()) {
			bad("The portal opens once it has an address, your app's sign-in page and a secret.")
			return
		}
		set := bson.M{
			"on": st.On, "public": st.Public, "title": st.Title, "intro": st.Intro, "logo": st.Logo,
			"sign_in_url": st.SignInURL, "sign_in_label": st.SignInLabel, "secret": st.Secret,
			"updated_at": time.Now().UTC(),
		}
		unset := bson.M{}
		if st.Slug == "" {
			unset["slug"] = ""
		} else {
			set["slug"] = st.Slug
		}
		if st.Domain == "" {
			unset["domain"] = ""
		} else {
			set["domain"] = st.Domain
		}
		if domainChanged {
			unset["domain_seen_at"] = ""
		}
		update := bson.M{"$set": set}
		if len(unset) > 0 {
			update["$unset"] = unset
		}
		_, err = s.Data(sc).C(colSettings).UpdateOne(ctx, bson.M{"_id": sc.ProjectId}, update, options.Update().SetUpsert(true))
		if mongo.IsDuplicateKeyError(err) {
			msg := "Another project's portal already uses this address."
			if strings.Contains(err.Error(), "domain_1") {
				msg = "Another project's portal already uses this domain."
			}
			c.JSON(http.StatusConflict, gin.H{"error": msg})
			return
		}
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		if domainChanged && names != nil {
			names.forget()
		}
		c.JSON(http.StatusOK, settingsJSON(st, serverUrl, handlers.CurrentProject(c).Name))
	}
}
