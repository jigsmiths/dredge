package jobs

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

const (
	maxEvents    = 500
	maxEventJobs = 50
)

type Event struct {
	Seq     int       `json:"seq"`
	At      time.Time `json:"at"`
	Title   string    `json:"title,omitempty"`
	Msg     string    `json:"msg"`
	Problem bool      `json:"problem,omitempty"`
}

type eventLog struct {
	mu              sync.Mutex
	jobs            map[int64][]Event
	next            map[int64]int
	jobsOldestFirst []int64
}

func (l *eventLog) add(job int64, e Event) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.jobs == nil {
		l.jobs, l.next = map[int64][]Event{}, map[int64]int{}
	}
	if _, ok := l.jobs[job]; !ok {
		l.jobsOldestFirst = append(l.jobsOldestFirst, job)
		if len(l.jobsOldestFirst) > maxEventJobs {
			oldest := l.jobsOldestFirst[0]
			delete(l.jobs, oldest)
			delete(l.next, oldest)
			l.jobsOldestFirst = l.jobsOldestFirst[1:]
		}
	}
	l.next[job]++
	e.Seq = l.next[job]
	es := append(l.jobs[job], e)
	if len(es) > maxEvents {
		es = es[len(es)-maxEvents:]
	}
	l.jobs[job] = es
}

func (l *eventLog) after(job int64, seq int) []Event {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []Event
	for _, e := range l.jobs[job] {
		if e.Seq > seq {
			out = append(out, e)
		}
	}
	return out
}

const recentEvents = 3

type Activity struct {
	Downloading []Track `json:"downloading"`
	Recent      []Event `json:"recent"`
}

func (m *Manager) Activity(ctx context.Context, job int64) Activity {
	a := Activity{Downloading: []Track{}, Recent: m.events.last(job, recentEvents)}
	ts, err := m.Tracks(ctx, job)
	if err != nil {
		slog.Error("listing a job's tracks", "job", job, "err", err)
		return a
	}
	m.Live(job, ts)
	for _, t := range ts {
		if t.Status == TrackDownloading {
			a.Downloading = append(a.Downloading, t)
		}
	}
	return a
}

func (l *eventLog) last(job int64, n int) []Event {
	l.mu.Lock()
	defer l.mu.Unlock()
	es := l.jobs[job]
	return append([]Event{}, es[max(0, len(es)-n):]...)
}

func (m *Manager) noteJob(job int64, msg string, problem bool) {
	m.events.add(job, Event{At: time.Now(), Msg: msg, Problem: problem})
}

func (m *Manager) noteTrack(job int64, title, msg string, problem bool) {
	m.events.add(job, Event{At: time.Now(), Title: title, Msg: msg, Problem: problem})
}

func (m *Manager) Events(job int64, afterSeq int) []Event {
	return m.events.after(job, afterSeq)
}
