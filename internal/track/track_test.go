package track

import "testing"

func TestNormTitle(t *testing.T) {
	tests := []struct {
		in, want string
	}{
		{"Barracuda", "barracuda"},
		{"  Spaced   Out ", "spaced out"},
		{"Don't Stop Believin'", "dont stop believin"},
		{"Don’t Stop Believin’", "dont stop believin"},
		{"Mr. Brightside", "mr brightside"},
		{"Rock & Roll", "rock and roll"},
		{"Beyoncé", "beyonce"},
		{"Jamaican (Bam Bam)", "jamaican bam bam"},

		{"Crazy On You - 2004 Remaster", "crazy on you"},
		{"Crazy On You - Remastered 2004", "crazy on you"},
		{"Crazy On You (Remastered 2004)", "crazy on you"},
		{"Crazy On You [Remastered]", "crazy on you"},
		{"Crazy On You (2011 Remaster)", "crazy on you"},
		{"Hungry Eyes - From \"Dirty Dancing\" Soundtrack", "hungry eyes"},
		{"Danger Zone - From \"Top Gun\" Original Soundtrack", "danger zone"},
		{"Danger Zone (From \"Top Gun\")", "danger zone"},
		{"Danger Zone - From the Vault", "danger zone from the vault"},
		{"Song (feat. Someone)", "song"},
		{"Song (ft. Someone)", "song"},
		{"Song [feat. Someone]", "song"},
		{"Song (with Someone)", "song"},
		{"Song - feat. Someone", "song"},
		{"Paranoid - 2012 - Remaster", "paranoid"},
		{"Rock You Like a Hurricane - 2015 - Remaster", "rock you like a hurricane"},
		{"Wonderwall - Remastered", "wonderwall"},
		{"Purple Rain - 2015 Paisley Park Remaster", "purple rain"},
		{"Purple Rain (2015 Paisley Park Remaster)", "purple rain"},
		{"Behind Blue Eyes - Original Album Version", "behind blue eyes"},
		{"Behind Blue Eyes - Album Version", "behind blue eyes"},
		{"Purple Rain - Live In Syracuse, March 30, 1985 - 2022 Remaster", "purple rain live in syracuse march 30 1985"},
		{"Black Magic Woman - Single Version", "black magic woman single version"},
		{"Song - Live Remastered", "song live remastered"},
		{"Song (Acoustic Remastered)", "song acoustic remastered"},

		{"Barracuda (Live)", "barracuda live"},
		{"Barracuda - Radio Edit", "barracuda radio edit"},
		{"Barracuda (Acoustic)", "barracuda acoustic"},
		{"Barracuda - Remix", "barracuda remix"},
		{"Barracuda (Live) [Remastered]", "barracuda live"},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			if got := NormTitle(tt.in); got != tt.want {
				t.Errorf("NormTitle(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestNormArtist(t *testing.T) {
	tests := []struct {
		in, want string
	}{
		{"Heart", "heart"},
		{"The Beatles", "beatles"},
		{"Tyler, The Creator", "tyler the creator"},
		{"AC/DC", "ac dc"},
		{"Beyoncé", "beyonce"},
		{"Florence + The Machine", "florence the machine"},
		{"  Simon &  Garfunkel ", "simon and garfunkel"},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			if got := NormArtist(tt.in); got != tt.want {
				t.Errorf("NormArtist(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestIsOtherVersion(t *testing.T) {
	for title, want := range map[string]bool{
		"Sexy Boy":                        false,
		"Live Forever":                    false,
		"Levels (Radio Edit)":             false,
		"Starman (2012 Remaster)":         false,
		"Under Pressure (feat. Bowie)":    false,
		"Bohemian Rhapsody (Live Aid)":    true,
		"Save Your Tears (Remix)":         true,
		"Wonderwall - Acoustic":           true,
		"Hey Jude [Instrumental Version]": true,
		"Roar (Karaoke Version)":          true,
		"Shallow - Live From Coachella":   true,
		"Midnight City (Extended Mix)":    true,
		"Missing (Gabry Ponte version)":   true,
		"Despacito - English Version":     true,
		"Hurt (Album Version)":            false,
		"Hurt - Single Version":           false,
		"Hurt (Original Version)":         false,
		"Hurt (Explicit Version)":         false,
		"Hurt (Radio Version)":            false,
		"Hurt (Physical Version)":         false,
		"Hurt (Digital Version)":          false,
		"Hurt (LP Version)":               false,
		"Hurt (CD Version)":               false,
		"Hurt (Live Vinyl Version)":       true,
		"Hurt (2012 Remastered Version)":  false,
		"Love Story (Taylor's Version)":   false,
		"Love Story (Taylor’s Version)":   false,
		"A New Version of Me":             false,
	} {
		if got := IsOtherVersion(title); got != want {
			t.Errorf("IsOtherVersion(%q) = %v, want %v", title, got, want)
		}
	}
}

func TestNormArtistsSkipsBlanks(t *testing.T) {
	got := NormArtists([]string{"Heart", " ", "The Who"})
	want := []string{"heart", "who"}
	if len(got) != len(want) {
		t.Fatalf("NormArtists = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("NormArtists = %v, want %v", got, want)
		}
	}
}
