package mp3meta

import (
	"bytes"
	"errors"
	"io"
	"strings"

	"github.com/bogem/id3v2/v2"
	"github.com/tcolgate/mp3"
)

const (
	id3HeaderBytes = 10
	id3v1Bytes     = 128
)

type Tags struct {
	Title       string
	Artists     []string
	Album       string
	AlbumArtist string
	ISRC        string
}

func DurationMS(src io.Reader) (int, error) {
	d := mp3.NewDecoder(src)
	var f mp3.Frame
	var skipped int
	var total float64
	for {
		err := d.Decode(&f, &skipped)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return 0, err
		}
		total += f.Duration().Seconds()
	}
	return int(total * 1000), nil
}

func Rewrite(src io.Reader, dst io.Writer, t Tags) error {
	all, err := io.ReadAll(src)
	if err != nil {
		return err
	}
	audio := withoutID3(all)

	tag := id3v2.NewEmptyTag()
	tag.SetDefaultEncoding(id3v2.EncodingUTF8)
	tag.SetTitle(t.Title)
	tag.SetArtist(strings.Join(t.Artists, ", "))
	tag.SetAlbum(t.Album)
	if t.AlbumArtist != "" {
		tag.AddTextFrame("TPE2", id3v2.EncodingUTF8, t.AlbumArtist)
	}
	if t.ISRC != "" {
		tag.AddTextFrame("TSRC", id3v2.EncodingUTF8, t.ISRC)
	}
	if _, err := tag.WriteTo(dst); err != nil {
		return err
	}
	_, err = dst.Write(audio)
	return err
}

func withoutID3(b []byte) []byte {
	if len(b) >= id3HeaderBytes && bytes.HasPrefix(b, []byte("ID3")) {
		size := int(b[6]&0x7F)<<21 | int(b[7]&0x7F)<<14 | int(b[8]&0x7F)<<7 | int(b[9]&0x7F)
		if id3HeaderBytes+size <= len(b) {
			b = b[id3HeaderBytes+size:]
		}
	}
	if len(b) >= id3v1Bytes && bytes.HasPrefix(b[len(b)-id3v1Bytes:], []byte("TAG")) {
		b = b[:len(b)-id3v1Bytes]
	}
	return b
}
