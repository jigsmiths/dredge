// Package source turns a link from any supported service into the tracks it
// lists.
package source

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/jigsmiths/dredge/internal/listenbrainz"
	"github.com/jigsmiths/dredge/internal/spotify"
)

type Service string

const (
	Spotify      Service = "spotify"
	ListenBrainz Service = "listenbrainz"
)

// Ref is a parsed link. A ListenBrainz one is always a playlist.
type Ref struct {
	Service Service
	Kind    spotify.Kind
	ID      string
}

// Parse accepts what spotify.ParseURL does, and ListenBrainz playlist links.
func Parse(link string) (Ref, error) {
	link = strings.TrimSpace(link)
	if listenbrainz.IsLink(link) {
		id, err := listenbrainz.ParseURL(link)
		if err != nil {
			return Ref{}, err
		}
		return Ref{ListenBrainz, spotify.KindPlaylist, id}, nil
	}
	if u, err := url.Parse(link); !strings.HasPrefix(link, "spotify:") && (err != nil || u.Host != "open.spotify.com") {
		return Ref{}, fmt.Errorf("not a Spotify or ListenBrainz link: %q", link)
	}
	ref, err := spotify.ParseURL(link)
	if err != nil {
		return Ref{}, err
	}
	return Ref{Spotify, ref.Kind, ref.ID}, nil
}

// URL is the one spelling of the link, so the same link is the same job.
func (r Ref) URL() string {
	if r.Service == ListenBrainz {
		return listenbrainz.URL(r.ID)
	}
	return "https://open.spotify.com/" + string(r.Kind) + "/" + r.ID
}

type SpotifyFetcher interface {
	Fetch(ctx context.Context, ref spotify.Ref) (*spotify.Collection, error)
}

type ListenBrainzFetcher interface {
	Playlist(ctx context.Context, id string) (*listenbrainz.Playlist, error)
}

type Fetchers struct {
	Spotify      SpotifyFetcher
	ListenBrainz ListenBrainzFetcher
}

func (f Fetchers) Fetch(ctx context.Context, ref Ref) (*spotify.Collection, error) {
	switch {
	case ref.Service == ListenBrainz && f.ListenBrainz != nil:
		p, err := f.ListenBrainz.Playlist(ctx, ref.ID)
		if err != nil {
			return nil, err
		}
		return &spotify.Collection{Kind: spotify.KindPlaylist, Name: p.Name, Tracks: p.Tracks, Skipped: p.Skipped}, nil
	case ref.Service == Spotify && f.Spotify != nil:
		return f.Spotify.Fetch(ctx, spotify.Ref{Kind: ref.Kind, ID: ref.ID})
	}
	return nil, fmt.Errorf("no client for %s links", ref.Service)
}
