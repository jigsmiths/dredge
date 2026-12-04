package monochrome

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"testing"
	"time"
)

func TestARateLimitedDownloadSaysHowLongToWait(t *testing.T) {
	f := newFake(t)
	f.track = func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "42")
		w.WriteHeader(http.StatusTooManyRequests)
	}
	var buf bytes.Buffer
	_, err := f.client().Download(context.Background(), Track{ID: "1"}, &buf)
	var limited *RateLimited
	if !errors.As(err, &limited) || limited.RetryAfter != 42*time.Second {
		t.Fatalf("err = %v, want a rate limit asking for 42s", err)
	}
	if buf.Len() != 0 {
		t.Errorf("wrote %d bytes of a refused download", buf.Len())
	}
}

func TestARateLimitWithoutRetryAfterGivesNoHint(t *testing.T) {
	f := newFake(t)
	f.track = func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTooManyRequests) }
	_, err := f.client().Download(context.Background(), Track{ID: "1"}, &bytes.Buffer{})
	var limited *RateLimited
	if !errors.As(err, &limited) || limited.RetryAfter != 0 {
		t.Fatalf("err = %v, want a rate limit with no hint", err)
	}
}

func TestABadGatewayOnDownloadIsReportedAsUnavailable(t *testing.T) {
	f := newFake(t)
	f.track = func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) }
	_, err := f.client().Download(context.Background(), Track{ID: "1"}, &bytes.Buffer{})
	var down *Unavailable
	if !errors.As(err, &down) || down.Status != http.StatusBadGateway {
		t.Fatalf("err = %v, want Unavailable with status 502", err)
	}
}
