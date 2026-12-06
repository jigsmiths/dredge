package main

import (
	"context"
	"net"
	"net/http"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/jigsmiths/dredge/internal/config"
)

func freePort(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := strconv.Itoa(l.Addr().(*net.TCPAddr).Port)
	_ = l.Close()
	return port
}

func waitHealthy(t *testing.T, port string, served <-chan error) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case err := <-served:
			t.Fatalf("serve returned before it was healthy: %v", err)
		default:
		}
		resp, err := http.Get("http://127.0.0.1:" + port + "/health")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("server never became healthy")
}

func TestServeAnswersUntilCancelledThenShutsDown(t *testing.T) {
	for name, set := range map[string]func(*config.Config){
		"plain": func(*config.Config) {},
		"soulseek and navidrome": func(c *config.Config) {
			c.SlskdURL, c.SlskdAPIKey, c.SlskdDir = "http://127.0.0.1:1", "key", t.TempDir()
			c.NavidromeURL = "http://127.0.0.1:1"
		},
		"soulseek half set": func(c *config.Config) { c.SlskdURL = "http://127.0.0.1:1" },
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			r.e.cfg.Port = freePort(t)
			set(r.e.cfg)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			served := make(chan error, 1)
			go func() { served <- serve(ctx, r.e) }()

			waitHealthy(t, r.e.cfg.Port, served)
			cancel()
			select {
			case err := <-served:
				if err != nil {
					t.Fatalf("serve = %v, want a clean shutdown", err)
				}
			case <-time.After(15 * time.Second):
				t.Fatal("serve did not return after cancel")
			}
		})
	}
}

func TestServeReturnsTheErrorWhenThePortIsTaken(t *testing.T) {
	l, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	r := newRig(t)
	r.e.cfg.Port = strconv.Itoa(l.Addr().(*net.TCPAddr).Port)
	if err := serve(context.Background(), r.e); err == nil {
		t.Fatal("serve succeeded on a port that is in use")
	}
}

func TestServeRefusesAMissingMusicDir(t *testing.T) {
	r := newRig(t)
	r.e.cfg.MusicDir = filepath.Join(r.root, "missing")
	if err := serve(context.Background(), r.e); err == nil {
		t.Fatal("serve started without a music dir")
	}
}

func TestOpenRealCreatesTheDatabaseDirectory(t *testing.T) {
	cfg := &config.Config{DBPath: filepath.Join(t.TempDir(), "state", "dredge.db")}
	d, err := openReal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer d.close()
	if err := d.conn.Ping(); err != nil {
		t.Fatal(err)
	}
}

func TestOpenRealReportsADatabaseItCannotOpen(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{DBPath: dir}
	if _, err := openReal(cfg); err == nil {
		t.Fatal("openReal succeeded with a directory as the database")
	}
}

func TestProfilingIsOffWithoutAServer(t *testing.T) {
	startProfiling("")()
}
