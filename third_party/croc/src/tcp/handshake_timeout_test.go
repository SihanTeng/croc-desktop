package tcp

import (
	"errors"
	"net"
	"sync"
	"testing"
	"time"
)

// silentRelay accepts connections and never replies, like a dead relay
// reached through a fake-IP proxy that completes every TCP connect.
func silentRelay(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var accepted []net.Conn
	go func() {
		for {
			connection, err := listener.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			accepted = append(accepted, connection)
			mu.Unlock()
		}
	}()
	t.Cleanup(func() {
		listener.Close()
		mu.Lock()
		defer mu.Unlock()
		for _, connection := range accepted {
			connection.Close()
		}
	})
	return listener.Addr().String()
}

func withRelayHandshakeTimeout(t *testing.T, timeout time.Duration) {
	t.Helper()
	previous := relayHandshakeTimeout
	relayHandshakeTimeout = timeout
	t.Cleanup(func() { relayHandshakeTimeout = previous })
}

func TestRelayHandshakeTimesOutOnSilentRelay(t *testing.T) {
	withRelayHandshakeTimeout(t, 200*time.Millisecond)
	address := silentRelay(t)

	for _, test := range []struct {
		name    string
		connect func() error
	}{
		{"control", func() error {
			_, _, _, err := ConnectToTCPServer(address, "pass123", "room")
			return err
		}},
		{"fast admission falls back, then times out", func() error {
			_, _, _, _, err := ConnectToTCPServerWithCapability(address, "pass123", "room", "capability")
			return err
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			started := time.Now()
			err := test.connect()
			if !errors.Is(err, ErrRelayHandshakeTimeout) {
				t.Fatalf("error = %v; want %v", err, ErrRelayHandshakeTimeout)
			}
			if elapsed := time.Since(started); elapsed > 5*time.Second {
				t.Fatalf("handshake returned after %s", elapsed)
			}
		})
	}
}

// A finished handshake must stop its timer: the joined connection stays usable
// after the timeout has passed.
func TestRelayHandshakeTimerStopsAfterAdmission(t *testing.T) {
	withRelayHandshakeTimeout(t, 300*time.Millisecond)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go RunWithListener(listener, "pass123", WithCtx(t.Context()))
	address := listener.Addr().String()

	first, _, _, err := ConnectToTCPServer(address, "pass123", "room")
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	second, _, _, err := ConnectToTCPServer(address, "pass123", "room")
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()

	time.Sleep(3 * relayHandshakeTimeout)
	if err := first.Send([]byte("hello")); err != nil {
		t.Fatalf("send after timeout window: %v", err)
	}
	got, err := second.ReceiveWithDeadline(time.Now().Add(5 * time.Second))
	if err != nil || string(got) != "hello" {
		t.Fatalf("receive after timeout window = %q, %v", got, err)
	}
}
