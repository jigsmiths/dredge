package monochrome

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"strconv"
	"testing"
)

// cutThenServe aborts the first request after cut bytes, then honours Range.
func cutThenServe(body []byte, cut int, ranges *[]string) func(http.ResponseWriter, *http.Request) {
	first := true
	return func(w http.ResponseWriter, r *http.Request) {
		rng := r.Header.Get("Range")
		*ranges = append(*ranges, rng)
		if rng == "" {
			w.Header().Set("Content-Length", strconv.Itoa(len(body)))
			if first {
				first = false
				_, _ = w.Write(body[:cut])
				w.(http.Flusher).Flush()
				panic(http.ErrAbortHandler)
			}
			_, _ = w.Write(body)
			return
		}
		var from int
		if _, err := fmt.Sscanf(rng, "bytes=%d-", &from); err != nil {
			http.Error(w, "bad range", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", from, len(body)-1, len(body)))
		w.Header().Set("Content-Length", strconv.Itoa(len(body)-from))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(body[from:])
	}
}

func TestDownloadResumesAfterAConnectionDrop(t *testing.T) {
	f := newFake(t)
	var ranges []string
	f.track = cutThenServe(flacBytes, 600, &ranges)
	var buf bytes.Buffer
	n, err := f.client().Download(context.Background(), Track{ID: "1"}, &buf)
	if err != nil || n != int64(len(flacBytes)) || !bytes.Equal(buf.Bytes(), flacBytes) {
		t.Fatalf("n=%d err=%v equal=%v", n, err, bytes.Equal(buf.Bytes(), flacBytes))
	}
	if len(ranges) != 2 || ranges[1] != "bytes=600-" {
		t.Errorf("ranges = %q, want a resume from byte 600", ranges)
	}
}

func dropping(body []byte, bytesPerResponse int, ranges *[]string, statusForResume func(nth int) int) func(http.ResponseWriter, *http.Request) {
	resumes := 0
	return func(w http.ResponseWriter, r *http.Request) {
		rng := r.Header.Get("Range")
		*ranges = append(*ranges, rng)
		from := 0
		if rng != "" {
			resumes++
			if s := statusForResume(resumes); s != http.StatusPartialContent {
				w.WriteHeader(s)
				return
			}
			_, _ = fmt.Sscanf(rng, "bytes=%d-", &from)
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", from, len(body)-1, len(body)))
			w.Header().Set("Content-Length", strconv.Itoa(len(body)-from))
			w.WriteHeader(http.StatusPartialContent)
		} else {
			w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		}
		end := min(from+bytesPerResponse, len(body))
		_, _ = w.Write(body[from:end])
		if end < len(body) {
			w.(http.Flusher).Flush()
			panic(http.ErrAbortHandler)
		}
	}
}

func partial(int) int { return http.StatusPartialContent }

func TestADownloadThatKeepsMovingSurvivesMoreDropsThanTheCap(t *testing.T) {
	f := newFake(t)
	var ranges []string
	f.track = dropping(flacBytes, 100, &ranges, partial)
	var buf bytes.Buffer
	n, err := f.client().Download(context.Background(), Track{ID: "1"}, &buf)
	if err != nil || !bytes.Equal(buf.Bytes(), flacBytes) {
		t.Fatalf("n=%d err=%v after %d requests", n, err, len(ranges))
	}
	if len(ranges) <= maxResumesWithoutProgress+1 {
		t.Fatalf("only %d requests; the test needs more drops than the cap of %d", len(ranges), maxResumesWithoutProgress)
	}
}

func TestADownloadThatStopsMovingGivesUpAfterTheCap(t *testing.T) {
	f := newFake(t)
	var ranges []string
	first := true
	f.track = func(w http.ResponseWriter, r *http.Request) {
		ranges = append(ranges, r.Header.Get("Range"))
		w.Header().Set("Content-Length", strconv.Itoa(len(flacBytes)))
		if first {
			first = false
			_, _ = w.Write(flacBytes[:600])
		} else {
			w.Header().Set("Content-Range", fmt.Sprintf("bytes 600-%d/%d", len(flacBytes)-1, len(flacBytes)))
			w.WriteHeader(http.StatusPartialContent)
		}
		w.(http.Flusher).Flush()
		panic(http.ErrAbortHandler)
	}
	_, err := f.client().Download(context.Background(), Track{ID: "1"}, &bytes.Buffer{})
	if err == nil {
		t.Fatal("a download stuck at byte 600 succeeded")
	}
	if got, want := len(ranges), 1+maxResumesWithoutProgress; got != want {
		t.Errorf("made %d requests, want %d: one, then %d resumes that got nowhere", got, want, maxResumesWithoutProgress)
	}
}

func TestA502OnResumeIsRetried(t *testing.T) {
	f := newFake(t)
	var ranges []string
	f.track = dropping(flacBytes, 600, &ranges, func(i int) int {
		if i <= 2 {
			return http.StatusBadGateway
		}
		return http.StatusPartialContent
	})
	var buf bytes.Buffer
	_, err := f.client().Download(context.Background(), Track{ID: "1"}, &buf)
	if err != nil || !bytes.Equal(buf.Bytes(), flacBytes) {
		t.Fatalf("err=%v ranges=%q", err, ranges)
	}
}

func TestA502OnResumeThatLastsFailsTheDownload(t *testing.T) {
	f := newFake(t)
	var ranges []string
	f.track = dropping(flacBytes, 600, &ranges, func(int) int { return http.StatusBadGateway })
	_, err := f.client().Download(context.Background(), Track{ID: "1"}, &bytes.Buffer{})
	if err == nil {
		t.Fatal("a resume refused every time succeeded")
	}
	if got, want := len(ranges), 1+resumeTries; got != want {
		t.Errorf("made %d requests, want the first and %d resume tries", got, resumeTries)
	}
}

func TestEachDropIsReported(t *testing.T) {
	f := newFake(t)
	var ranges []string
	f.track = dropping(flacBytes, 600, &ranges, partial)
	var drops []int64
	ctx := WithDrops(context.Background(), func(at, total int64, _ error) { drops = append(drops, at) })
	if _, err := f.client().Download(ctx, Track{ID: "1"}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if len(drops) != 1 || drops[0] != 600 {
		t.Errorf("drops reported at %v, want [600]", drops)
	}
}

func TestDownloadFailsWhenTheServerIgnoresRange(t *testing.T) {
	f := newFake(t)
	first := true
	f.track = func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", strconv.Itoa(len(flacBytes)))
		if first {
			first = false
			_, _ = w.Write(flacBytes[:600])
			w.(http.Flusher).Flush()
			panic(http.ErrAbortHandler)
		}
		_, _ = w.Write(flacBytes) // 200 from the start, ignoring Range
	}
	var buf bytes.Buffer
	_, err := f.client().Download(context.Background(), Track{ID: "1"}, &buf)
	if err == nil {
		t.Fatalf("want an error when a resume restarts from zero, got %d bytes", buf.Len())
	}
}
