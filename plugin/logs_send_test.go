package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
	"github.com/hashicorp/go-hclog"
)

// waitLogs waits until the syncer is not sending logs.
func waitLogs(t *testing.T, s *Syncer) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		s.mu.Lock()
		busy := s.sendingLogs
		s.mu.Unlock()
		if !busy {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("logs still sending")
}

// After a check the plug-in sends its new log lines to BadgARR, once per
// while; an older BadgARR without the endpoint is asked an hour later, a
// failing one five minutes later.
func TestSyncSendsLogs(t *testing.T) {
	silo := newFakeSilo()
	silo.apiKey = "k"
	siloSrv := httptest.NewServer(silo.handler())
	defer siloSrv.Close()
	site := newFakeSite(t)
	site.apply = map[string]any{"packName": "Prism", "assignments": []badgekit.Assignment{}}
	rt, _ := newTestRuntime(t, siloSrv.URL)
	ring := badgekit.NewLogRing(20)
	rt.syncer.logs = ring
	sink := ringSink{ring}
	sink.Accept("badgarr", hclog.Error, "boom", "where", "the library")
	configure(t, rt, "k", site.srv.URL+"/sync/bgr_good")
	s := rt.syncer
	ctx := context.Background()
	got := func() []badgekit.LogEntry {
		var out []badgekit.LogEntry
		site.lock(func() { out = append(out, site.logs...) })
		return out
	}
	s.SyncOnce(ctx, false)
	waitLogs(t, s)
	sent := got()
	if len(sent) == 0 || sent[0].Level != "error" || sent[0].Msg != `boom where="the library"` {
		t.Fatalf("sent: %+v", sent)
	}
	// Soon after, nothing more is sent, even with a new line.
	sink.Accept("badgarr", hclog.Info, "second")
	s.SyncOnce(ctx, false)
	waitLogs(t, s)
	if n := len(got()); n != len(sent) {
		t.Errorf("sent again too soon: %d lines", n)
	}
	// Due again: the new lines only.
	s.mu.Lock()
	s.logsNext = time.Time{}
	s.mu.Unlock()
	s.SyncOnce(ctx, false)
	waitLogs(t, s)
	if all := got(); len(all) <= len(sent) || all[len(all)-1].Msg != "second" {
		t.Errorf("new lines: %+v", all)
	}
	// Nothing new: nothing sent.
	before := len(got())
	s.mu.Lock()
	s.logsNext = time.Time{}
	s.mu.Unlock()
	s.maybeSendLogs(fence{link: site.srv.URL + "/sync/bgr_good"})
	if len(got()) != before {
		t.Error("sent with nothing new")
	}
	// An older BadgARR, then a failing one.
	for code, wait := range map[int]time.Duration{http.StatusNotFound: time.Hour, http.StatusInternalServerError: 5 * time.Minute} {
		site.lock(func() { site.logsCode = code })
		sink.Accept("badgarr", hclog.Warn, "again")
		s.mu.Lock()
		s.logsNext = time.Time{}
		s.mu.Unlock()
		s.SyncOnce(ctx, false)
		waitLogs(t, s)
		s.mu.Lock()
		next := time.Until(s.logsNext)
		s.mu.Unlock()
		if next < wait-time.Minute || next > wait+time.Minute {
			t.Errorf("after %d: next in %v, want about %v", code, next, wait)
		}
	}
	if (&statusError{502}).Error() != "BadgARR answered 502" {
		t.Error("statusError text")
	}
}

// A server paused on BadgARR keeps Silo's badges and says so.
func TestSyncPaused(t *testing.T) {
	silo := newFakeSilo()
	silo.apiKey = "k"
	siloSrv := httptest.NewServer(silo.handler())
	defer siloSrv.Close()
	site := newFakeSite(t)
	site.paused = true
	site.apply = map[string]any{"packName": "Prism", "assignments": []badgekit.Assignment{{Target: "resolution|2160p", Name: "4K", ImageURL: "https://example.com/4k.png"}}}
	rt, _ := newTestRuntime(t, siloSrv.URL)
	configure(t, rt, "k", site.srv.URL+"/sync/bgr_good")
	rt.syncer.SyncOnce(context.Background(), false)
	st := rt.syncer.Status(context.Background())
	if !st.OK || !strings.Contains(st.Message, "paused for this server on BadgARR") || silo.counts().uploads != 0 {
		t.Fatalf("paused: %+v, %d uploads", st, silo.counts().uploads)
	}
	if rep := site.lastReport(t); !rep.OK || !strings.Contains(rep.Message, "paused") {
		t.Errorf("report: %+v", rep)
	}
}
