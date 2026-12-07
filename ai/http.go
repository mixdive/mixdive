package ai

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"sync/atomic"
	"time"
)

// waitLimit bounds both waits on a provider: from sending a request to its
// response headers, and the longest silence inside a streamed answer. A
// limit on the whole exchange would cut long answers off, since a
// thinking model may stream for several minutes.
const waitLimit = 120 * time.Second

// maxErrorBody caps how much of an error response is read.
const maxErrorBody = 64 << 10

// The one retry of a retryable failure waits retryDelay, or the provider's
// Retry-After up to maxRetryAfter.
var (
	retryDelay    = time.Second
	maxRetryAfter = 10 * time.Second
)

// defaultClient is the client used when the caller passes none.
func defaultClient() *http.Client {
	t, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		t = &http.Transport{Proxy: http.ProxyFromEnvironment}
	}
	t = t.Clone()
	t.ResponseHeaderTimeout = waitLimit
	return &http.Client{Transport: t}
}

// endpoint is the transport half every provider shares.
type endpoint struct {
	provider string
	hc       *http.Client
	secret   string // removed from every error message
}

// attempt runs one request. streamed reports whether any answer text
// reached onText; retryAfter is the provider's Retry-After, when it sent
// one with an error status.
type attempt func(ctx context.Context) (resp *Response, streamed bool, retryAfter time.Duration, err error)

// withRetry runs an attempt and, when it fails with a retryable APIError
// before any text was streamed, runs it once more after a short wait. Once
// text has reached the caller a retry would show it twice, so the error is
// returned instead.
func withRetry(ctx context.Context, run attempt) (*Response, error) {
	resp, streamed, after, err := run(ctx)
	var ae *APIError
	if err == nil || streamed || !errors.As(err, &ae) || !ae.Retryable || ctx.Err() != nil {
		return resp, err
	}
	wait := retryDelay
	if after > 0 {
		wait = min(after, maxRetryAfter)
	}
	t := time.NewTimer(wait)
	select {
	case <-ctx.Done():
		t.Stop()
		return nil, ctx.Err()
	case <-t.C:
	}
	resp, _, _, err = run(ctx)
	return resp, err
}

// textSink forwards answer text to the caller's onText and remembers that
// some did.
type textSink struct {
	onText   func(string)
	streamed bool
	text     []byte
}

func (t *textSink) emit(s string) {
	if s == "" {
		return
	}
	t.streamed = true
	t.text = append(t.text, s...)
	if t.onText != nil {
		t.onText(s)
	}
}

// stream is an open 2xx response body. Reading it re-arms the silence
// limit; when the limit passes, the request is cancelled and the next read
// fails.
type stream struct {
	parent  context.Context
	resp    *http.Response
	cancel  context.CancelFunc
	timer   *time.Timer
	stalled atomic.Bool
	ep      endpoint
}

// post sends a JSON body and opens the answer. A non-2xx status becomes an
// APIError carrying the provider's message; a cancelled ctx is returned
// as ctx.Err().
func (e endpoint) post(ctx context.Context, url string, header http.Header, body []byte) (*stream, time.Duration, error) {
	rctx, cancel := context.WithCancel(ctx)
	req, err := http.NewRequestWithContext(rctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		cancel()
		return nil, 0, &APIError{Provider: e.provider, Message: cleanMessage(err.Error(), e.secret)}
	}
	for k, v := range header {
		req.Header[k] = v
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Mixdive")
	resp, err := e.hc.Do(req)
	if err != nil {
		cancel()
		if ctx.Err() != nil {
			return nil, 0, ctx.Err()
		}
		return nil, 0, networkError(e.provider, err, e.secret)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
		resp.Body.Close()
		cancel()
		if ctx.Err() != nil {
			return nil, 0, ctx.Err()
		}
		return nil, retryAfter(resp.Header.Get("Retry-After")), statusError(e.provider, resp.StatusCode, b, e.secret)
	}
	s := &stream{parent: ctx, resp: resp, cancel: cancel, ep: e}
	s.timer = time.AfterFunc(waitLimit, func() {
		s.stalled.Store(true)
		cancel()
	})
	return s, 0, nil
}

func (s *stream) Read(p []byte) (int, error) {
	s.timer.Reset(waitLimit)
	return s.resp.Body.Read(p)
}

func (s *stream) Close() error {
	s.timer.Stop()
	err := s.resp.Body.Close()
	s.cancel()
	return err
}

// readError classifies an error met while reading the body.
func (s *stream) readError(err error) error {
	if s.parent.Err() != nil {
		return s.parent.Err()
	}
	if s.stalled.Load() {
		return &APIError{Provider: s.ep.provider, Message: "the answer stopped arriving for two minutes", Retryable: true}
	}
	if errors.Is(err, errEventTooLarge) {
		return &APIError{Provider: s.ep.provider, Message: err.Error()}
	}
	return networkError(s.ep.provider, err, s.ep.secret)
}

// endedEarly is a stream that closed before the provider said it was done.
func (s *stream) endedEarly() error {
	if s.parent.Err() != nil {
		return s.parent.Err()
	}
	return &APIError{Provider: s.ep.provider, Message: "the answer ended before it was complete", Retryable: true}
}

// retryAfter reads a Retry-After header: seconds, or an HTTP date.
func retryAfter(v string) time.Duration {
	if v == "" {
		return 0
	}
	if n, err := strconv.Atoi(v); err == nil && n > 0 {
		return time.Duration(n) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		if d := time.Until(t); d > 0 {
			return d
		}
	}
	return 0
}

// joinURL appends an API path to a base URL, without doubling the slash.
func joinURL(base, path string) string {
	for len(base) > 0 && base[len(base)-1] == '/' {
		base = base[:len(base)-1]
	}
	return base + path
}
