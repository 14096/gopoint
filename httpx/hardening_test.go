package httpx

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

func tok(context.Context) (string, error) { return "t", nil }

func TestSameOriginNormalisesPortAndRefusesDowngrade(t *testing.T) {
	c, _ := New(Config{BaseURL: "https://A.example/v1", Token: tok})
	if !c.sameOrigin(mustURL(t, "https://a.example:443/x")) {
		t.Fatal("default port should match")
	}
	if c.sameOrigin(mustURL(t, "http://a.example/x")) {
		t.Fatal("scheme downgrade must be refused")
	}
}

func TestRetryAfterTooLongNotRetried(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Retry-After", "3600")
		w.WriteHeader(429)
	}))
	defer srv.Close()
	c, _ := New(Config{BaseURL: srv.URL})
	err := c.Get(context.Background(), "/x", nil)
	var e *Error
	if !errors.As(err, &e) || calls != 1 || e.RetryAfter != time.Hour || !IsThrottled(err) {
		t.Fatal(calls, err)
	}
}

func TestRetryAfterNegative(t *testing.T) {
	if d := retryAfter(http.Header{"Retry-After": {"-5"}}); d != 0 {
		t.Fatal(d)
	}
}

func TestOnRetry(t *testing.T) {
	calls, retries := 0, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls++; calls == 1 {
			w.WriteHeader(503)
		}
	}))
	defer srv.Close()
	c, _ := New(Config{BaseURL: srv.URL, MinBackoff: time.Millisecond,
		OnRetry: func(*Request, int, time.Duration, error) { retries++ }})
	if err := c.Get(context.Background(), "/x", nil); err != nil || retries != 1 {
		t.Fatal(retries, err)
	}
}

func TestMaxResponseBytes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("0123456789"))
	}))
	defer srv.Close()
	c, _ := New(Config{BaseURL: srv.URL, MaxResponseBytes: 5})
	if _, err := c.Do(context.Background(), NewRequest("GET", "/x")); !errors.Is(err, ErrResponseTooLarge) {
		t.Fatal(err)
	}
	resp, err := c.DoStream(context.Background(), NewRequest("GET", "/x"))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Stream.Close()
	if b, _ := io.ReadAll(resp.Stream); string(b) != "0123456789" {
		t.Fatal(string(b))
	}
}

func TestErrorRawTruncated(t *testing.T) {
	e := parseError(500, http.Header{}, make([]byte, maxRawBytes*2))
	if len(e.Raw) != maxRawBytes {
		t.Fatal(len(e.Raw))
	}
}

func TestRateLimitResetDate(t *testing.T) {
	h := http.Header{"Ratelimit-Reset": {time.Now().Add(time.Minute).UTC().Format(http.TimeFormat)}}
	if rl, ok := parseRateLimit(h); !ok || rl.Reset <= 0 {
		t.Fatal(rl, ok)
	}
}

func mustURL(t *testing.T, s string) *url.URL {
	u, err := url.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return u
}
