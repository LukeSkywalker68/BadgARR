package badgekit

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestRedact(t *testing.T) {
	for in, want := range map[string]string{
		`sign-in code to=ana.cruz@example.com code=482913`:            `sign-in code to=…@example.com code=…`,
		`GET http://1.2.3.4:7979/sync/bgr_AbC123xyz_-9/samples`:       `GET http://1.2.3.4:7979/sync/bgr_…/samples`,
		`POST https://api.mdblist.com/imdb/movie/?apikey=s3cr3t&x=1`:  `POST https://api.mdblist.com/imdb/movie/?apikey=…&x=1`,
		`Authorization: Bearer eyJhbGciOi.abc.def failed`:             `Authorization: Bearer … failed`,
		`token="a b c" key=K password=pw secret=S`:                    `token=… key=… password=… secret=…`,
		`badgarr profile applied: profile="FR Neon" assignments=58`:   `badgarr profile applied: profile="FR Neon" assignments=58`,
		`no poster samples: Silo answered 422: X-Profile-Id required`: `no poster samples: Silo answered 422: X-Profile-Id required`,
	} {
		if got := Redact(in); got != want {
			t.Errorf("Redact(%q)\n got %q\nwant %q", in, got, want)
		}
	}
}

func TestLogRing(t *testing.T) {
	r := NewLogRing(3)
	now := time.Now()
	for i := range 5 {
		r.Add(LogEntry{Time: now, Level: []string{"INFO", "warning", "err", "", "debug"}[i], Msg: fmt.Sprintf(" line %d ", i)})
	}
	all := r.All()
	if len(all) != 3 || all[0].Msg != "line 2" || all[0].Level != "error" || all[2].Level != "info" {
		t.Fatalf("ring: %+v", all)
	}
	got, mark := r.Since(0)
	if len(got) != 3 || mark != 5 {
		t.Errorf("Since(0): %d lines, mark %d", len(got), mark)
	}
	if got, _ := r.Since(mark); len(got) != 0 {
		t.Errorf("nothing new: %+v", got)
	}
	r.Add(LogEntry{Msg: "six"})
	if got, m := r.Since(mark); len(got) != 1 || got[0].Msg != "six" || m != 6 || got[0].Time.IsZero() {
		t.Errorf("Since(5): %+v %d", got, m)
	}
	long := CleanLogEntry(LogEntry{Msg: strings.Repeat("é", MaxLogMsg+5), Time: now.Add(48 * time.Hour)}, now)
	if len([]rune(long.Msg)) != MaxLogMsg+1 || !long.Time.Equal(now) {
		t.Errorf("long or future entry not cut: %d runes, %v", len([]rune(long.Msg)), long.Time)
	}
	var nilRing *LogRing
	nilRing.Add(LogEntry{Msg: "x"})
	if nilRing.All() != nil {
		t.Error("nil ring")
	}
}
