package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"
)

// Review pages as MDBList names them: beside a score it gives the title's
// page on Rotten Tomatoes, Metacritic and RogerEbert.com, for the links on
// the web player's Reception look, so a link leads to the title the score is
// for. BadgARR keeps them with MDBList's other answers, as long as those (7
// days). For a title looked up longer ago it asks again when its page is
// opened and Wikidata does not know the pages either: anyone who reaches the
// Silo proxy can cause that, so only so often a day, to leave MDBList's limit
// for scores.

const (
	pagesAsksADay = 100
	pagesWait     = 10 * time.Second
)

func pagesKey(kind, imdb string) string { return "pages:" + kind + ":" + imdb }

// pageNamed is the page beside a score from source (by Silo's ID). The
// name's field holds a number for some sources.
func pageNamed(source, kind string, raw json.RawMessage) (pages reviewPages) {
	var name string
	if json.Unmarshal(raw, &name) != nil {
		return pages
	}
	switch source {
	case "rt_critic", "rt_audience":
		pages.RT = rtURL(name)
	case "metacritic":
		pages.Metacritic = metacriticURL(name, kind)
	case "rogerebert":
		pages.Ebert = ebertURL(name)
	}
	return pages
}

// namedPages are the kept pages of a title; none is also an answer: MDBList
// names none.
func (x *extraRatings) namedPages(ctx context.Context, kind, imdb string) (pages reviewPages, ok bool) {
	var data string
	var at int64
	err := x.store.db.QueryRowContext(ctx, ratingsSQL["extra_ratings"].get, pagesKey(kind, imdb)).Scan(&data, &at)
	if err != nil || time.Since(time.Unix(at, 0)) > ratingsCacheFor || json.Unmarshal([]byte(data), &pages) != nil {
		return reviewPages{}, false
	}
	return pages, true
}

func (x *extraRatings) keepPages(ctx context.Context, kind, imdb string, pages reviewPages) {
	data, err := json.Marshal(pages)
	if err == nil {
		_, err = x.store.db.ExecContext(ctx, ratingsSQL["extra_ratings"].put, pagesKey(kind, imdb), string(data), time.Now().Unix())
	}
	if err != nil {
		slog.Warn("extra ratings: cache", "err", err)
	}
}

// askPages asks MDBList for one title's pages, unless the day's share is
// spent; sure is whether a missing one means that there is none.
func (x *extraRatings) askPages(ctx context.Context, kind, imdb string) (pages reviewPages, sure bool) {
	x.pagesMu.Lock()
	defer x.pagesMu.Unlock()
	if pages, ok := x.namedPages(ctx, kind, imdb); ok {
		return pages, true
	}
	if ctx.Err() != nil || !x.blocked().IsZero() {
		return pages, false
	}
	if day := time.Now().UTC().Format(time.DateOnly); day != x.pagesDay {
		x.pagesDay, x.pagesAsks = day, 0
	}
	if x.pagesAsks >= pagesAsksADay {
		return pages, false
	}
	x.pagesAsks++
	ctx, cancel := context.WithTimeout(ctx, pagesWait)
	defer cancel()
	found, err := x.mdblist(ctx, kind, "imdb", []string{imdb}) // keeps the pages it finds
	if err != nil {
		return pages, false
	}
	if src, ok := found[imdb]; ok {
		x.keep(ctx, "extra_ratings", mdblistKey(kind, "imdb", imdb), src)
	}
	pages, ok := x.namedPages(ctx, kind, imdb)
	if !ok {
		x.keepPages(ctx, kind, imdb, pages)
	}
	return pages, true
}
