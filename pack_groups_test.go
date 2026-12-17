package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

// A pack shared as a bare list of filters has no groups; the page reads
// groups as a list, so it must get [] and not null.
func TestPackWithoutGroupsSendsEmptyList(t *testing.T) {
	h := newHarness(t)
	bare := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`[{"id":"4k","name":"4K","pattern":"(?i)\\b2160p\\b","imageURL":"https://example.com/4k.png"}]`))
	}))
	t.Cleanup(bare.Close)
	c := newClient()
	h.signIn(c, "owner@x.test")
	st, out := h.do(c, "GET", "/api/pack?url="+url.QueryEscape(bare.URL+"/bare.json"), "", false)
	groups, ok := out["groups"].([]any)
	if st != 200 || !ok || len(groups) != 0 || len(out["filters"].([]any)) != 1 {
		t.Fatalf("bare-list pack: %d %v", st, out)
	}
}
