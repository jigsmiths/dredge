package config

import (
	"bytes"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

func TestUnreadableSettingsAreWarnedAbout(t *testing.T) {
	for k, v := range map[string]string{"WORKERS": "many", "JOBS": "0", "DREDGE_WANT_INTERVAL": "1day"} {
		t.Run(k, func(t *testing.T) {
			t.Setenv(k, v)
			buf := captureLog(t)
			Load()
			if out := buf.String(); !strings.Contains(out, "level=WARN") || !strings.Contains(out, "var="+k) || !strings.Contains(out, "value="+v) {
				t.Errorf("%s=%q gave no warning naming it:\n%s", k, v, out)
			}
		})
	}
}

func TestReadableSettingsAreNotWarnedAbout(t *testing.T) {
	t.Setenv("WORKERS", "8")
	t.Setenv("JOBS", "")
	t.Setenv("DREDGE_WANT_INTERVAL", "0")
	buf := captureLog(t)
	Load()
	if buf.Len() != 0 {
		t.Errorf("good settings were warned about:\n%s", buf)
	}
}

func TestDefaults(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	for _, k := range []string{"PORT", "DB_PATH", "MUSIC_DIR", "DREDGE_SINGLES_DIR", "WORKERS"} {
		t.Setenv(k, "")
	}
	c := Load()
	if c.Port != "8080" || c.MusicDir != "/music" || c.SinglesDir != "Singles" || c.Workers != 4 {
		t.Errorf("config = %+v", c)
	}
	if !strings.HasSuffix(filepath.ToSlash(c.DBPath), "dredge/dredge.db") {
		t.Errorf("DBPath = %q, want a per-user default ending in dredge/dredge.db", c.DBPath)
	}
}

func TestEnvironmentOverrides(t *testing.T) {
	t.Setenv("PORT", "9000")
	t.Setenv("DB_PATH", "/data/dredge.db")
	t.Setenv("MUSIC_DIR", "/mnt/music")
	t.Setenv("DREDGE_SINGLES_DIR", "Loose")
	t.Setenv("WORKERS", "7")
	c := Load()
	if c.Port != "9000" || c.DBPath != "/data/dredge.db" || c.MusicDir != "/mnt/music" || c.SinglesDir != "Loose" || c.Workers != 7 {
		t.Errorf("config = %+v", c)
	}
}

func TestAnEmptySinglesDirIsAllowedViaDash(t *testing.T) {
	t.Setenv("DREDGE_SINGLES_DIR", "-")
	if c := Load(); c.SinglesDir != "" {
		t.Errorf("SinglesDir = %q, want empty (singles straight under the music dir)", c.SinglesDir)
	}
}

func TestWantInterval(t *testing.T) {
	for v, want := range map[string]time.Duration{
		"": 24 * time.Hour, "6h": 6 * time.Hour, "0": 0, "soon": 24 * time.Hour, "-1h": 24 * time.Hour,
	} {
		t.Setenv("DREDGE_WANT_INTERVAL", v)
		if c := Load(); c.WantEvery != want {
			t.Errorf("DREDGE_WANT_INTERVAL=%q gave %v, want %v", v, c.WantEvery, want)
		}
	}
}

func TestBadWorkerCountsFallBack(t *testing.T) {
	for _, v := range []string{"0", "-3", "many", "1.5"} {
		t.Setenv("WORKERS", v)
		if c := Load(); c.Workers != 4 {
			t.Errorf("WORKERS=%q gave %d, want the default 4", v, c.Workers)
		}
	}
}

func TestJobsComeFromTheEnvironmentWithADefaultOfTwo(t *testing.T) {
	t.Setenv("JOBS", "")
	if c := Load(); c.Jobs != 2 {
		t.Errorf("default jobs = %d, want 2", c.Jobs)
	}
	t.Setenv("JOBS", "3")
	if c := Load(); c.Jobs != 3 {
		t.Errorf("JOBS=3 gave %d", c.Jobs)
	}
	for _, v := range []string{"0", "-1", "lots"} {
		t.Setenv("JOBS", v)
		if c := Load(); c.Jobs != 2 {
			t.Errorf("JOBS=%q gave %d, want the default 2", v, c.Jobs)
		}
	}
}

func TestTheSoulseekQueueSizeComesFromTheEnvironmentWithADefaultOfTen(t *testing.T) {
	for v, want := range map[string]int{"": 10, "25": 25, "0": 10, "-1": 10, "lots": 10} {
		t.Setenv("DREDGE_SOULSEEK_QUEUE", v)
		if c := Load(); c.SoulseekQueue != want {
			t.Errorf("DREDGE_SOULSEEK_QUEUE=%q gave %d, want %d", v, c.SoulseekQueue, want)
		}
	}
}

func TestSoulseekNeedsAllThreeSettings(t *testing.T) {
	for _, c := range []struct {
		url, key, dir string
		on, partly    bool
	}{
		{"", "", "", false, false},
		{"http://localhost:5030", "k", "/downloads/slskd", true, false},
		{"http://localhost:5030", "", "/downloads/slskd", false, true},
		{"", "k", "", false, true},
	} {
		t.Setenv("DREDGE_SLSKD_URL", c.url)
		t.Setenv("DREDGE_SLSKD_API_KEY", c.key)
		t.Setenv("DREDGE_SLSKD_DIR", c.dir)
		if on, partly := Load().Soulseek(); on != c.on || partly != c.partly {
			t.Errorf("%+v: Soulseek() = %v, %v", c, on, partly)
		}
	}
}
