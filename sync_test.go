package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestMappingOfTestPack(t *testing.T) {
	h := newHarness(t)
	c := newClient()
	if st, _ := h.do(c, "POST", "/api/mapping", `{"url":"`+h.pack.URL+`"}`, true); st != 401 {
		t.Fatalf("mapping without sign-in: %d", st)
	}
	h.signIn(c, "owner@x.test")
	st, out := h.do(c, "POST", "/api/mapping", `{"url":"`+h.pack.URL+`"}`, true)
	if st != 200 {
		t.Fatalf("mapping: %d %v", st, out)
	}
	got := map[string][]any{}
	for _, r := range out["rows"].([]any) {
		row := r.(map[string]any)
		got[row["name"].(string)] = row["targets"].([]any)
	}
	if fmt.Sprint(got["4K"]) != "[resolution|2160p]" || fmt.Sprint(got["DV"]) != "[hdr|DV]" {
		t.Fatalf("mapping = %v", got)
	}
}

// syncGet fetches a sync link like the plug-in does.
func syncGet(t *testing.T, link, etag string) (int, string, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest("GET", link, nil)
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, resp.Header.Get("ETag"), out
}

func TestProfilesServersAndSync(t *testing.T) {
	h := newHarness(t)
	owner, other := newClient(), newClient()
	h.signIn(owner, "owner@x.test")
	h.signIn(other, "friend@x.test")

	// Profiles are checked.
	bad := `{"name":"Mine","data":{"assignments":[{"target":"nope|x","name":"4K","imageURL":"https://example.com/4k.png"}]}}`
	if st, _ := h.do(owner, "POST", "/api/profiles", bad, true); st != 422 {
		t.Fatalf("unknown target accepted: %d", st)
	}
	png := "data:image/png;base64," + base64.StdEncoding.EncodeToString(tinyPNG)
	body := `{"name":"Living room","packUrl":"` + h.pack.URL + `","packName":"Test",
	 "data":{"enableBadges":true,"replaceExisting":true,"fillCombined":true,"assignments":[
	  {"target":"resolution|2160p","name":"4K","imageURL":"https://example.com/4k.png"},
	  {"target":"hdr|DV","name":"DV","imageURL":"https://example.com/dv.svg","imageData":"` + png + `"}]}}`
	st, prof := h.do(owner, "POST", "/api/profiles", body, true)
	if st != 200 {
		t.Fatalf("create profile: %d %v", st, prof)
	}
	pid := int64(prof["id"].(float64))
	if st, _ := h.do(other, "GET", fmt.Sprintf("/api/profiles/%d", pid), "", false); st != 404 {
		t.Fatalf("another user read the profile: %d", st)
	}

	// A server and its link.
	if st, _ := h.do(other, "POST", "/api/servers", fmt.Sprintf(`{"name":"Theirs","profileId":%d}`, pid), true); st != 422 {
		t.Fatalf("server with someone else's profile: %d", st)
	}
	st, out := h.do(owner, "POST", "/api/servers", fmt.Sprintf(`{"name":"Silo","profileId":%d,"locked":true}`, pid), true)
	if st != 200 {
		t.Fatalf("create server: %d %v", st, out)
	}
	link := out["link"].(string)
	sid := int64(out["server"].(map[string]any)["id"].(float64))
	if !strings.HasPrefix(link, "http://localhost:7979/sync/bgr_") {
		t.Fatalf("link = %s", link)
	}
	link = strings.Replace(link, "http://localhost:7979", h.srv.URL, 1)

	st, etag, p := syncGet(t, link, "")
	if st != 200 || p["locked"] != true || p["server"] != "Silo" {
		t.Fatalf("sync: %d %v", st, p)
	}
	apply := p["apply"].(map[string]any)
	as := apply["assignments"].([]any)
	if len(as) != 2 || apply["packName"] != "Living room" || as[1].(map[string]any)["imageData"] != png {
		t.Fatalf("apply = %v", apply)
	}
	if st, _, _ := syncGet(t, link, etag); st != 304 {
		t.Fatalf("unchanged sync answered %d, want 304", st)
	}
	if st, _, _ := syncGet(t, h.srv.URL+"/sync/bgr_wrong", ""); st != 404 {
		t.Fatalf("wrong link answered %d", st)
	}

	// The plug-in reports without a browser header.
	req, _ := http.NewRequest("POST", link+"/report", strings.NewReader(`{"ok":true,"message":"Saved 2 badge images.","applied":2,"plugin":"0.9.0"}`))
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("report: %v %v", err, resp)
	}
	_, out = h.do(owner, "GET", "/api/servers", "", false)
	srv := out["servers"].([]any)[0].(map[string]any)
	if rep := srv["report"].(map[string]any); rep["ok"] != true || rep["plugin"] != "0.9.0" || srv["lastSeen"] == nil {
		t.Fatalf("server after report = %v", srv)
	}

	// Editing the profile changes the revision.
	if st, _ := h.do(owner, "PUT", fmt.Sprintf("/api/profiles/%d", pid), strings.Replace(body, "Living room", "Den", 1), true); st != 200 {
		t.Fatalf("update profile: %d", st)
	}
	if st, _, p := syncGet(t, link, etag); st != 200 || p["apply"].(map[string]any)["packName"] != "Den" {
		t.Fatalf("after edit: %d %v", st, p)
	}

	// A new link retires the old one.
	_, out = h.do(owner, "POST", fmt.Sprintf("/api/servers/%d/link", sid), "", true)
	if st, _, _ := syncGet(t, link, ""); st != 404 {
		t.Fatalf("old link still works: %d", st)
	}
	link = strings.Replace(out["link"].(string), "http://localhost:7979", h.srv.URL, 1)

	// Deleting the profile leaves the server with nothing to apply.
	if st, _ := h.do(owner, "DELETE", fmt.Sprintf("/api/profiles/%d", pid), "", true); st != 200 {
		t.Fatalf("delete profile: %d", st)
	}
	if st, _, p := syncGet(t, link, ""); st != 200 || p["apply"] != nil || p["profile"] != nil {
		t.Fatalf("after delete: %d %v", st, p)
	}
	if st, _ := h.do(owner, "DELETE", fmt.Sprintf("/api/servers/%d", sid), "", true); st != 200 {
		t.Fatalf("delete server: %d", st)
	}
	if st, _, _ := syncGet(t, link, ""); st != 404 {
		t.Fatalf("removed server's link works: %d", st)
	}
}
