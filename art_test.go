package main

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestBadgeArtAndLook(t *testing.T) {
	h := newHarness(t)
	logo := image.NewNRGBA(image.Rect(0, 0, 90, 40))
	for y := 8; y < 32; y++ {
		for x := 5; x < 85; x++ {
			if (x/6)%2 == 0 {
				logo.Set(x, y, color.NRGBA{255, 255, 255, 255})
			}
		}
	}
	var buf bytes.Buffer
	png.Encode(&buf, logo)
	fetches := 0
	src := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fetches++
		if strings.HasSuffix(r.URL.Path, ".svg") {
			io.WriteString(w, `<svg xmlns="http://www.w3.org/2000/svg"/>`)
			return
		}
		w.Write(buf.Bytes())
	}))
	defer src.Close()
	get := func(q string) (int, image.Image) {
		resp, err := http.Get(h.srv.URL + "/api/badge-art?" + q)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		img, _ := png.Decode(resp.Body)
		return resp.StatusCode, img
	}
	q := url.Values{"u": {src.URL + "/4k.png"}, "f": {"#000000"}, "b": {"#FFD500"}, "s": {"bordered"}, "plate": {"pack"}, "shape": {"pill"}}
	st, img := get(q.Encode())
	if st != 200 || img == nil || img.Bounds().Dy() != 160 {
		t.Fatalf("art: %d %v", st, img)
	}
	if st, _ := get(q.Encode()); st != 200 || fetches != 1 {
		t.Fatalf("second request not from the cache: %d, %d fetches", st, fetches)
	}
	if st, _ := get(url.Values{"u": {src.URL + "/x.png"}, "plate": {"neon"}}.Encode()); st != 400 {
		t.Fatalf("unknown plate: %d", st)
	}
	if st, _ := get(url.Values{"u": {src.URL + "/x.svg"}}.Encode()); st != 422 {
		t.Fatalf("svg: %d", st)
	}

	// Profiles keep the look; the sync carries it.
	c := newClient()
	h.signIn(c, "owner@x.test")
	for _, bad := range []string{`"look":{"standard":true,"plate":"neon"}`,
		`"assignments":[{"target":"resolution|2160p","name":"4K","imageURL":"https://x/4k.png","plate":{"fill":"blue"}}]`} {
		body := `{"name":"P","data":{"assignments":[],` + bad + `}}`
		if strings.Contains(bad, `"assignments"`) {
			body = `{"name":"P","data":{` + bad + `}}`
		}
		if st, _ := h.do(c, "POST", "/api/profiles", body, true); st != 422 {
			t.Errorf("profile with %s accepted: %d", bad, st)
		}
	}
	st, prof := h.do(c, "POST", "/api/profiles", `{"name":"Studio","data":{"look":{"standard":true,"plate":"pack","border":"strong","shape":"pill"},
	  "assignments":[{"target":"resolution|2160p","name":"4K","imageURL":"https://x/4k.png","plate":{"fill":"#20FFD500","border":"#FFD500","style":"filled"}}]}}`, true)
	if st != 200 {
		t.Fatalf("profile: %d %v", st, prof)
	}
	_, srv := h.do(c, "POST", "/api/servers", fmt.Sprintf(`{"name":"S","profileId":%v}`, prof["id"]), true)
	link := strings.Replace(srv["link"].(string), "http://localhost:7979", h.srv.URL, 1)
	_, _, payload := syncGet(t, link, "")
	apply := payload["apply"].(map[string]any)
	look := apply["look"].(map[string]any)
	plate := apply["assignments"].([]any)[0].(map[string]any)["plate"].(map[string]any)
	if look["shape"] != "pill" || look["standard"] != true || plate["fill"] != "#20FFD500" {
		t.Fatalf("payload: look %v plate %v", look, plate)
	}
	// Mapping rows carry each badge's plate colours.
	_, m := h.do(c, "POST", "/api/mapping", `{"url":"`+h.pack.URL+`"}`, true)
	if rows := m["rows"].([]any); len(rows) == 0 {
		t.Fatal("no rows")
	}
}

