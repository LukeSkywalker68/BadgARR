package badgekit

import (
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Logs: the website keeps its recent log lines, and each plug-in sends its
// own (POST /sync/{token}/logs), so the Logs page shows what went wrong
// without docker logs. Lines are cleaned of secrets (Redact) before they
// are kept or shown.

// LogEntry is one log line.
type LogEntry struct {
	Time  time.Time `json:"time"`
	Level string    `json:"level"` // info, warn or error
	Msg   string    `json:"msg"`
}

// LogReport is the body of POST /sync/{token}/logs.
type LogReport struct {
	Entries []LogEntry `json:"entries"`
}

const (
	MaxLogEntries = 300     // lines kept per server, and sent in one report
	MaxLogMsg     = 2000    // characters of one line
	MaxLogsBody   = 1 << 20 // bytes of one report
)

var (
	redactToken  = regexp.MustCompile(`bgr_[A-Za-z0-9_\-]{4,}`)
	redactAssign = regexp.MustCompile(`(?i)\b(api[_-]?key|apikey|access[_-]?token|refresh[_-]?token|token|secret|password|code|key)=("[^"]*"|[^\s&"]+)`)
	redactBearer = regexp.MustCompile(`(?i)\bBearer\s+\S+`)
	redactEmail  = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@([A-Za-z0-9\-]+(?:\.[A-Za-z0-9\-]+)*\.[A-Za-z]{2,})`)
)

// Redact hides what a log line must not show: sync tokens, keys and other
// secrets written as name=value (sign-in codes too), bearer tokens, and
// the name part of email addresses.
func Redact(s string) string {
	s = redactToken.ReplaceAllString(s, "bgr_…")
	s = redactAssign.ReplaceAllString(s, "$1=…")
	s = redactBearer.ReplaceAllString(s, "Bearer …")
	return redactEmail.ReplaceAllString(s, "…@$1")
}

// CleanLogEntry makes an entry fit to keep: a known level, a time that is
// set and not far in the future, a message cut to MaxLogMsg and redacted.
func CleanLogEntry(e LogEntry, now time.Time) LogEntry {
	switch strings.ToLower(e.Level) {
	case "warn", "warning":
		e.Level = "warn"
	case "error", "err":
		e.Level = "error"
	default:
		e.Level = "info"
	}
	if e.Time.IsZero() || e.Time.After(now.Add(24*time.Hour)) {
		e.Time = now
	}
	msg := strings.ToValidUTF8(e.Msg, "")
	if utf8.RuneCountInString(msg) > MaxLogMsg {
		msg = string([]rune(msg)[:MaxLogMsg]) + "…"
	}
	e.Msg = Redact(strings.TrimSpace(msg))
	return e
}

// LogRing keeps the newest log lines in memory.
type LogRing struct {
	mu      sync.Mutex
	size    int
	entries []LogEntry
	added   uint64 // lines added since the start
}

func NewLogRing(size int) *LogRing { return &LogRing{size: size} }

// Add keeps e (cleaned), dropping the oldest line when full.
func (r *LogRing) Add(e LogEntry) {
	if r == nil {
		return
	}
	e = CleanLogEntry(e, time.Now())
	r.mu.Lock()
	defer r.mu.Unlock()
	r.entries = append(r.entries, e)
	if len(r.entries) > r.size {
		r.entries = append([]LogEntry(nil), r.entries[len(r.entries)-r.size:]...)
	}
	r.added++
}

// All is every line kept, oldest first.
func (r *LogRing) All() []LogEntry {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]LogEntry(nil), r.entries...)
}

// Since is the lines added after mark (a number Since returned before; 0
// for all), oldest first, and the mark to pass next time. Lines dropped
// meanwhile are lost.
func (r *LogRing) Since(mark uint64) ([]LogEntry, uint64) {
	if r == nil {
		return nil, mark
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	n := int(r.added - mark)
	if mark > r.added {
		n = len(r.entries)
	}
	if n > len(r.entries) {
		n = len(r.entries)
	}
	return append([]LogEntry(nil), r.entries[len(r.entries)-n:]...), r.added
}
