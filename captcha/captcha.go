// Package captcha checks the Cloudflare Turnstile token the sign-in form
// sends, when an owner or admin has turned the captcha on.
//
// It is off on every installation until somebody enters a Turnstile site
// key and secret key under Settings → Server, so a server never calls
// Cloudflare unasked. The check is one POST to Turnstile's siteverify endpoint with
// the secret key and the token; the visitor's address is not sent.
package captcha

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// VerifyURL is Turnstile's server-side check.
const VerifyURL = "https://challenges.cloudflare.com/turnstile/v0/siteverify"

// ErrRefused means Cloudflare looked at the token and said no: missing,
// expired, used twice, solved for another site key, or a bot.
var ErrRefused = errors.New("the captcha check failed")

// ErrBadSecret means Cloudflare does not know the secret key.
var ErrBadSecret = errors.New("Cloudflare does not accept this secret key")

// Verifier asks Turnstile about tokens. Safe for concurrent use.
type Verifier struct {
	// URL replaces VerifyURL when set (tests).
	URL string
	// HTTP makes the call.
	HTTP *http.Client
}

// New returns a Verifier against Cloudflare.
func New() *Verifier {
	return &Verifier{HTTP: &http.Client{Timeout: 8 * time.Second}}
}

// Verify checks one token with the secret key. It answers nil when
// Cloudflare confirms the token, ErrRefused (or ErrBadSecret) when it
// answers no, and any other error when it could not be asked — a network
// failure or an error status — which the caller may treat differently,
// because nobody signing in can cause it.
func (v *Verifier) Verify(ctx context.Context, secretKey, token string) error {
	token = strings.TrimSpace(token)
	if token == "" {
		return ErrRefused
	}
	target := v.URL
	if target == "" {
		target = VerifyURL
	}
	form := url.Values{"secret": {secretKey}, "response": {token}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "Mixdive")
	client := v.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("Turnstile answered %d", res.StatusCode)
	}
	var out struct {
		Success    bool     `json:"success"`
		ErrorCodes []string `json:"error-codes"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&out); err != nil {
		return fmt.Errorf("Turnstile's answer did not parse: %w", err)
	}
	if out.Success {
		return nil
	}
	for _, code := range out.ErrorCodes {
		if code == "invalid-input-secret" || code == "missing-input-secret" {
			return ErrBadSecret
		}
	}
	return ErrRefused
}