// A page asks for hundreds of badges at once. While as many are drawn as may
// be at a time, the others wait their turn, and nothing else on the site does.
func TestBadgeDrawingsTakeTurns(t *testing.T) {
	h := newHarness(t)
	img := wpPNG(40, 20, color.NRGBA{255, 255, 255, 255})
	src := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(img) }))
	t.Cleanup(src.Close)
	get := func(path string) int {
		resp, err := http.Get(h.srv.URL + path)
		if err != nil {
			return 0
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	badge := "/api/badge-art?u=" + url.QueryEscape(src.URL+"/4k.png")
	if st := get(badge); st != 200 {
		t.Fatalf("a badge: %d", st)
	}

	draws := h.app.art.draws
	for range cap(draws) {
		draws <- struct{}{}
	}
	next := make(chan int, 1)
	go func() { next <- get(badge + "&shape=pill") }()
	for what, path := range map[string]string{"a badge drawn before": badge, "another page": "/api/targets", "the health check": "/healthz"} {
		if st := get(path); st != 200 {
			t.Errorf("%s while badges are drawn: %d", what, st)
		}
	}
	select {
	case st := <-next:
		t.Fatalf("a badge was drawn out of turn (%d)", st)
	case <-time.After(50 * time.Millisecond):
	}
	<-draws
	if st := <-next; st != 200 {
		t.Errorf("a badge whose turn came: %d", st)
	}
}

func TestMadeBadges(t *testing.T) {
	h := newHarness(t)
	// A made badge: white lettering on a transparent canvas, 240 px tall.
	img := image.NewNRGBA(image.Rect(0, 0, 400, 240))
	for y := 80; y < 160; y++ {
		for x := 60; x < 340; x++ {
			if (x/20)%2 == 0 {
				img.Set(x, y, color.NRGBA{255, 255, 255, 255})
			}
		}
	}
	var buf bytes.Buffer
	png.Encode(&buf, img)
	uri := "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())

	art := func(c *http.Client, body string) (int, image.Image) {
		req, _ := http.NewRequest("POST", h.srv.URL+"/api/badge-art", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Badgarr", "1")
		resp, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		out, _ := png.Decode(resp.Body)
		return resp.StatusCode, out
	}
	body := `{"image":"` + uri + `","plate":{"fill":"#00000000","style":"filled"},"look":{"plate":"pack","shape":"pill"}}`
	if st, _ := art(newClient(), body); st != 401 {
		t.Fatalf("made art without sign-in: %d", st)
	}
	c := newClient()
	h.signIn(c, "owner@x.test")
	if st, out := art(c, body); st != 200 || out == nil || out.Bounds().Dy() != 160 {
		t.Fatalf("made art: %d %v", st, out)
	}
	if st, _ := art(c, `{"image":"data:image/jpeg;base64,AAAA"}`); st != 400 {
		t.Fatalf("made art with a JPEG: %d", st)
	}
	// A small PNG that claims a huge picture is refused before it is decoded.
	var one bytes.Buffer
	png.Encode(&one, image.NewNRGBA(image.Rect(0, 0, 1, 1)))
	bomb := one.Bytes()
	binary.BigEndian.PutUint32(bomb[16:], 50000)
	binary.BigEndian.PutUint32(bomb[20:], 50000)
	binary.BigEndian.PutUint32(bomb[29:], crc32.ChecksumIEEE(bomb[12:29]))
	bombURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(bomb)
	if st, _ := art(c, `{"image":"`+bombURI+`"}`); st != 400 {
		t.Fatalf("made art with a 50000 × 50000 PNG: %d", st)
	}

	// A profile keeps a made badge (its image is its own address) and its
	// design; the sync carries both.
	for _, bad := range []string{`"imageURL":"data:image/png;base64,bm90IGEgcG5n"`, `"imageURL":"` + uri + `","design":"x"`, `"imageURL":"` + bombURI + `"`} {
		body := `{"name":"P","data":{"assignments":[{"target":"hdr|DV HLG","name":"DV+HLG",` + bad + `}]}}`
		if st, _ := h.do(c, "POST", "/api/profiles", body, true); st != 422 {
			t.Errorf("profile with %.60s accepted: %d", bad, st)
		}
	}
	st, prof := h.do(c, "POST", "/api/profiles", `{"name":"Made","data":{"assignments":[{"target":"hdr|DV HLG","name":"DV+HLG","imageURL":"`+uri+`","design":{"txt":"DV+HLG","font":"Inter"}}]}}`, true)
	if st != 200 {
		t.Fatalf("profile: %d %v", st, prof)
	}
	_, srv := h.do(c, "POST", "/api/servers", fmt.Sprintf(`{"name":"S","profileId":%v}`, prof["id"]), true)
	link := strings.Replace(srv["link"].(string), "http://localhost:7979", h.srv.URL, 1)
	_, _, payload := syncGet(t, link, "")
	a := payload["apply"].(map[string]any)["assignments"].([]any)[0].(map[string]any)
	if a["imageURL"] != uri || a["design"].(map[string]any)["txt"] != "DV+HLG" {
		t.Fatalf("payload: %.120v", a)
	}
}
