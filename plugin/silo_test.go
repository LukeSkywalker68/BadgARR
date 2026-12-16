package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// A fake Silo that rate-limits the first upload and, like the real one,
// refuses a file part whose Content-Type is not an image type.
func TestUploadImageSendsMediaTypeAndRetries429(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if atomic.AddInt32(&calls, 1) == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		files := r.MultipartForm.File["file"]
		if len(files) != 1 || files[0].Header.Get("Content-Type") != "image/png" || r.FormValue("name") != "BadgARR 4K" {
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(`{"detail":"expected a part of media type image/png, image/jpeg, image/webp"}`))
			return
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"ref":"` + "aa" + `.webp","name":"BadgARR 4K"}`))
	}))
	defer srv.Close()

	client := &SiloClient{BaseURL: srv.URL, Creds: APIKey("key"), HTTP: &http.Client{Timeout: 5 * time.Second}}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ref, err := client.UploadImage(ctx, "BadgARR 4K", "4k.png", mediaTypes[".png"], []byte("\x89PNG\r\n\x1a\n"))
	if err != nil {
		t.Fatal(err)
	}
	if ref != "aa.webp" || atomic.LoadInt32(&calls) != 2 {
		t.Fatalf("ref %q after %d calls", ref, calls)
	}
}
