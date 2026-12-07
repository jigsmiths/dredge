package server

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

func TestPollingIsNotLogged(t *testing.T) {
	h := newServer(t, "")
	buf := captureLog(t)
	call(t, h, "GET", "/api/jobs", "")
	call(t, h, "GET", "/health", "")
	if buf.Len() != 0 {
		t.Errorf("a successful GET was logged at info:\n%s", buf)
	}
}

func TestWritesAndFailuresAreLogged(t *testing.T) {
	h := newServer(t, "")
	buf := captureLog(t)
	call(t, h, "POST", "/api/jobs", `{"url":"`+plink+`"}`)
	call(t, h, "GET", "/api/jobs/999", "")
	out := buf.String()
	for _, want := range []string{"method=POST path=/api/jobs status=202", "method=GET path=/api/jobs/999 status=404"} {
		if !strings.Contains(out, want) {
			t.Errorf("log lacks %q:\n%s", want, out)
		}
	}
}
