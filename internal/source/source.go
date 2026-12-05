package source

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/jigsmiths/dredge/internal/listenbrainz"
	"github.com/jigsmiths/dredge/internal/spotify"
	"github.com/jigsmiths/dredge/internal/track"
)

type Service string

const (
	Spotify      Service = "spotify"
	ListenBrainz Service = "listenbrainz"
	// Mix is a playlist dredge put together itself and stored.
	Mix Service = "mix"
)

const mixPrefix = "dredge:mix/"

var mixIDRe = regexp.MustCompile(`^[1-9][0-9]*$`)

type Kind string

const (
	Playlist Kind = "playlist"
	Album    Kind = "album"
	Track    Kind = "track"
)

type Ref struct {
	Service Service
	Kind    Kind
	ID      string
}

type Collection struct {
	Kind    Kind
	Name    string
	Tracks  []track.Track
	Skipped int
}

func Parse(link string) (Ref, error) {
	link = strings.TrimSpace(link)
	if id, ok := strings.CutPrefix(link, mixPrefix); ok {
		if !mixIDRe.MatchString(id) {
			return Ref{}, fmt.Errorf("invalid mix id %q", id)
		}
		return Ref{Mix, Playlist, id}, nil
	}
	if listenbrainz.IsLink(link) {
		id, err := listenbrainz.ParseURL(link)
		if err != nil {
			return Ref{}, err
		}
		return Ref{ListenBrainz, Playlist, id}, nil
	}
	if u, err := url.Parse(link); !strings.HasPrefix(link, "spotify:") && (err != nil || u.Host != "open.spotify.com") {
		return Ref{}, fmt.Errorf("not a Spotify or ListenBrainz link: %q", link)
	}
	ref, err := spotify.ParseURL(link)
	if err != nil {
		return Ref{}, err
	}
	return Ref{Spotify, Kind(ref.Kind), ref.ID}, nil
}

func (r Ref) Canonical() string {
	switch r.Service {
	case ListenBrainz:
		return listenbrainz.URL(r.ID)
	case Mix:
		return mixPrefix + r.ID
	}
	return "https://open.spotify.com/" + string(r.Kind) + "/" + r.ID
}

func (r Ref) WantsM3U() bool {
	return r.Service == Spotify && r.Kind == Playlist
}

type SpotifyFetcher interface {
	Fetch(ctx context.Context, ref spotify.Ref) (*spotify.Collection, error)
}

type ListenBrainzFetcher interface {
	Playlist(ctx context.Context, id string) (*listenbrainz.Playlist, error)
}

type MixFetcher interface {
	Mix(ctx context.Context, id string) (name string, tracks []track.Track, err error)
}

type Fetchers struct {
	Spotify      SpotifyFetcher
	ListenBrainz ListenBrainzFetcher
	Mixes        MixFetcher
}

func (f Fetchers) Fetch(ctx context.Context, ref Ref) (*Collection, error) {
	switch {
	case ref.Service == Mix && f.Mixes != nil:
		name, tracks, err := f.Mixes.Mix(ctx, ref.ID)
		if err != nil {
			return nil, err
		}
		return &Collection{Kind: Playlist, Name: name, Tracks: tracks}, nil
	case ref.Service == ListenBrainz && f.ListenBrainz != nil:
		p, err := f.ListenBrainz.Playlist(ctx, ref.ID)
		if err != nil {
			return nil, err
		}
		return &Collection{Kind: Playlist, Name: p.Name, Tracks: p.Tracks, Skipped: p.Skipped}, nil
	case ref.Service == Spotify && f.Spotify != nil:
		c, err := f.Spotify.Fetch(ctx, spotify.Ref{Kind: spotify.Kind(ref.Kind), ID: ref.ID})
		if err != nil {
			return nil, err
		}
		return &Collection{Kind: Kind(c.Kind), Name: c.Name, Tracks: c.Tracks, Skipped: c.Skipped}, nil
	}
	return nil, fmt.Errorf("no client for %s links", ref.Service)
}
