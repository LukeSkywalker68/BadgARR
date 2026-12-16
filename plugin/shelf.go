package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	sdkruntime "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginsdk/runtime"
)

// Saved packs ("the shelf"). Silo's badge image library holds at most 256
// images (overlays.MaxImages) and a badge can only name an image in that
// library, so the plugin cannot keep more images in Silo. What it keeps
// instead is each imported pack's recipe — the pack's image addresses and the
// Silo badge values they map to — in its own private storage (RuntimeHost
// instance state). A pack can then leave Silo's library and come back in
// one step, and the library only needs the pack in use.

const (
	shelfIndexKey  = "shelf/index"
	shelfPackKey   = "shelf/pack/"
	maxShelfPacks  = 200     // instance state allows 256 keys
	maxRecipeBytes = 250_000 // instance state allows 256 KiB a value
)

// stateStore is the plugin's private storage.
type stateStore interface {
	Read(ctx context.Context, key string) ([]byte, bool, error)
	Write(ctx context.Context, key string, value []byte) error
}

// hostStore keeps state in Silo through RuntimeHost.
type hostStore struct{}

func (hostStore) Read(ctx context.Context, key string) ([]byte, bool, error) {
	host := sdkruntime.Host()
	if host == nil {
		return nil, false, errors.New("Silo has not connected the plugin's storage yet; try again in a moment")
	}
	return host.ReadInstanceState(ctx, key)
}

func (hostStore) Write(ctx context.Context, key string, value []byte) error {
	host := sdkruntime.Host()
	if host == nil {
		return errors.New("Silo has not connected the plugin's storage yet; try again in a moment")
	}
	return host.WriteInstanceState(ctx, key, value)
}

// Recipe is everything needed to import a pack again.
type Recipe struct {
	ID           string       `json:"id"`
	Name         string       `json:"name"`
	Source       string       `json:"source,omitempty"` // pack URL, when it came from one
	SavedAt      time.Time    `json:"savedAt"`
	Assignments  []Assignment `json:"assignments"`
	FillCombined bool         `json:"fillCombined"`
	EnableBadges bool         `json:"enableBadges"`
}

// ShelfEntry is a saved pack as the list shows it.
type ShelfEntry struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Source  string    `json:"source,omitempty"`
	SavedAt time.Time `json:"savedAt"`
	Count   int       `json:"count"`
}

// Shelf reads and writes saved packs. One mutex serialises index updates.
type Shelf struct {
	store stateStore
	mu    sync.Mutex
}

func packID(name string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(name))))
	return hex.EncodeToString(sum[:8])
}

func (s *Shelf) index(ctx context.Context) ([]ShelfEntry, error) {
	data, found, err := s.store.Read(ctx, shelfIndexKey)
	if err != nil {
		return nil, err
	}
	var out []ShelfEntry
	if found && len(data) > 0 {
		if err := json.Unmarshal(data, &out); err != nil {
			return nil, fmt.Errorf("reading saved packs: %w", err)
		}
	}
	return out, nil
}

func (s *Shelf) writeIndex(ctx context.Context, entries []ShelfEntry) error {
	sort.Slice(entries, func(i, j int) bool { return entries[i].SavedAt.After(entries[j].SavedAt) })
	data, err := json.Marshal(entries)
	if err != nil {
		return err
	}
	return s.store.Write(ctx, shelfIndexKey, data)
}

// List returns the saved packs, newest first.
func (s *Shelf) List(ctx context.Context) ([]ShelfEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := s.index(ctx)
	if entries == nil {
		entries = []ShelfEntry{}
	}
	return entries, err
}

// Save stores a pack's recipe. A pack saved before keeps its other badges:
// the new assignments replace only those for the same Silo values, so
// applying a few badges of a saved pack never shrinks it. Inline (data:)
// images are left out: they would not fit the storage.
func (s *Shelf) Save(ctx context.Context, r Recipe) error {
	if strings.TrimSpace(r.Name) == "" {
		return errors.New("a saved pack needs a name")
	}
	kept := r.Assignments[:0:0]
	for _, a := range r.Assignments {
		if strings.HasPrefix(a.ImageURL, "data:") {
			continue
		}
		a.ImageData = "" // the page converts SVG badges again when loading
		kept = append(kept, a)
	}
	if len(kept) == 0 {
		return errors.New("this pack's images are embedded in its file, so it cannot be saved; keep the file to import it again")
	}
	r.ID = packID(r.Name)
	r.SavedAt = time.Now().UTC()

	s.mu.Lock()
	defer s.mu.Unlock()
	if old, err := s.get(ctx, r.ID); err == nil {
		seen := map[string]bool{}
		for _, a := range kept {
			seen[a.Target] = true
		}
		for _, a := range old.Assignments {
			if !seen[a.Target] {
				kept = append(kept, a)
				seen[a.Target] = true
			}
		}
		if r.Source == "" {
			r.Source = old.Source
		}
	}
	r.Assignments = kept
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if len(data) > maxRecipeBytes {
		return fmt.Errorf("this pack is too large to save (%d KB)", len(data)/1024)
	}

	entries, err := s.index(ctx)
	if err != nil {
		return err
	}
	entry := ShelfEntry{ID: r.ID, Name: r.Name, Source: r.Source, SavedAt: r.SavedAt, Count: len(r.Assignments)}
	replaced := false
	for i := range entries {
		if entries[i].ID == r.ID {
			entries[i] = entry
			replaced = true
		}
	}
	if !replaced {
		if len(entries) >= maxShelfPacks {
			return fmt.Errorf("%d packs are saved already; forget one first", maxShelfPacks)
		}
		entries = append(entries, entry)
	}
	if err := s.store.Write(ctx, shelfPackKey+r.ID, data); err != nil {
		return err
	}
	return s.writeIndex(ctx, entries)
}

// Get returns one saved pack's recipe.
func (s *Shelf) Get(ctx context.Context, id string) (*Recipe, error) {
	return s.get(ctx, id)
}

func (s *Shelf) get(ctx context.Context, id string) (*Recipe, error) {
	data, found, err := s.store.Read(ctx, shelfPackKey+id)
	if err != nil {
		return nil, err
	}
	if !found || len(data) == 0 {
		return nil, errors.New("this saved pack no longer exists")
	}
	var r Recipe
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, fmt.Errorf("reading the saved pack: %w", err)
	}
	return &r, nil
}

// Forget removes a saved pack. Storage has no delete, so the recipe is
// emptied and dropped from the index.
func (s *Shelf) Forget(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := s.index(ctx)
	if err != nil {
		return err
	}
	kept := entries[:0]
	for _, e := range entries {
		if e.ID != id {
			kept = append(kept, e)
		}
	}
	if err := s.store.Write(ctx, shelfPackKey+id, []byte{}); err != nil {
		return err
	}
	return s.writeIndex(ctx, kept)
}
