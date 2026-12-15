package main

import (
	"context"
	"reflect"
	"testing"
)

func TestFavorites(t *testing.T) {
	ctx := context.Background()
	s := &Shelf{store: &memStore{m: map[string][]byte{}}}
	if got, err := s.Favorites(ctx); err != nil || len(got) != 0 {
		t.Fatalf("empty favourites = %v, %v", got, err)
	}
	if _, err := s.SetFavorite(ctx, "https://b/pack.json", true); err != nil {
		t.Fatal(err)
	}
	got, err := s.SetFavorite(ctx, "https://a/pack.json", true)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"https://a/pack.json", "https://b/pack.json"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("favourites = %v, want %v", got, want)
	}
	got, _ = s.SetFavorite(ctx, "https://b/pack.json", false)
	if want := []string{"https://a/pack.json"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("after unstar = %v, want %v", got, want)
	}
	if _, err := s.SetFavorite(ctx, "  ", true); err == nil {
		t.Fatal("empty pack accepted")
	}
}
