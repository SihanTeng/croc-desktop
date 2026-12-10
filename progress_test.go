package main

import (
	"sync"
	"testing"
	"time"

	"github.com/schollz/croc/v11/src/croc"
)

type progressSink struct {
	mu     sync.Mutex
	events []croc.ProgressEvent
}

func (s *progressSink) add(e croc.ProgressEvent) {
	s.mu.Lock()
	s.events = append(s.events, e)
	s.mu.Unlock()
}

func (s *progressSink) snapshot() []croc.ProgressEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]croc.ProgressEvent(nil), s.events...)
}

func TestProgressThrottle(t *testing.T) {
	sink := &progressSink{}
	p := newProgressThrottle(sink.add)
	p.interval = 50 * time.Millisecond
	ev := func(done int64) croc.ProgressEvent {
		return croc.ProgressEvent{Filename: "a", BytesDone: done, BytesTotal: 1000, FilesTotal: 2}
	}

	// the first update of a file always goes through; a burst is held back
	for i := int64(1); i <= 100; i++ {
		p.offer(ev(i))
	}
	if got := sink.snapshot(); len(got) != 1 || got[0].BytesDone != 1 {
		t.Fatalf("burst should emit only the first update, got %+v", got)
	}
	// the latest held-back update is delivered once the interval passes
	time.Sleep(120 * time.Millisecond)
	got := sink.snapshot()
	if len(got) != 2 || got[1].BytesDone != 100 {
		t.Fatalf("trailing update missing: %+v", got)
	}

	// a late report from a slower worker never moves the bar back
	p.offer(ev(50))
	time.Sleep(120 * time.Millisecond)
	if got := sink.snapshot(); len(got) != 2 {
		t.Fatalf("backwards update was emitted: %+v", got)
	}

	// completion and a new file are always emitted immediately
	p.offer(ev(1000))
	p.offer(croc.ProgressEvent{Filename: "b", BytesDone: 1, BytesTotal: 10, FilesDone: 1, FilesTotal: 2})
	got = sink.snapshot()
	if len(got) != 4 || got[2].BytesDone != 1000 || got[3].Filename != "b" {
		t.Fatalf("final/new-file updates not immediate: %+v", got)
	}

	// after close nothing gets through, including held-back updates
	p.offer(croc.ProgressEvent{Filename: "b", BytesDone: 2, BytesTotal: 10, FilesDone: 1, FilesTotal: 2})
	p.close()
	p.offer(croc.ProgressEvent{Filename: "b", BytesDone: 3, BytesTotal: 10, FilesDone: 1, FilesTotal: 2})
	time.Sleep(120 * time.Millisecond)
	if got := sink.snapshot(); len(got) != 4 {
		t.Fatalf("updates after close: %+v", got)
	}

	// reset opens it for the next transfer
	p.reset()
	p.offer(ev(5))
	if got := sink.snapshot(); len(got) != 5 {
		t.Fatalf("reset did not reopen the throttle: %+v", got)
	}
}
