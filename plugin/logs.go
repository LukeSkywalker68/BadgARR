package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/go-hclog"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

// Logs for BadgARR's Logs page: the plug-in keeps a copy of its log lines
// from Info up (ringSink) and, after a check, sends the new ones to its
// BadgARR (POST /sync/{token}/logs), at most every logsEvery. Lines are
// redacted (badgekit.Redact) as they are kept: no keys or sync links.

const logsEvery = time.Minute

// ringSink copies log lines into ring.
type ringSink struct{ ring *badgekit.LogRing }

func (s ringSink) Accept(_ string, level hclog.Level, msg string, args ...interface{}) {
	if level < hclog.Info || s.ring == nil {
		return
	}
	var b strings.Builder
	b.WriteString(msg)
	for i := 0; i+1 < len(args); i += 2 {
		v := fmt.Sprint(args[i+1])
		if strings.ContainsAny(v, " \t\"=") {
			v = strconv.Quote(v)
		}
		fmt.Fprintf(&b, " %v=%s", args[i], v)
	}
	lv := "info"
	switch {
	case level >= hclog.Error:
		lv = "error"
	case level >= hclog.Warn:
		lv = "warn"
	}
	s.ring.Add(badgekit.LogEntry{Time: time.Now(), Level: lv, Msg: b.String()})
}

// statusError is an answer from BadgARR other than 200.
type statusError struct{ code int }

func (e *statusError) Error() string { return fmt.Sprintf("BadgARR answered %d", e.code) }

// maybeSendLogs sends the lines logged since the last report, after a
// check and while its fence holds, in the background. A failure is not
// logged (it would be a line to send); a BadgARR without the endpoint
// (before 0.9.21) is asked again an hour later.
func (s *Syncer) maybeSendLogs(f fence) {
	if s.logs == nil || f.link == "" {
		return
	}
	s.mu.Lock()
	if s.sendingLogs || time.Now().Before(s.logsNext) {
		s.mu.Unlock()
		return
	}
	entries, mark := s.logs.Since(s.logsMark)
	if len(entries) == 0 {
		s.mu.Unlock()
		return
	}
	s.sendingLogs = true
	s.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		err := s.guard(ctx, f)(func() error { return s.sendLogs(ctx, f.link, entries) })
		s.mu.Lock()
		defer s.mu.Unlock()
		s.sendingLogs = false
		var se *statusError
		switch {
		case err == nil:
			s.logsMark, s.logsNext = mark, time.Now().Add(logsEvery)
		case errors.As(err, &se) && se.code == http.StatusNotFound:
			s.logsNext = time.Now().Add(time.Hour)
		default:
			s.logsNext = time.Now().Add(5 * time.Minute)
		}
	}()
}

// sendLogs posts entries to the website's sync link.
func (s *Syncer) sendLogs(ctx context.Context, link string, entries []badgekit.LogEntry) error {
	body, err := json.Marshal(badgekit.LogReport{Entries: entries})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(link, "/")+"/logs", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", userAgent)
	resp, err := s.http.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return &statusError{resp.StatusCode}
	}
	return nil
}
