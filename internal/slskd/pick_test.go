package slskd

import (
	"context"
	"errors"
	"testing"

	"github.com/jigsmiths/dredge/internal/track"
)

var wedding = track.Track{Title: "Stop The Wedding!", Artists: []string{"Ashe"}, DurationMS: 198000}

func n(v int) *int { return &v }

func flac(name string, secs int) File {
	return File{Filename: name, Size: 30 << 20, Extension: "flac", Length: n(secs), BitDepth: n(16), SampleRate: n(44100)}
}

func mp3(name string, secs, kbps int, variable bool) File {
	return File{Filename: name, Size: 8 << 20, Extension: "mp3", Length: n(secs), BitRate: n(kbps), IsVariableBitRate: &variable}
}

func TestPickKeepsOnlyFilesThatAreTheTrack(t *testing.T) {
	cases := []struct {
		name string
		file File
		keep bool
	}{
		{"artist folder and plain title", flac(`Music\Ashe\Stop The Wedding!\01 Stop The Wedding!.flac`, 198), true},
		{"artist in the file name", flac(`Downloads\new\Ashe - Stop The Wedding!.flac`, 198), true},
		{"number, artist and title", flac(`Music\Singles\01 - Ashe - Stop the Wedding.flac`, 197), true},
		{"24-bit", func() File {
			f := flac(`Ashe\Stop The Wedding!.flac`, 198)
			f.BitDepth, f.SampleRate = n(24), n(96000)
			return f
		}(), true},
		{"no bit depth reported", func() File {
			f := flac(`Ashe\Stop The Wedding!.flac`, 198)
			f.BitDepth, f.SampleRate = nil, nil
			return f
		}(), true},
		{"length off by more than 5s", flac(`Ashe\Stop The Wedding!.flac`, 210), false},
		{"no length reported", func() File { f := flac(`Ashe\Stop The Wedding!.flac`, 198); f.Length = nil; return f }(), false},
		{"MP3 that reports no bitrate", File{Filename: `Ashe\Stop The Wedding!.mp3`, Extension: "mp3", Length: n(198)}, false},
		{"320 kbps MP3", mp3(`Ashe\Stop The Wedding!.mp3`, 198, 320, false), true},
		{"V0 MP3", mp3(`Ashe\Stop The Wedding!.mp3`, 198, 245, true), true},
		{"256 kbps MP3", mp3(`Ashe\Stop The Wedding!.mp3`, 198, 256, false), false},
		{"V2 MP3", mp3(`Ashe\Stop The Wedding!.mp3`, 198, 190, true), false},
		{"128 kbps MP3", mp3(`Ashe\Stop The Wedding!.mp3`, 198, 128, false), false},
		{"320 kbps MP3 of the wrong length", mp3(`Ashe\Stop The Wedding!.mp3`, 230, 320, false), false},
		{"320 kbps MP3 of another title", mp3(`Ashe\Moral of the Story.mp3`, 198, 320, false), false},
		{"an AAC file", File{Filename: `Ashe\Stop The Wedding!.m4a`, Extension: "m4a", Length: n(198), BitRate: n(320)}, false},
		{"locked", func() File { f := flac(`Ashe\Stop The Wedding!.flac`, 198); f.IsLocked = true; return f }(), false},
		{"8-bit", func() File { f := flac(`Ashe\Stop The Wedding!.flac`, 198); f.BitDepth = n(8); return f }(), false},
		{"low sample rate", func() File { f := flac(`Ashe\Stop The Wedding!.flac`, 198); f.SampleRate = n(22050); return f }(), false},
		{"another artist", flac(`Karaoke\Sing2Piano\Stop The Wedding!.flac`, 198), false},
		{"a karaoke version", flac(`Ashe\Stop The Wedding! (Karaoke Version).flac`, 198), false},
		{"a live version", flac(`Ashe\Stop The Wedding! - Live.flac`, 198), false},
		{"a demo", flac(`Ashe\Stop The Wedding! (Original Piano Demo).flac`, 198), false},
		{"artist only as part of a word", flac(`Ashes\Stop The Wedding!.flac`, 198), false},
	}
	for _, c := range cases {
		got := Pick(wedding, []Response{{Username: "u", Files: []File{c.file}}})
		if (len(got) == 1) != c.keep {
			t.Errorf("%s: kept = %v, want %v", c.name, len(got) == 1, c.keep)
		}
	}
}

