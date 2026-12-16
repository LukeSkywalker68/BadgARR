package main

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// Favourite packs are kept in the plugin's own storage as one list of pack
// addresses (or names, for packs that came from pasted JSON).

const (
	favoritesKey = "favorites"
	maxFavorites = 500
)

// Favorites lists the favourite packs.
func (s *Shelf) Favorites(ctx context.Context) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.favorites(ctx)
}

func (s *Shelf) favorites(ctx context.Context) ([]string, error) {
	data, ok, err := s.store.Read(ctx, favoritesKey)
	if err != nil {
		return nil, fmt.Errorf("reading favourites: %w", err)
	}
	if !ok || len(data) == 0 {
		return []string{}, nil
	}
	var list []string
	if err := json.Unmarshal(data, &list); err != nil {
		return []string{}, nil
	}
	return list, nil
}

// SetFavorite stars or unstars a pack and returns the new list.
func (s *Shelf) SetFavorite(ctx context.Context, pack string, on bool) ([]string, error) {
	pack = strings.TrimSpace(pack)
	if pack == "" || len(pack) > 2048 {
		return nil, fmt.Errorf("no pack named")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	list, err := s.favorites(ctx)
	if err != nil {
		return nil, err
	}
	set := map[string]bool{}
	for _, p := range list {
		set[p] = true
	}
	if on {
		set[pack] = true
	} else {
		delete(set, pack)
	}
	if len(set) > maxFavorites {
		return nil, fmt.Errorf("at most %d favourite packs", maxFavorites)
	}
	out := make([]string, 0, len(set))
	for p := range set {
		out = append(out, p)
	}
	sort.Strings(out)
	data, _ := json.Marshal(out)
	if err := s.store.Write(ctx, favoritesKey, data); err != nil {
		return nil, fmt.Errorf("saving favourites: %w", err)
	}
	return out, nil
}
