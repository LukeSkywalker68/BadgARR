package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// A download says it is BadgARR and which version, and nothing about who
// made or runs it.
func TestDownloadsName(t *testing.T) {
	var name string
	site := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { name = r.UserAgent() }))
	defer site.Close()
	if _, err := NewFetcher(true).Get(t.Context(), site.URL, 1<<10); err != nil || name != "BadgARR/"+version {
		t.Errorf("sent %q (%v)", name, err)
	}
}

// Downloads from one host share a few connections, and a host that does not
// answer keeps no other waiting.
func TestDownloadsShareConnections(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var opened, asked atomic.Int32
	answer := make(chan struct{})
	busy := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		<-answer
		io.WriteString(w, "badge")
	}))
	busy.Config.ConnState = func(_ net.Conn, s http.ConnState) {
		if s == http.StateNew {
			opened.Add(1)
		}
	}
	busy.Start()
	t.Cleanup(busy.Close)
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "badge") }))
	t.Cleanup(other.Close)

	f := NewFetcher(true)
	const downloads = 4 * hostConnections
	var wg sync.WaitGroup
	var failed atomic.Int32
	for range downloads {
		wg.Go(func() {
			if data, err := f.Get(ctx, busy.URL, 1<<10); err != nil || string(data) != "badge" {
				failed.Add(1)
			}
		})
	}
	for asked.Load() < hostConnections && ctx.Err() == nil {
		time.Sleep(time.Millisecond)
	}
	if _, err := f.Get(ctx, other.URL, 1<<10); err != nil {
		t.Errorf("another host while one is busy: %v", err)
	}
	close(answer)
	wg.Wait()
	if n := failed.Load(); n > 0 {
		t.Errorf("%d of %d downloads failed", n, downloads)
	}
	if n := opened.Load(); n > hostConnections {
		t.Errorf("%d connections for %d downloads, want at most %d", n, downloads, hostConnections)
	}
}
