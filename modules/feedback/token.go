package feedback

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"time"

	"github.com/mixdive/mixdive/models"
)

// The portal's sign-in. The portal sends a person to the company's
// sign-in page with callback_url=<the page they were on>; the company's
// app signs them in as it always does, then sends them back to that
// address with auth.custom=<token> added: a JSON Web Token signed with the
// portal's secret (HS256), naming the person:
//
//	userId (or sub)       required: the user id the app also sends Mixdive
//	username (or name)    the name the portal shows
//	photoUrl (or picture) an http(s) photo
//	exp, nbf              honored when present
//
// This is the earlier feedback platform's token, unchanged, so an app
// that signed its users in there signs them in here with the same code.
// The Go SDK's NewFeedbackSignIn mints it (as did the earlier
// mixdive-feedback-go SDK's CustomSSOToken); it sends no nbf.

// signIn is the person a valid token names.
type signIn struct {
	UserId string
	Name   string
	Photo  string
}

// maxTokenLen bounds what the portal reads from a query string.
const maxTokenLen = 4096

var errToken = errors.New("invalid sign-in token")

// verifyToken checks a sign-in token against the portal's secret and
// returns the person it names. The secret is tried as typed and, when it
// reads as base64 (url or standard alphabet), as the bytes it encodes —
// the earlier platform generated base64url secrets and signers use them
// either way.
func verifyToken(token, secret string, now time.Time) (signIn, error) {
	if secret == "" || len(token) > maxTokenLen {
		return signIn{}, errToken
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return signIn{}, errToken
	}
	var header struct {
		Alg string `json:"alg"`
	}
	if err := decodePart(parts[0], &header); err != nil || header.Alg != "HS256" {
		return signIn{}, errToken
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return signIn{}, errToken
	}
	signed := []byte(parts[0] + "." + parts[1])
	ok := false
	for _, key := range secretKeys(secret) {
		mac := hmac.New(sha256.New, key)
		mac.Write(signed)
		if hmac.Equal(mac.Sum(nil), sig) {
			ok = true
			break
		}
	}
	if !ok {
		return signIn{}, errToken
	}
	var claims map[string]any
	if err := decodePart(parts[1], &claims); err != nil {
		return signIn{}, errToken
	}
	unix := float64(now.Unix())
	if exp, ok := numberClaim(claims, "exp"); ok && unix >= exp {
		return signIn{}, errToken
	}
	if nbf, ok := numberClaim(claims, "nbf"); ok && unix < nbf {
		return signIn{}, errToken
	}
	p := signIn{
		UserId: stringClaim(claims, "userId", "sub"),
		Name:   stringClaim(claims, "username", "name"),
		Photo:  models.PictureURL(stringClaim(claims, "photoUrl", "picture")),
	}
	if p.UserId == "" || len(p.UserId) > 128 {
		return signIn{}, errToken
	}
	if r := []rune(p.Name); len(r) > maxSettingTextLen {
		p.Name = string(r[:maxSettingTextLen])
	}
	return p, nil
}

func secretKeys(secret string) [][]byte {
	keys := [][]byte{[]byte(secret)}
	for _, enc := range []*base64.Encoding{base64.RawURLEncoding, base64.StdEncoding} {
		if b, err := enc.DecodeString(secret); err == nil && len(b) > 0 {
			keys = append(keys, b)
		}
	}
	return keys
}

func decodePart(part string, v any) error {
	b, err := base64.RawURLEncoding.DecodeString(part)
	if err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	return dec.Decode(v)
}

func numberClaim(claims map[string]any, key string) (float64, bool) {
	n, ok := claims[key].(json.Number)
	if !ok {
		return 0, false
	}
	f, err := n.Float64()
	if err != nil || math.IsNaN(f) {
		return 0, false
	}
	return f, true
}

// stringClaim is the first of keys that holds a non-empty string; a
// number reads as its digits, since some apps' user ids are numbers.
func stringClaim(claims map[string]any, keys ...string) string {
	for _, k := range keys {
		switch v := claims[k].(type) {
		case string:
			if s := strings.TrimSpace(v); s != "" {
				return s
			}
		case json.Number:
			if _, err := v.Int64(); err == nil {
				return v.String()
			}
		}
	}
	return ""
}