func TestPickAsksTheReadiestUserFirst(t *testing.T) {
	f := flac(`Ashe\Stop The Wedding!.flac`, 198)
	got := Pick(wedding, []Response{
		{Username: "queued", Files: []File{f}, QueueLength: 5, UploadSpeed: 9_000_000},
		{Username: "slow", Files: []File{f}, HasFreeUploadSlot: true, UploadSpeed: 100_000},
		{Username: "fast", Files: []File{f}, HasFreeUploadSlot: true, UploadSpeed: 5_000_000},
		{Username: "short queue", Files: []File{f}, QueueLength: 1},
	})
	var order []string
	for _, c := range got {
		order = append(order, c.Username)
	}
	want := []string{"fast", "slow", "short queue", "queued"}
	if len(order) != len(want) {
		t.Fatalf("order = %q, want %q", order, want)
	}
	for i := range want {
		if order[i] != want[i] {
			t.Fatalf("order = %q, want %q", order, want)
		}
	}
}

func TestPickAsksForAFLACBeforeAnyMP3(t *testing.T) {
	got := Pick(wedding, []Response{
		{Username: "mp3", Files: []File{mp3(`Ashe\Stop The Wedding!.mp3`, 198, 320, false)}, HasFreeUploadSlot: true, UploadSpeed: 9_000_000},
		{Username: "flac", Files: []File{flac(`Ashe\Stop The Wedding!.flac`, 198)}, QueueLength: 50},
	})
	if len(got) != 2 || got[0].Username != "flac" || got[1].Username != "mp3" {
		t.Fatalf("order = %v, want the FLAC first", got)
	}
}

func TestWhyNothingFitsCountsWhatSoulseekHad(t *testing.T) {
	bare := File{Filename: `Ashe\Stop The Wedding!.mp3`, Extension: "mp3", Length: n(198)}
	goodMP3OfAnotherSong := mp3(`Ashe\Moral of the Story.mp3`, 198, 320, false)
	cases := []struct {
		name  string
		resps []Response
		want  string
	}{
		{"no answers", nil, "nothing found"},
		{"only MP3", []Response{{Username: "a", Files: []File{bare, bare}}, {Username: "b", Files: []File{bare}}}, "3 files from 2 users, none FLAC, 3 MP3 (3 low bitrate)"},
		{"one file", []Response{{Username: "a", Files: []File{bare}}}, "1 file from 1 user, none FLAC, 1 MP3 (1 low bitrate)"},
		{"a good MP3 of another song", []Response{{Username: "a", Files: []File{goodMP3OfAnotherSong}}}, "1 file from 1 user, none FLAC, 1 MP3"},
		{"FLAC that miss", []Response{{Username: "a", Files: []File{
			flac(`Ashe\Stop The Wedding!.flac`, 230),
			flac(`Ashe\Stop The Wedding!.flac`, 240),
			flac(`Ashe\Moral of the Story.flac`, 198),
			flac(`Other\Stop The Wedding!.flac`, 198),
			bare,
		}}}, "5 files from 1 user, 4 FLAC (2 wrong length, 1 other title, 1 other artist), 1 MP3 (1 low bitrate)"},
	}
	for _, c := range cases {
		if got := Why(wedding, c.resps).String(); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestAMissedFetchSaysWhy(t *testing.T) {
	_, c := newFake(t, nil, []Response{{Username: "u", Files: []File{flac(`Ashe\Moral of the Story.flac`, 201)}}})
	_, err := c.Fetch(context.Background(), wedding, true, nil)
	want := "no FLAC on Soulseek fits: 1 file from 1 user, 1 FLAC (1 other title)"
	if !errors.Is(err, ErrNoFile) || err.Error() != want {
		t.Errorf("Fetch = %v, want ErrNoFile saying %q", err, want)
	}
}
