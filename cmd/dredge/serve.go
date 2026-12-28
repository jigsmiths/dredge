package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/grafana/pyroscope-go"
	"github.com/jigsmiths/dredge/internal/deezer"
	"github.com/jigsmiths/dredge/internal/jobs"
	"github.com/jigsmiths/dredge/internal/library"
	"github.com/jigsmiths/dredge/internal/listenbrainz"
	"github.com/jigsmiths/dredge/internal/musicbrainz"
	"github.com/jigsmiths/dredge/internal/navidrome"
	"github.com/jigsmiths/dredge/internal/recs"
	"github.com/jigsmiths/dredge/internal/server"
	"github.com/jigsmiths/dredge/internal/slskd"
)

// startProfiling sends profiles to a Pyroscope server, if there is one, and
// returns the function that stops it.
func startProfiling(addr string) func() {
	if addr == "" {
		return func() {}
	}
	p, err := pyroscope.Start(pyroscope.Config{
		ApplicationName: "dredge",
		ServerAddress:   addr,
		ProfileTypes: []pyroscope.ProfileType{
			pyroscope.ProfileCPU,
			pyroscope.ProfileAllocObjects,
			pyroscope.ProfileAllocSpace,
			pyroscope.ProfileInuseObjects,
			pyroscope.ProfileInuseSpace,
			pyroscope.ProfileGoroutines,
		},
	})
	if err != nil {
		slog.Error("failed to start pyroscope", "err", err)
		return func() {}
	}
	return func() { _ = p.Stop() }
}

func serve(ctx context.Context, e *env) error {
	cfg := e.cfg
	if err := requireMusicDir(cfg.MusicDir); err != nil {
		return err
	}
	defer startProfiling(cfg.PyroscopeServerAddress)()

	d, err := e.open(cfg)
	if err != nil {
		return err
	}
	defer d.close()

	layout := library.Layout{Root: cfg.MusicDir, SinglesDir: cfg.SinglesDir}
	dz := deezer.New("", nil)
	mb := musicbrainz.New("", nil)
	var tops artistTops = deezerTops{links: mb, tops: dz}
	var lookup jobs.Lookup = dz
	if cfg.ListenBrainzToken != "" {
		lb := listenbrainz.New("", nil)
		lb.Token = cfg.ListenBrainzToken
		tops = lb
		lookup = songLookup{finder: lb, recordings: mb, fallback: dz}
	}
	deps := jobs.Deps{
		Spotify: d.spotify, ListenBrainz: d.listenbrainz, Mixes: recs.Mixes{DB: d.conn}, Search: d.search, Source: d.source, Library: d.index, Details: d.details,
		Lookup: lookup, Session: d.session,
		Layout: layout, Workers: cfg.Workers, Jobs: cfg.Jobs, WantEvery: cfg.WantEvery, SoulseekQueue: cfg.SoulseekQueue,
	}
	switch on, partly := cfg.Soulseek(); {
	case on:
		deps.Soulseek = slskd.New(cfg.SlskdURL, cfg.SlskdAPIKey, cfg.SlskdDir, nil)
		slog.Info("wanted tracks are also looked for on Soulseek", "slskd", cfg.SlskdURL)
	case partly:
		slog.Warn("Soulseek is off: set DREDGE_SLSKD_URL, DREDGE_SLSKD_API_KEY and DREDGE_SLSKD_DIR together")
	}
	mgr := jobs.NewManager(jobs.NewStore(d.conn), deps)
	runCtx, stopJobs := context.WithCancel(ctx)
	jobsDone := make(chan struct{})
	go func() {
		defer close(jobsDone)
		if err := mgr.Run(runCtx); err != nil {
			slog.Error("job runner stopped", "err", err)
		}
	}()
	defer func() { stopJobs(); <-jobsDone }()

	recOpt := recs.Options{
		DB: d.conn, Jobs: mgr, ListenBrainz: d.listeners, Secret: cfg.SecretKey, NoAPIKey: cfg.APIKey == "", Layout: layout,
		Catalogue: catalogue{artistTops: tops, releases: mb, ranks: &restingRanks{albumRanks: dz}}, Library: d.index,
	}
	if cfg.NavidromeURL != "" {
		nd := navidrome.New(cfg.NavidromeURL, nil)
		recOpt.Login = func(ctx context.Context, user, password string) (recs.Session, error) {
			return nd.Login(ctx, user, password)
		}
	}
	rec := recs.New(recOpt)
	if why := rec.Ready(); why != "" {
		slog.Info("recommendation playlists are off", "to turn them on", why)
	}
	recsDone := make(chan struct{})
	go func() { defer close(recsDone); rec.Run(runCtx) }()
	defer func() { stopJobs(); <-recsDone }()

	srv := &http.Server{
		Addr: ":" + cfg.Port,
		Handler: server.New(server.Options{
			Jobs:    mgr,
			Recs:    rec,
			Search:  d.search,
			Lyrics:  d.lyrics,
			APIKey:  cfg.APIKey,
			Version: version,
			Scan:    func(ctx context.Context) (library.ScanStats, error) { return d.index.Scan(ctx, layout) },
		}),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	serveErr := make(chan error, 1)
	go func() {
		slog.Info("server listening", "port", cfg.Port)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErr <- err
		}
	}()

	select {
	case err := <-serveErr:
		return err
	case <-ctx.Done():
	}

	slog.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}
