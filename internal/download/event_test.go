package download

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jigsmiths/dredge/internal/monochrome"
	"github.com/jigsmiths/dredge/internal/resolve"
)

func collect(opt *Options) *[]Event {
	var got []Event
	opt.Event = func(e Event) { got = append(got, e) }
	return &got
}

func messages(es []Event) string {
	var out []string
	for _, e := range es {
		out = append(out, e.Msg)
	}
	return strings.Join(out, "\n")
}

func TestARetriedTrackReportsEachAttemptAndHowItEnded(t *testing.T) {
	opt, _ := setup(t)
	got := collect(&opt)
	var calls atomic.Int32
	src := &fakeSource{stocked: map[string]bool{"I": true}, body: func(w io.Writer) error {
		if calls.Add(1) == 1 {
			return errors.New("stream reset")
		}
		_, err := w.Write(flacFile())
		return err
	}}
	Run(context.Background(), []resolve.Item{need("I", "Barracuda", "Heart")}, src, &fakeRecorder{}, opt)

	all := messages(*got)
	for _, want := range []string{"started", "attempt 1 of 3 failed: stream reset", "downloaded"} {
		if !strings.Contains(all, want) {
			t.Errorf("events lack %q:\n%s", want, all)
		}
	}
	for _, e := range *got {
		if e.Item.Track.Title != "Barracuda" {
			t.Errorf("event %q is for %q", e.Msg, e.Item.Track.Title)
		}
	}
	if failed := (*got)[1]; !failed.Problem {
		t.Errorf("the failed attempt %q is not marked as a problem", failed.Msg)
	}
}

func TestARateLimitIsReportedWithTheWait(t *testing.T) {
	opt, _ := setup(t)
	got := collect(&opt)
	opt.RateWait = func(int, time.Duration) time.Duration { return 50 * time.Millisecond }
	var calls atomic.Int32
	src := &fakeSource{stocked: map[string]bool{"I": true}, body: func(w io.Writer) error {
		if calls.Add(1) == 1 {
			return &monochrome.RateLimited{}
		}
		_, err := w.Write(flacFile())
		return err
	}}
	Run(context.Background(), []resolve.Item{need("I", "Barracuda", "Heart")}, src, &fakeRecorder{}, opt)

	if all := messages(*got); !strings.Contains(all, "rate limited, waiting 50ms") {
		t.Errorf("events lack the rate limit:\n%s", all)
	}
}

func TestADroppedConnectionIsReportedWithHowFarItGot(t *testing.T) {
	opt, _ := setup(t)
	got := collect(&opt)
	src := &fakeSource{stocked: map[string]bool{"I": true}, dropsAt: []int64{39_600_000}}
	Run(context.Background(), []resolve.Item{need("I", "All Too Well", "Taylor Swift")}, src, &fakeRecorder{}, opt)
	if all := messages(*got); !strings.Contains(all, "connection dropped at 39.6 MB of 177.0 MB, resuming") {
		t.Errorf("events lack the drop:\n%s", all)
	}
}

func TestATrackTheCatalogueLacksIsReported(t *testing.T) {
	opt, _ := setup(t)
	got := collect(&opt)
	Run(context.Background(), []resolve.Item{need("Z", "Nope", "X")}, &fakeSource{}, &fakeRecorder{}, opt)
	if all := messages(*got); !strings.Contains(all, "not stocked") {
		t.Errorf("events lack the outcome:\n%s", all)
	}
}

func TestAGatewayOutageLongerThanTheAttemptsIsWaitedOut(t *testing.T) {
	opt, root := setup(t)
	var calls atomic.Int32
	src := &fakeSource{stocked: map[string]bool{"I": true}, body: func(w io.Writer) error {
		if calls.Add(1) <= maxGatewayRetries {
			return &monochrome.Unavailable{Status: 502}
		}
		_, err := w.Write(flacFile())
		return err
	}}
	res := Run(context.Background(), []resolve.Item{need("I", "Barracuda", "Heart")}, src, &fakeRecorder{}, opt)
	if res[0].Outcome != Downloaded || res[0].Err != nil {
		t.Fatalf("result = %+v, want it downloaded once the gateway recovered", res[0])
	}
	if len(files(t, root)) != 1 {
		t.Errorf("files = %v", files(t, root))
	}
}

func TestAGatewayThatNeverRecoversFailsTheTrack(t *testing.T) {
	opt, _ := setup(t)
	var calls atomic.Int32
	src := &fakeSource{stocked: map[string]bool{"I": true}, body: func(io.Writer) error {
		calls.Add(1)
		return &monochrome.Unavailable{Status: 502}
	}}
	res := Run(context.Background(), []resolve.Item{need("I", "Barracuda", "Heart")}, src, &fakeRecorder{}, opt)
	if res[0].Outcome != Failed {
		t.Fatalf("outcome = %v, want failed", res[0].Outcome)
	}
	if got, want := int(calls.Load()), maxGatewayRetries+DefaultAttempts; got != want {
		t.Errorf("made %d attempts, want %d", got, want)
	}
}
