package listenbrainz

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/jigsmiths/dredge/internal/track"
)

const radiohead = "a74b1b7f-71a5-4011-9441-d0b5e4122711"

func newTopServer(t *testing.T, reply string) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Header.Get("Authorization") != "Token secret":
			w.WriteHeader(http.StatusUnauthorized)
		case r.URL.Path != "/1/popularity/top-recordings-for-artist/"+radiohead:
			w.WriteHeader(http.StatusNotFound)
		default:
			_, _ = w.Write([]byte(reply))
		}
	}))
	t.Cleanup(srv.Close)
	c := New(srv.URL, srv.Client())
	c.Token = "secret"
	return c
}

func TestArtistTopTracks(t *testing.T) {
	c := newTopServer(t, `[
		{"artist_name":"Radiohead","artists":[{"artist_credit_name":"Radiohead","artist_mbid":"`+radiohead+`","join_phrase":""}],
		 "length":262426,"recording_mbid":"9e2ad5bc-c6f9-40d2-a36f-3122ee2072a3","recording_name":"Karma Police","release_name":"OK Computer","total_listen_count":3890683},
		{"artist_name":"Radiohead & Friend","artists":[{"artist_credit_name":"Radiohead"},{"artist_credit_name":"Friend"}],
		 "length":null,"recording_mbid":"m2","recording_name":"Together","release_name":null},
		{"artist_name":"Radiohead","recording_mbid":"m3","recording_name":"Creep","length":238000}
	]`)
	got, err := c.ArtistTopTracks(context.Background(), radiohead)
	want := []track.Track{
		{Title: "Karma Police", Artists: []string{"Radiohead"}, Album: "OK Computer", DurationMS: 262426, SourceID: "9e2ad5bc-c6f9-40d2-a36f-3122ee2072a3"},
		{Title: "Together", Artists: []string{"Radiohead", "Friend"}, SourceID: "m2"},
		{Title: "Creep", Artists: []string{"Radiohead"}, DurationMS: 238000, SourceID: "m3"},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, %v\nwant %+v", got, err, want)
	}
}

func TestArtistTopTracksKeepsOnlyTheMostPlayed(t *testing.T) {
	var rs []string
	for i := range 60 {
		rs = append(rs, fmt.Sprintf(`{"artist_name":"Radiohead","recording_name":"Song %d","length":1000}`, i))
	}
	c := newTopServer(t, "["+strings.Join(rs, ",")+"]")
	got, err := c.ArtistTopTracks(context.Background(), radiohead)
	if err != nil || len(got) != topLimit || got[0].Title != "Song 0" {
		t.Errorf("%d tracks, %v; want the first %d", len(got), err, topLimit)
	}
}

func TestArtistTopTracksOfAnUnknownArtist(t *testing.T) {
	c := newTopServer(t, "[]")
	if got, err := c.ArtistTopTracks(context.Background(), "unknown"); err != nil || len(got) != 0 {
		t.Errorf("got %+v, %v", got, err)
	}
}

func TestArtistTopTracksSaysWhenTheTokenIsRefused(t *testing.T) {
	c := newTopServer(t, "[]")
	c.Token = "expired"
	if _, err := c.ArtistTopTracks(context.Background(), radiohead); err == nil || !strings.Contains(err.Error(), "token") || strings.Contains(err.Error(), "expired") {
		t.Errorf("err = %v, want one that names the token without printing it", err)
	}
}

func TestTheTokenIsNotSentToLabs(t *testing.T) {
	var auth []string
	labs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = append(auth, r.Header.Get("Authorization"))
		_, _ = w.Write([]byte("[]"))
	}))
	t.Cleanup(labs.Close)
	c := newTopServer(t, "[]")
	c.labs = labs.URL
	if _, err := c.SimilarArtists(context.Background(), radiohead); err != nil || !reflect.DeepEqual(auth, []string{""}) {
		t.Errorf("labs got Authorization %q, %v", auth, err)
	}
}
