package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"regexp"
	"time"
)

// Roger Ebert's reviews: the address of a title's review, for the link on
// the web player's Reception look. It has words of its own ("resident-evil-
// zach-cregger-movie-review-2026"), so it cannot be made from the title, but
// MDBList names it beside the score. BadgARR keeps it with MDBList's other
// answers, as long as those (7 days). For a title looked up longer ago it
// asks again when its page is opened: anyone who reaches the Silo proxy can
// cause that, so only so often a day, to leave MDBList's limit for scores.

const (
	reviewAsksADay = 100
	reviewWait     = 10 * time.Second
)

// ebertReview is a review as MDBList (or Wikidata) names it, some with the
// path; only this shape goes in a link.
var ebertReview = regexp.MustCompile(`^(?:https?://(?:www\.)?rogerebert\.com)?/?(?:reviews/)?([A-Za-z0-9][A-Za-z0-9._~-]{1,200})/?$`)

// ebertURL is the address of a named review, "" when the name is none.
func ebertURL(name string) string {
	m := ebertReview.FindStringSubmatch(name)
	if m == nil || m[1] == "reviews" {
		return ""
	}
	return "https://www.rogerebert.com/reviews/" + m[1]
}

func reviewKey(kind, imdb string) string { return "review:" + kind + ":" + imdb }

// keptReview is the kept address of a title's review; "" is also an answer:
// MDBList names none.
func (x *extraRatings) keptReview(ctx context.Context, kind, imdb string) (page string, ok bool) {
	var at int64
	err := x.store.db.QueryRowContext(ctx, ratingsSQL["extra_ratings"].get, reviewKey(kind, imdb)).Scan(&page, &at)
	if err != nil || time.Since(time.Unix(at, 0)) > ratingsCacheFor {
		return "", false
	}
	return page, true
}

func (x *extraRatings) keepReview(ctx context.Context, kind, imdb, page string) {
	if _, err := x.store.db.ExecContext(ctx, ratingsSQL["extra_ratings"].put, reviewKey(kind, imdb), page, time.Now().Unix()); err != nil {
		slog.Warn("extra ratings: cache", "err", err)
	}
}

// noteReview keeps the review a title's MDBList answer names, if any. The
// name's field holds a number for some other sources.
func (x *extraRatings) noteReview(ctx context.Context, kind, imdb string, raw json.RawMessage) {
	var name string
	if !imdbIDPattern.MatchString(imdb) || json.Unmarshal(raw, &name) != nil {
		return
	}
	if page := ebertURL(name); page != "" {
		x.keepReview(ctx, kind, imdb, page)
	}
}

// askReview asks MDBList for the address of one title's review, unless the
// day's share is spent; sure is whether "" means that there is none.
func (x *extraRatings) askReview(ctx context.Context, kind, imdb string) (page string, sure bool) {
	x.reviewMu.Lock()
	defer x.reviewMu.Unlock()
	if page, ok := x.keptReview(ctx, kind, imdb); ok {
		return page, true
	}
	if ctx.Err() != nil || !x.blocked().IsZero() {
		return "", false
	}
	if day := time.Now().UTC().Format(time.DateOnly); day != x.reviewDay {
		x.reviewDay, x.reviewAsks = day, 0
	}
	if x.reviewAsks >= reviewAsksADay {
		return "", false
	}
	x.reviewAsks++
	ctx, cancel := context.WithTimeout(ctx, reviewWait)
	defer cancel()
	found, err := x.mdblist(ctx, kind, "imdb", []string{imdb}) // keeps the review it finds
	if err != nil {
		return "", false
	}
	if src, ok := found[imdb]; ok {
		x.keep(ctx, "extra_ratings", mdblistKey(kind, "imdb", imdb), src)
	}
	page, ok := x.keptReview(ctx, kind, imdb)
	if !ok {
		x.keepReview(ctx, kind, imdb, "")
	}
	return page, true
}
