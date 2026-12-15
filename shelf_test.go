package main

import (
	"context"
	"strings"
	"sync"
	"testing"
)

type memStore struct {
	mu sync.Mutex
	m  map[string][]byte
}

func (s *memStore) Read(_ context.Context, key string) ([]byte, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.m[key]
	return v, ok, nil
}

func (s *memStore) Write(_ context.Context, key string, value []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(value) > 256<<10 || len(s.m) >= 256 && s.m[key] == nil {
		return context.DeadlineExceeded
	}
	s.m[key] = append([]byte(nil), value...)
	return nil
}

func TestShelfSaveListGetForget(t *testing.T) {
	ctx := context.Background()
	shelf := &Shelf{store: &memStore{m: map[string][]byte{}}}
	a := []Assignment{
		{Target: "resolution|2160p", ImageURL: "https://x/4k.png", Name: "4K"},
		{Target: "hdr|DV", ImageURL: "https://x/dv.svg", Name: "DV", ImageData: "data:image/png;base64,AAAA"},
		{Target: "audio|Atmos", ImageURL: "data:image/png;base64,BBBB", Name: "Atmos"},
	}
	if err := shelf.Save(ctx, Recipe{Name: "Classic", Source: "https://x/classic.json", Assignments: a, FillCombined: true}); err != nil {
		t.Fatal(err)
	}
	// Saving the same pack again updates it rather than adding a second, and
	// keeps the badges this save did not include.
	if err := shelf.Save(ctx, Recipe{Name: "classic ", Assignments: []Assignment{{Target: "resolution|2160p", ImageURL: "https://x/4k-new.png", Name: "4K"}}}); err != nil {
		t.Fatal(err)
	}
	if err := shelf.Save(ctx, Recipe{Name: "Glass", Assignments: a[:2]}); err != nil {
		t.Fatal(err)
	}
	list, err := shelf.List(ctx)
	if err != nil || len(list) != 2 {
		t.Fatalf("list: %v %v", list, err)
	}
	glass, err := shelf.Get(ctx, packID("Glass"))
	if err != nil {
		t.Fatal(err)
	}
	if len(glass.Assignments) != 2 || glass.Assignments[1].ImageData != "" {
		t.Fatalf("glass recipe: %+v", glass.Assignments)
	}
	classic, _ := shelf.Get(ctx, packID("Classic"))
	if len(classic.Assignments) != 2 || classic.Assignments[0].ImageURL != "https://x/4k-new.png" || classic.Source != "https://x/classic.json" {
		t.Fatalf("re-save: %+v source %q", classic.Assignments, classic.Source)
	}
	if err := shelf.Forget(ctx, packID("Glass")); err != nil {
		t.Fatal(err)
	}
	if _, err := shelf.Get(ctx, packID("Glass")); err == nil {
		t.Fatal("forgotten pack still readable")
	}
	if list, _ := shelf.List(ctx); len(list) != 1 || list[0].Name != "classic " {
		t.Fatalf("after forget: %+v", list)
	}
	// A pack whose images are all inline cannot be saved.
	err = shelf.Save(ctx, Recipe{Name: "Inline", Assignments: a[2:]})
	if err == nil || !strings.Contains(err.Error(), "embedded") {
		t.Fatalf("inline pack: %v", err)
	}
}
