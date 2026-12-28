package config

import (
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

const (
	defaultWorkers   = 4
	defaultJobs      = 2
	defaultWantEvery = 24 * time.Hour

	defaultSoulseekQueue = 10
)

type Config struct {
	Port       string
	DBPath     string        // DB_PATH
	MusicDir   string        // MUSIC_DIR, the library root
	SinglesDir string        // DREDGE_SINGLES_DIR, relative to MusicDir; "-" files singles straight under it
	Workers    int           // WORKERS
	Jobs       int           // JOBS, how many queued jobs dredge serve runs at once
	APIKey     string        // DREDGE_API_KEY; when set, /api needs it in X-Api-Key
	WantEvery  time.Duration // DREDGE_WANT_INTERVAL; how often wanted tracks are looked for again, 0 for never

	// Soulseek through slskd, for wanted tracks the catalogue lacks; off unless all three are set
	SlskdURL    string // DREDGE_SLSKD_URL
	SlskdAPIKey string // DREDGE_SLSKD_API_KEY
	SlskdDir    string // DREDGE_SLSKD_DIR, slskd's downloads folder as dredge sees it

	SoulseekQueue int // DREDGE_SOULSEEK_QUEUE, how many Soulseek jobs wait at once

	NavidromeURL string
	SecretKey    string

	GeniusToken       string // DREDGE_GENIUS_TOKEN
	ListenBrainzToken string // DREDGE_LISTENBRAINZ_TOKEN

	PyroscopeServerAddress string // PYROSCOPE_SERVER_ADDRESS; profiling is off when empty
}

func Load() *Config {
	c := &Config{
		Port:       getEnv("PORT", "8080"),
		DBPath:     getEnv("DB_PATH", defaultDBPath()),
		MusicDir:   getEnv("MUSIC_DIR", "/music"),
		SinglesDir: getEnv("DREDGE_SINGLES_DIR", "Singles"),
		Workers:    defaultWorkers,
		Jobs:       defaultJobs,
		APIKey:     os.Getenv("DREDGE_API_KEY"),
		WantEvery:  defaultWantEvery,

		SlskdURL:    os.Getenv("DREDGE_SLSKD_URL"),
		SlskdAPIKey: os.Getenv("DREDGE_SLSKD_API_KEY"),
		SlskdDir:    os.Getenv("DREDGE_SLSKD_DIR"),

		NavidromeURL: os.Getenv("DREDGE_NAVIDROME_URL"),
		SecretKey:    os.Getenv("DREDGE_SECRET_KEY"),

		GeniusToken:       os.Getenv("DREDGE_GENIUS_TOKEN"),
		ListenBrainzToken: os.Getenv("DREDGE_LISTENBRAINZ_TOKEN"),

		PyroscopeServerAddress: os.Getenv("PYROSCOPE_SERVER_ADDRESS"),
	}
	if v := os.Getenv("DREDGE_WANT_INTERVAL"); v == "0" {
		c.WantEvery = 0
	} else if d, err := time.ParseDuration(v); err == nil && d >= 0 {
		c.WantEvery = d
	} else if v != "" {
		warnUnread("DREDGE_WANT_INTERVAL", v, c.WantEvery)
	}
	c.SinglesDir = SinglesDir(c.SinglesDir)
	c.Workers = positiveInt("WORKERS", c.Workers)
	c.Jobs = positiveInt("JOBS", c.Jobs)
	c.SoulseekQueue = positiveInt("DREDGE_SOULSEEK_QUEUE", defaultSoulseekQueue)
	return c
}

func positiveInt(key string, fallback int) int {
	v := os.Getenv(key)
	if n, err := strconv.Atoi(v); err == nil && n > 0 {
		return n
	}
	if v != "" {
		warnUnread(key, v, fallback)
	}
	return fallback
}

func warnUnread(key, value string, fallback any) {
	slog.Warn("cannot read a setting, so using the default", "var", key, "value", value, "default", fallback)
}

// Soulseek reports whether slskd is fully set up, and whether any of it is.
func (c *Config) Soulseek() (on, partly bool) {
	set := 0
	for _, v := range []string{c.SlskdURL, c.SlskdAPIKey, c.SlskdDir} {
		if v != "" {
			set++
		}
	}
	return set == 3, set > 0 && set < 3
}

// SinglesDir reads the "-" given for no singles folder as empty.
func SinglesDir(s string) string {
	if s == "-" {
		return ""
	}
	return s
}

// defaultDBPath suits running the CLI on a workstation; the container sets
// DB_PATH.
func defaultDBPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "dredge.db"
	}
	return filepath.Join(dir, "dredge", "dredge.db")
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
