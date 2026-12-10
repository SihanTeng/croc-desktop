package main

import (
	"sync"
	"time"

	"github.com/schollz/croc/v11/src/croc"
)

// progressInterval caps how often transfer progress reaches the UI. croc
// reports every chunk from every data worker, thousands of times a second
// on a fast network, and each report would be a webview event.
const progressInterval = 100 * time.Millisecond

// progressThrottle forwards at most one progress event per interval, always
// forwards a file's first and last update, keeps a file's byte count from
// going backwards when workers report out of order, and delivers the latest
// held-back update once the interval passes.
type progressThrottle struct {
	emit     func(croc.ProgressEvent)
	interval time.Duration

	mu      sync.Mutex
	closed  bool
	last    croc.ProgressEvent
	hasLast bool
	lastAt  time.Time
	pending *croc.ProgressEvent
	timer   *time.Timer
}

func newProgressThrottle(emit func(croc.ProgressEvent)) *progressThrottle {
	return &progressThrottle{emit: emit, interval: progressInterval}
}

// reset opens the throttle for a new transfer.
func (p *progressThrottle) reset() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stopTimerLocked()
	p.closed = false
	p.hasLast = false
	p.pending = nil
	p.lastAt = time.Time{}
}

// close drops held-back and late updates: the transfer has reported its end.
func (p *progressThrottle) close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stopTimerLocked()
	p.closed = true
	p.pending = nil
}

func (p *progressThrottle) stopTimerLocked() {
	if p.timer != nil {
		p.timer.Stop()
		p.timer = nil
	}
}

func sameFile(a, b croc.ProgressEvent) bool {
	return a.Filename == b.Filename && a.FilesDone == b.FilesDone && a.BytesTotal == b.BytesTotal
}

// offer is croc.Hooks.OnProgress. It never blocks on the UI.
func (p *progressThrottle) offer(e croc.ProgressEvent) {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return
	}
	newFile := !p.hasLast || !sameFile(p.last, e)
	if !newFile && e.BytesDone < p.last.BytesDone {
		// a slower worker reporting late; the bar never moves back
		p.mu.Unlock()
		return
	}
	now := time.Now()
	finished := e.BytesTotal > 0 && e.BytesDone >= e.BytesTotal
	if newFile || finished || now.Sub(p.lastAt) >= p.interval {
		p.last, p.hasLast, p.lastAt, p.pending = e, true, now, nil
		p.stopTimerLocked()
		p.mu.Unlock()
		p.emit(e)
		return
	}
	held := e
	p.pending = &held
	if p.timer == nil {
		p.timer = time.AfterFunc(p.interval-now.Sub(p.lastAt), p.flush)
	}
	p.mu.Unlock()
}

func (p *progressThrottle) flush() {
	p.mu.Lock()
	p.timer = nil
	if p.closed || p.pending == nil {
		p.mu.Unlock()
		return
	}
	e := *p.pending
	p.last, p.hasLast, p.lastAt, p.pending = e, true, time.Now(), nil
	p.mu.Unlock()
	p.emit(e)
}
