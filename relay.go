package main

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/schollz/croc/v11/src/models"
	"github.com/schollz/croc/v11/src/tcp"
)

const eventRelayState = "relay:state"

type relayState struct {
	Running bool     `json:"running"`
	Ports   []string `json:"ports,omitempty"`
	Error   string   `json:"error,omitempty"`
}

// relayManager runs a croc relay (one control port plus transfer ports,
// mirroring `croc relay`) with cancellable contexts.
type relayManager struct {
	// emit publishes a frontend event; set by setEmit, swappable in tests
	emit func(event string, data interface{})
	// logger records lifecycle events; set by NewApp
	logger *logManager

	mu      sync.Mutex
	running bool
	cancel  context.CancelFunc
	ports   []string
	// gen identifies the current run, so a stopped relay's shutdown cannot
	// clobber a relay started after it
	gen uint64
	// done closes once every server of the current run has exited
	done chan struct{}
}

func newRelayManager() *relayManager {
	return &relayManager{}
}

// setEmit wires the manager to a frontend event publisher.
func (r *relayManager) setEmit(emit func(event string, data interface{})) {
	r.emit = emit
}

func (r *relayManager) emitEvent(event string, data interface{}) {
	if r.emit != nil {
		r.emit(event, data)
	}
}

func (r *relayManager) start(ports []string, password string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.running {
		return fmt.Errorf("relay is already running")
	}
	var clean []string
	seen := map[string]bool{}
	for _, p := range ports {
		if p = strings.TrimSpace(p); p == "" {
			continue
		}
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return fmt.Errorf("invalid relay port %q", p)
		}
		p = strconv.Itoa(n)
		if seen[p] {
			return fmt.Errorf("relay port %s is listed twice", p)
		}
		seen[p] = true
		clean = append(clean, p)
	}
	if len(clean) < 2 {
		return fmt.Errorf("relay requires at least two ports (control + transfer)")
	}
	if password == "" {
		password = models.DEFAULT_PASSPHRASE
	}
	ctx, cancel := context.WithCancel(context.Background())
	r.gen++
	gen := r.gen
	r.cancel = cancel
	r.ports = clean

	banner := strings.Join(clean[1:], ",")
	errCh := make(chan error, len(clean))
	done := make(chan struct{})
	r.done = done
	var wg sync.WaitGroup
	for i, port := range clean {
		var banners []string
		if i == 0 {
			banners = append(banners, banner)
		}
		wg.Add(1)
		go func(portStr string, b ...string) {
			defer wg.Done()
			errCh <- tcp.Ignore(tcp.RunCtx(ctx, "error", "", portStr, password, b...))
		}(port, banners...)
	}
	go func() {
		wg.Wait()
		close(done)
	}()
	r.running = true
	r.emitEvent(eventRelayState, relayState{Running: true, Ports: clean})
	if r.logger != nil {
		r.logger.log(levelInfo, "relay", "relay listening on ports %s", strings.Join(clean, ", "))
	}

	// first server to exit shuts the whole relay down and reports why
	go func() {
		err := <-errCh
		// stop this run's other servers, whichever run is current
		cancel()
		r.mu.Lock()
		if r.gen != gen {
			// a newer relay has started since; its state is not ours to report
			r.mu.Unlock()
			return
		}
		r.running = false
		r.cancel = nil
		ports := r.ports
		r.mu.Unlock()
		state := relayState{Running: false, Ports: ports}
		if err != nil {
			state.Error = err.Error()
			if r.logger != nil {
				r.logger.log(levelError, "relay", "relay exited: %s", err)
			}
		} else if r.logger != nil {
			r.logger.log(levelInfo, "relay", "relay stopped")
		}
		r.emitEvent(eventRelayState, state)
	}()
	return nil
}

// relayStopWait bounds how long stop waits for the listeners to close, so
// an immediate restart can bind the same ports.
const relayStopWait = 5 * time.Second

func (r *relayManager) stop() {
	r.mu.Lock()
	if r.cancel != nil {
		r.cancel()
		r.cancel = nil
	}
	r.running = false
	done := r.done
	r.mu.Unlock()
	if done != nil {
		select {
		case <-done:
		case <-time.After(relayStopWait):
		}
	}
}

func (r *relayManager) state() relayState {
	r.mu.Lock()
	defer r.mu.Unlock()
	return relayState{Running: r.running, Ports: r.ports}
}
