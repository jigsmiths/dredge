package mp3meta

import (
	"bytes"
	"strings"
	"testing"

	"github.com/dhowden/tag"
)

const (
	frameBytes   = 417
	frameSeconds = 1152.0 / 44100
)

func mp3Of(seconds float64) []byte {
	frames := int(seconds / frameSeconds)
	frame := make([]byte, frameBytes)
	copy(frame, []byte{0xFF, 0xFB, 0x90, 0x00})
	return bytes.Repeat(frame, frames)
}

func withID3v2(audio []byte, body string) []byte {
	size := len(body)
	head := []byte{'I', 'D', '3', 3, 0, 0, byte(size >> 21 & 0x7F), byte(size >> 14 & 0x7F), byte(size >> 7 & 0x7F), byte(size & 0x7F)}
	return append(append(head, body...), audio...)
}

func TestDurationMSIsTheLengthOfTheAudioFrames(t *testing.T) {
	for _, in := range [][]byte{mp3Of(10), withID3v2(mp3Of(10), strings.Repeat("x", 300))} {
		got, err := DurationMS(bytes.NewReader(in))
		if err != nil {
			t.Fatal(err)
		}
		if got < 9900 || got > 10100 {
			t.Errorf("DurationMS = %d, want about 10000", got)
		}
	}
}

func TestDurationMSOfSomethingThatIsNotAnMP3IsAnError(t *testing.T) {
	if got, err := DurationMS(strings.NewReader("not audio at all")); err == nil && got > 0 {
		t.Errorf("DurationMS = %d, want an error or zero", got)
	}
}

func TestRewriteWritesTheTagsAndKeepsTheAudio(t *testing.T) {
	audio := mp3Of(5)
	old := withID3v2(audio, strings.Repeat("o", 200))
	var out bytes.Buffer
	err := Rewrite(bytes.NewReader(old), &out, Tags{
		Title: "Stop The Wedding!", Artists: []string{"Ashe", "Guest"}, Album: "Moral of the Story", AlbumArtist: "Ashe", ISRC: "USAT22604492",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasSuffix(out.Bytes(), audio) {
		t.Error("the audio frames changed")
	}
	if bytes.Contains(out.Bytes(), []byte("ooooo")) {
		t.Error("the old tag is still there")
	}
	m, err := tag.ReadFrom(bytes.NewReader(out.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if m.Title() != "Stop The Wedding!" || m.Artist() != "Ashe, Guest" || m.Album() != "Moral of the Story" || m.AlbumArtist() != "Ashe" {
		t.Errorf("tags = %q %q %q %q", m.Title(), m.Artist(), m.Album(), m.AlbumArtist())
	}
	if got, _ := m.Raw()["TSRC"].(string); got != "USAT22604492" {
		t.Errorf("ISRC = %q", got)
	}
}

func TestRewriteOfAFileWithNoTagStillTagsIt(t *testing.T) {
	var out bytes.Buffer
	if err := Rewrite(bytes.NewReader(mp3Of(2)), &out, Tags{Title: "Song", Artists: []string{"A"}}); err != nil {
		t.Fatal(err)
	}
	m, err := tag.ReadFrom(bytes.NewReader(out.Bytes()))
	if err != nil || m.Title() != "Song" {
		t.Fatalf("ReadFrom = %v %v", m, err)
	}
}
