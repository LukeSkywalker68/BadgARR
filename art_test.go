package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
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

	// Profiles keep the look and Silo's text-badge style; the sync carries them.
	c := newClient()
	h.signIn(c, "owner@x.test")
	for _, bad := range []string{`"look":{"standard":true,"plate":"neon"}`, `"siloStyle":{"preset":"fancy"}`, `"siloStyle":{"fill":"red"}`,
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
	  "siloStyle":{"preset":"vibrant","fill":"#000000FF","border":"none"},
	  "assignments":[{"target":"resolution|2160p","name":"4K","imageURL":"https://x/4k.png","plate":{"fill":"#20FFD500","border":"#FFD500","style":"filled"}}]}}`, true)
	if st != 200 {
		t.Fatalf("profile: %d %v", st, prof)
	}
	_, srv := h.do(c, "POST", "/api/servers", fmt.Sprintf(`{"name":"S","profileId":%v}`, prof["id"]), true)
	link := strings.Replace(srv["link"].(string), "http://localhost:7979", h.srv.URL, 1)
	_, _, payload := syncGet(t, link, "")
	apply := payload["apply"].(map[string]any)
	look, style := apply["look"].(map[string]any), apply["siloStyle"].(map[string]any)
	plate := apply["assignments"].([]any)[0].(map[string]any)["plate"].(map[string]any)
	if look["shape"] != "pill" || look["standard"] != true || style["preset"] != "vibrant" || plate["fill"] != "#20FFD500" {
		t.Fatalf("payload: look %v style %v plate %v", look, style, plate)
	}
	// Mapping rows carry each badge's plate colours.
	_, m := h.do(c, "POST", "/api/mapping", `{"url":"`+h.pack.URL+`"}`, true)
	if rows := m["rows"].([]any); len(rows) == 0 {
		t.Fatal("no rows")
	}
}
