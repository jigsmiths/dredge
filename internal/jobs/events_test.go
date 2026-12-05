package jobs

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

func TestEventsAfterASeqReturnOnlyTheNewerOnes(t *testing.T) {
	r := newRig(t)
	for i := range 3 {
		r.m.noteJob(7, fmt.Sprintf("line %d", i), false)
	}
	all := r.m.Events(7, 0)
	if len(all) != 3 || all[0].Msg != "line 0" || all[2].Seq <= all[0].Seq {
		t.Fatalf("events = %+v", all)
	}
	if got := r.m.Events(7, all[1].Seq); len(got) != 1 || got[0].Msg != "line 2" {
		t.Errorf("after the second = %+v", got)
	}
	if got := r.m.Events(8, 0); len(got) != 0 {
		t.Errorf("another job has events %+v", got)
	}
}

func TestAJobKeepsOnlyItsLatestEvents(t *testing.T) {
	r := newRig(t)
	for i := range maxEvents + 10 {
		r.m.noteJob(1, fmt.Sprintf("line %d", i), false)
	}
	got := r.m.Events(1, 0)
	if len(got) != maxEvents || got[0].Msg != "line 10" {
		t.Errorf("kept %d events from %q", len(got), got[0].Msg)
	}
}

func TestOnlyTheLatestJobsKeepEvents(t *testing.T) {
	r := newRig(t)
	for id := range int64(maxEventJobs + 1) {
		r.m.noteJob(id+1, "hello", false)
	}
	if got := r.m.Events(1, 0); len(got) != 0 {
		t.Errorf("the oldest job still has %+v", got)
	}
	if got := r.m.Events(maxEventJobs+1, 0); len(got) != 1 {
		t.Errorf("the newest job has %+v", got)
	}
}

func TestActivityShowsTheDownloadsInFlightAndTheLatestLines(t *testing.T) {
	r := newRig(t)
	r.src.stall = make(chan struct{})
	r.src.started = make(chan string, 4)
	r.start()
	j := r.submit(plID2)
	<-r.src.started
	r.waitFor(j.ID, Running)

	a := r.m.Activity(context.Background(), j.ID)
	if len(a.Downloading) != 1 || a.Downloading[0].Title != "Barracuda" || a.Downloading[0].BytesDone != 10 || a.Downloading[0].BytesTotal != 100 {
		t.Errorf("downloading = %+v", a.Downloading)
	}
	seen := false
	for _, e := range a.Recent {
		seen = seen || e.Title == "Barracuda" && e.Msg == "started"
	}
	if !seen || len(a.Recent) > recentEvents {
		t.Errorf("recent = %+v", a.Recent)
	}
	close(r.src.stall)
	r.waitFor(j.ID, Done, Partial)
	if a := r.m.Activity(context.Background(), j.ID); len(a.Downloading) != 0 {
		t.Errorf("a finished job is downloading %+v", a.Downloading)
	}
}

func TestARunningJobLogsWhatHappenedToEachTrack(t *testing.T) {
	r := newRig(t)
	r.start()
	j := r.submit(plID)
	r.waitFor(j.ID, Partial, Done)

	var lines []string
	for _, e := range r.m.Events(j.ID, 0) {
		lines = append(lines, e.Title+"|"+e.Msg)
	}
	all := strings.Join(lines, "\n")
	for _, want := range []string{"Barracuda|started", "Barracuda|downloaded", "|finished"} {
		if !strings.Contains(all, want) {
			t.Errorf("the log lacks %q:\n%s", want, all)
		}
	}
	if got := r.m.Events(j.ID, 1<<30); len(got) != 0 {
		t.Errorf("events after the last = %+v", got)
	}
}
