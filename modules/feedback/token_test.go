package feedback

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"strings"
	"testing"
	"time"
)

// sign makes a token the way the company's app does.
func sign(key []byte, header, claims string) string {
	enc := base64.RawURLEncoding
	head := enc.EncodeToString([]byte(header)) + "." + enc.EncodeToString([]byte(claims))
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(head))
	return head + "." + enc.EncodeToString(mac.Sum(nil))
}

const hs256 = `{"alg":"HS256","typ":"JWT"}`

// TestVerifyToken: the earlier platform's token signs a person in, with
// the secret as typed or as the bytes its base64 spells; anything else
// signs nobody in.
func TestVerifyToken(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	future, past := now.Add(time.Hour).Unix(), now.Add(-time.Minute).Unix()
	secret := "c2VjcmV0LWJ5dGVzLWZvci10aGUtcG9ydGFs" // base64 of "secret-bytes-for-the-portal"
	raw, _ := base64.StdEncoding.DecodeString(secret)

	good := sign([]byte(secret), hs256, fmt.Sprintf(`{"userId":"u-42","username":"Ada","photoUrl":"https://img.example/a.png","exp":%d}`, future))
	p, err := verifyToken(good, secret, now)
	if err != nil || p.UserId != "u-42" || p.Name != "Ada" || p.Photo != "https://img.example/a.png" {
		t.Fatalf("a good token: %+v %v", p, err)
	}
	// Signed with the bytes the secret encodes, and with sub/name/picture.
	byBytes := sign(raw, hs256, fmt.Sprintf(`{"sub":"u-7","name":"Grace","picture":"javascript:alert(1)","exp":%d}`, future))
	if p, err := verifyToken(byBytes, secret, now); err != nil || p.UserId != "u-7" || p.Name != "Grace" || p.Photo != "" {
		t.Fatalf("signed with the decoded secret: %+v %v", p, err)
	}
	// A number as the user id reads as its digits.
	if p, err := verifyToken(sign([]byte(secret), hs256, `{"userId":1234567}`), secret, now); err != nil || p.UserId != "1234567" {
		t.Fatalf("numeric user id: %+v %v", p, err)
	}

	for name, token := range map[string]string{
		"wrong secret":    sign([]byte("another-secret-entirely"), hs256, `{"userId":"u-42"}`),
		"expired":         sign([]byte(secret), hs256, fmt.Sprintf(`{"userId":"u-42","exp":%d}`, past)),
		"not yet valid":   sign([]byte(secret), hs256, fmt.Sprintf(`{"userId":"u-42","nbf":%d}`, future)),
		"no user":         sign([]byte(secret), hs256, `{"username":"Ada"}`),
		"alg none":        sign([]byte(secret), `{"alg":"none"}`, `{"userId":"u-42"}`),
		"alg HS512":       sign([]byte(secret), `{"alg":"HS512"}`, `{"userId":"u-42"}`),
		"two parts":       "abc.def",
		"tampered claims": good[:len(good)-60] + "AAAA" + good[len(good)-56:],
		"empty":           "",
	} {
		if p, err := verifyToken(token, secret, now); err == nil {
			t.Errorf("%s: signed in %+v", name, p)
		}
	}
	if _, err := verifyToken(good, "", now); err == nil {
		t.Error("a portal without a secret signed someone in")
	}
}

func TestSlugs(t *testing.T) {
	for in, want := range map[string]string{
		"Acme Store": "acme-store", "  Ürün   Geri Bildirim! ": "urun-geri-bildirim", "Şirket Çözümleri": "sirket-cozumleri", "İstanbul Ofisi": "istanbul-ofisi", "x": "feedback", "": "feedback",
	} {
		if got := suggestSlug(in); got != want {
			t.Errorf("suggestSlug(%q) = %q, want %q", in, got, want)
		}
	}
	for slug, ok := range map[string]bool{"acme": true, "ab": true, "a": false, "-acme": false, "acme-": false, "ac--me": false, "Acme": false, "a_b": false} {
		if slugPattern.MatchString(slug) != ok {
			t.Errorf("slug %q accepted = %v", slug, !ok)
		}
	}
	for path, want := range map[string]string{
		"/feedback/acme/requests/1": "/feedback/acme/requests/1", "/feedback/acme": "/feedback/acme",
		"/feedback/acmeX": "/feedback/acme", "https://evil.example/": "/feedback/acme", "/feedback/acme//evil.example": "/feedback/acme",
		"/feedback/acme/\\evil": "/feedback/acme",
	} {
		if got := returnPath("/feedback/acme", path); got != want {
			t.Errorf("returnPath(%q) = %q, want %q", path, got, want)
		}
	}
	if got := hidePrivate("Call me at +90 532 123 45 67 or ada@lovelace.example"); got != "Call me at [phone hidden] or [email hidden]" {
		t.Errorf("hidePrivate: %q", got)
	}
}

func TestDomains(t *testing.T) {
	for in, want := range map[string]string{
		"feedback.example.com":           "feedback.example.com",
		" HTTPS://Feedback.Example.com/": "feedback.example.com",
		"http://ideas.example.co.uk":     "ideas.example.co.uk",
		"feedback.example.com.":          "feedback.example.com",
		"xn--bcher-kva.example":          "xn--bcher-kva.example",
		"":                               "",
	} {
		if got, ok := normalizeDomain(in); !ok || got != want {
			t.Errorf("normalizeDomain(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	for _, in := range []string{
		"localhost", "example", "10.0.0.1", "[::1]", "feedback.example.com:8443", "feedback.example.com/board",
		"-feedback.example.com", "feedback-.example.com", "feed_back.example.com", "feedback..example.com",
		"feedback.example.123", "user@feedback.example.com", strings.Repeat("a", 64) + ".example.com",
	} {
		if got, ok := normalizeDomain(in); ok {
			t.Errorf("normalizeDomain(%q) = %q, want refused", in, got)
		}
	}
}
