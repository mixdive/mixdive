package ai

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"
)

// maxErrorMessage caps the provider message an APIError carries.
const maxErrorMessage = 500

// statusError turns a non-2xx answer into an APIError carrying the
// provider's own message. body is what was read of the response body;
// secret (the API key) is removed from the message wherever it appears.
func statusError(provider string, status int, body []byte, secret string) *APIError {
	msg := providerMessage(body)
	if msg == "" {
		msg = http.StatusText(status)
	}
	if msg == "" {
		msg = "no message"
	}
	return &APIError{
		Provider:  provider,
		Status:    status,
		Message:   cleanMessage(msg, secret),
		Retryable: status == http.StatusTooManyRequests || status == http.StatusRequestTimeout || status >= 500,
	}
}

// networkError is a request that never got an answer.
func networkError(provider string, err error, secret string) *APIError {
	msg := err.Error()
	// A url.Error repeats the method and the whole URL; the cause alone
	// is what an admin needs ("connection refused", "no such host").
	var ue *url.Error
	if errors.As(err, &ue) && ue.Err != nil {
		msg = ue.Err.Error()
	}
	return &APIError{Provider: provider, Message: cleanMessage(msg, secret), Retryable: true}
}

// streamError is an error the provider reported inside a stream it had
// already answered 200 to. kind is the provider's error type or status
// word, code its numeric code when it sent one.
func streamError(provider, kind string, code int, msg, secret string) *APIError {
	status := code
	if status < 400 || status > 599 {
		status = statusForKind(kind)
	}
	if msg == "" {
		msg = kind
	}
	if msg == "" {
		msg = "the stream reported an error"
	}
	return &APIError{
		Provider:  provider,
		Status:    status,
		Message:   cleanMessage(msg, secret),
		Retryable: status == http.StatusTooManyRequests || status >= 500,
	}
}

// statusForKind maps the error type words providers use to the HTTP status
// they stand for. Unknown words count as a server error, which is retried.
func statusForKind(kind string) int {
	switch strings.ToLower(kind) {
	case "invalid_request_error", "invalid_argument", "failed_precondition", "bad_request":
		return http.StatusBadRequest
	case "authentication_error", "unauthenticated", "invalid_api_key":
		return http.StatusUnauthorized
	case "permission_error", "permission_denied":
		return http.StatusForbidden
	case "not_found_error", "not_found":
		return http.StatusNotFound
	case "request_too_large":
		return http.StatusRequestEntityTooLarge
	case "rate_limit_error", "rate_limit_exceeded", "resource_exhausted", "insufficient_quota":
		return http.StatusTooManyRequests
	case "overloaded_error":
		return 529
	case "unavailable":
		return http.StatusServiceUnavailable
	case "deadline_exceeded", "timeout_error":
		return http.StatusGatewayTimeout
	}
	return http.StatusInternalServerError
}

// providerMessage finds the human-readable message in an error body.
// Anthropic, OpenAI, Gemini and most compatible servers nest it as
// {"error": {"message": …}}; others send {"error": "…"}, {"message": …} or
// {"detail": …}; Gemini's streaming endpoint wraps the object in an array.
// A short plain-text body is used as it is; HTML and other markup is not.
func providerMessage(body []byte) string {
	text := strings.TrimSpace(string(body))
	if text == "" {
		return ""
	}
	var v any
	if json.Unmarshal([]byte(text), &v) == nil {
		return messageIn(v, 0)
	}
	if strings.HasPrefix(text, "<") {
		return ""
	}
	return text
}

func messageIn(v any, depth int) string {
	if depth > 3 {
		return ""
	}
	switch t := v.(type) {
	case []any:
		for _, e := range t {
			if m := messageIn(e, depth+1); m != "" {
				return m
			}
		}
	case map[string]any:
		if e, ok := t["error"]; ok {
			if s, ok := e.(string); ok && s != "" {
				return s
			}
			if m := messageIn(e, depth+1); m != "" {
				return m
			}
		}
		for _, k := range []string{"message", "detail", "msg", "error_description"} {
			if s, ok := t[k].(string); ok && s != "" {
				return s
			}
		}
		if d, ok := t["detail"]; ok {
			return messageIn(d, depth+1)
		}
	}
	return ""
}

// cleanMessage removes the secret, collapses whitespace and caps the length.
func cleanMessage(msg, secret string) string {
	if secret != "" {
		msg = strings.ReplaceAll(msg, secret, "[key]")
	}
	msg = strings.Join(strings.Fields(msg), " ")
	if len(msg) > maxErrorMessage {
		cut := maxErrorMessage
		for cut > 0 && !utf8.RuneStart(msg[cut]) {
			cut--
		}
		msg = msg[:cut] + "…"
	}
	return msg
}
