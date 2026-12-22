package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	pluginv1 "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginproto/silo/plugin/v1"
	"google.golang.org/grpc/codes"
	grpcstatus "google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/structpb"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

// The ratings provider (metadata_provider.v1 "ratings"): Silo asks it for
// IMDb, Rotten Tomatoes (critics and audience), Metacritic, Letterboxd, Trakt
// and Roger Ebert scores of titles another provider identified, by IMDb or
// TMDB ID. It asks the paired BadgARR
// website (POST <sync link>/ratings), which looks them up with the MDBList
// key set on its own Docker container; without one the provider stays off.
//
// Silo's rules for such providers (docs/architecture/metadata-enrichment-
// providers.md in silo-server): an item with no data means "nothing to
// find", which Silo does not ask about again for 30 days, so everything else
// is a gRPC status. RESOURCE_EXHAUSTED: a spent quota. UNAVAILABLE: an
// outage. FAILED_PRECONDITION or UNAUTHENTICATED: missing or refused keys.
// INVALID_ARGUMENT: a problem with this one title. The other RPCs answer
// empty, as Silo calls every method on every provider in a library's chain.

// ratingsWindow is how long the provider waits for more lookups to send
// with the first one. Silo's bulk pass asks for up to 100 titles at once.
const ratingsWindow = 40 * time.Millisecond

type ratingsServer struct {
	rt    *runtimeServer
	http  *http.Client
	batch *ratingsBatcher

	warnMu sync.Mutex
	warned map[codes.Code]time.Time
}

func newRatingsServer(rt *runtimeServer) *ratingsServer {
	s := &ratingsServer{rt: rt, http: &http.Client{Timeout: 90 * time.Second}, warned: map[codes.Code]time.Time{}}
	s.batch = &ratingsBatcher{window: ratingsWindow, send: s.send}
	return s
}

// ratingsKind is BadgARR's kind for Silo's item type: "" for anything but
// movies and series, which have no such scores.
func ratingsKind(itemType string) string {
	switch strings.ToLower(itemType) {
	case "movie":
		return "movie"
	case "series", "show", "tv":
		return "show"
	}
	return ""
}

// providerID reads one ID from the IDs Silo sends; a TMDB ID may come as a number.
func providerID(ids map[string]any, key string) string {
	for k, v := range ids {
		if !strings.EqualFold(k, key) {
			continue
		}
		switch t := v.(type) {
		case string:
			return strings.TrimSpace(t)
		case float64:
			if t > 0 && t == float64(int64(t)) {
				return strconv.FormatInt(int64(t), 10)
			}
		}
	}
	return ""
}

func (s *ratingsServer) GetMetadata(ctx context.Context, req *pluginv1.GetMetadataRequest) (*pluginv1.GetMetadataResponse, error) {
	kind := ratingsKind(req.GetItemType())
	ids := req.GetProviderIds().AsMap()
	item := badgekit.RatingsLookup{Kind: kind, IMDb: providerID(ids, "imdb"), TMDB: providerID(ids, "tmdb")}
	if kind == "" || (item.IMDb == "" && item.TMDB == "") {
		return &pluginv1.GetMetadataResponse{}, nil
	}
	res, err := s.batch.lookup(ctx, item)
	if err != nil {
		return nil, s.warn(err)
	}
	if res.Error != "" {
		return nil, s.warn(resultStatus(res.Error))
	}
	sources := map[string]any{}
	for _, src := range badgekit.ExtraRatingSources {
		sc, ok := res.Sources[src.ID]
		if !ok || sc.Score <= 0 || sc.Score > 100 {
			continue
		}
		entry := map[string]any{"score": sc.Score}
		if sc.Votes > 0 {
			entry["votes"] = float64(sc.Votes)
		}
		sources[src.ID] = entry
	}
	if len(sources) == 0 {
		return &pluginv1.GetMetadataResponse{}, nil // no site rated it
	}
	// Silo keeps IMDb and Rotten Tomatoes in columns of their own, read from
	// flat keys on their own scales (imdb 0-10, rt_critic and rt_audience
	// whole numbers 0-100), as Silo's MDBList plug-in sends them. A missing
	// score is left out: Silo fills empty fields only.
	values := map[string]any{"sources": sources}
	if sc, ok := res.Sources["imdb"]; ok && sc.Score > 0 && sc.Score <= 100 {
		values["imdb"] = math.Round(sc.Score*10) / 100
	}
	for _, id := range []string{"rt_critic", "rt_audience"} {
		if sc, ok := res.Sources[id]; ok && sc.Score > 0 && sc.Score <= 100 {
			values[id] = math.Round(sc.Score)
		}
	}
	ratings, err := structpb.NewStruct(values)
	if err != nil {
		return nil, grpcstatus.Error(codes.Internal, err.Error())
	}
	return &pluginv1.GetMetadataResponse{Item: &pluginv1.MetadataItem{ItemType: req.GetItemType(), Ratings: ratings}}, nil
}

// resultStatus is the status for a per-title error code from BadgARR.
func resultStatus(code string) error {
	switch code {
	case badgekit.RatingsOff:
		return grpcstatus.Error(codes.FailedPrecondition, "extra ratings are off on the BadgARR website (its admin adds an MDBList key under Settings › Connections)")
	case badgekit.RatingsKey:
		return grpcstatus.Error(codes.Unauthenticated, "MDBList refused the BadgARR website's API key")
	case badgekit.RatingsQuota:
		return grpcstatus.Error(codes.ResourceExhausted, "MDBList's limit is spent; Silo asks again later")
	case badgekit.RatingsDown:
		return grpcstatus.Error(codes.Unavailable, "MDBList did not answer the BadgARR website")
	}
	return grpcstatus.Error(codes.InvalidArgument, "BadgARR could not look this title up")
}

// warn logs a provider-wide failure at most once an hour per kind (Silo
// logs these at debug level only), and passes the status on.
func (s *ratingsServer) warn(err error) error {
	st, ok := grpcstatus.FromError(err)
	if !ok || st.Code() == codes.InvalidArgument || st.Code() == codes.Canceled || st.Code() == codes.DeadlineExceeded {
		return err
	}
	s.warnMu.Lock()
	defer s.warnMu.Unlock()
	if time.Since(s.warned[st.Code()]) > time.Hour {
		s.warned[st.Code()] = time.Now()
		s.rt.logger.Warn("badgarr ratings: no answers for now", "reason", st.Message())
	}
	return err
}

// send asks BadgARR about a batch of titles.
func (s *ratingsServer) send(ctx context.Context, items []badgekit.RatingsLookup) ([]badgekit.RatingsResult, error) {
	link, _ := s.rt.syncer.link(ctx)
	if link == "" {
		return nil, grpcstatus.Error(codes.FailedPrecondition, "the plug-in is not connected to a BadgARR website yet")
	}
	body, err := json.Marshal(badgekit.RatingsRequest{Items: items})
	if err != nil {
		return nil, grpcstatus.Error(codes.Internal, err.Error())
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(link, "/")+"/ratings", bytes.NewReader(body))
	if err != nil {
		return nil, grpcstatus.Error(codes.FailedPrecondition, "the BadgARR link is not usable")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", userAgent)
	resp, err := s.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, grpcstatus.Error(codes.Unavailable, "cannot reach BadgARR: "+netErr(err).Error()) // without the link, a secret
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, grpcstatus.Error(codes.Unavailable, "BadgARR's answer could not be read")
	}
	switch resp.StatusCode {
	case http.StatusOK:
		var out badgekit.RatingsResponse
		if err := json.Unmarshal(data, &out); err != nil || len(out.Results) != len(items) {
			return nil, grpcstatus.Error(codes.Unavailable, "BadgARR's answer could not be read")
		}
		return out.Results, nil
	case http.StatusServiceUnavailable:
		var refused struct {
			Error string `json:"error"`
			Code  string `json:"code"`
		}
		if json.Unmarshal(data, &refused) == nil && refused.Code == badgekit.RatingsOff {
			return nil, grpcstatus.Error(codes.FailedPrecondition, refused.Error)
		}
		return nil, grpcstatus.Error(codes.Unavailable, "BadgARR is not available")
	case http.StatusNotFound, http.StatusMethodNotAllowed:
		return nil, grpcstatus.Error(codes.FailedPrecondition, "this BadgARR website has no extra ratings, or does not know this plug-in's link (update BadgARR, or connect again)")
	case http.StatusTooManyRequests:
		return nil, grpcstatus.Error(codes.ResourceExhausted, "BadgARR asks the plug-in to slow down")
	}
	return nil, grpcstatus.Error(codes.Unavailable, fmt.Sprintf("BadgARR answered %d", resp.StatusCode))
}

// ---------- batching

// ratingsBatcher gathers lookups that arrive together, as Silo's bulk pass
// sends them, into one request to BadgARR: at most MaxRatingsLookups titles,
// or whatever arrived within the window.
type ratingsBatcher struct {
	window time.Duration
	send   func(context.Context, []badgekit.RatingsLookup) ([]badgekit.RatingsResult, error)

	mu    sync.Mutex
	queue []*ratingsCall
	timer *time.Timer
}

type ratingsCall struct {
	item badgekit.RatingsLookup
	done chan ratingsOutcome
}

type ratingsOutcome struct {
	res badgekit.RatingsResult
	err error
}

var errRatingsLost = grpcstatus.Error(codes.Unavailable, "BadgARR left a title unanswered")

func (b *ratingsBatcher) lookup(ctx context.Context, item badgekit.RatingsLookup) (badgekit.RatingsResult, error) {
	c := &ratingsCall{item: item, done: make(chan ratingsOutcome, 1)}
	b.mu.Lock()
	b.queue = append(b.queue, c)
	if len(b.queue) >= badgekit.MaxRatingsLookups {
		batch := b.takeLocked()
		b.mu.Unlock()
		go b.run(batch)
	} else {
		if b.timer == nil {
			b.timer = time.AfterFunc(b.window, b.flush)
		}
		b.mu.Unlock()
	}
	select {
	case o := <-c.done:
		return o.res, o.err
	case <-ctx.Done():
		return badgekit.RatingsResult{}, ctx.Err()
	}
}

func (b *ratingsBatcher) takeLocked() []*ratingsCall {
	batch := b.queue
	b.queue = nil
	if b.timer != nil {
		b.timer.Stop()
		b.timer = nil
	}
	return batch
}

func (b *ratingsBatcher) flush() {
	b.mu.Lock()
	batch := b.takeLocked()
	b.mu.Unlock()
	if len(batch) > 0 {
		b.run(batch)
	}
}

// run sends one batch. Its own deadline: a caller that gave up must not
// cut the others' answers short.
func (b *ratingsBatcher) run(batch []*ratingsCall) {
	items := make([]badgekit.RatingsLookup, len(batch))
	for i, c := range batch {
		items[i] = c.item
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	res, err := b.send(ctx, items)
	if errors.Is(err, context.DeadlineExceeded) {
		err = grpcstatus.Error(codes.Unavailable, "BadgARR took too long to answer")
	}
	for i, c := range batch {
		switch {
		case err != nil:
			c.done <- ratingsOutcome{err: err}
		case i < len(res):
			c.done <- ratingsOutcome{res: res[i]}
		default:
			c.done <- ratingsOutcome{err: errRatingsLost}
		}
	}
}

// ---------- the rest of the MetadataProvider service, answered empty

func (s *ratingsServer) Search(context.Context, *pluginv1.SearchMetadataRequest) (*pluginv1.SearchMetadataResponse, error) {
	return &pluginv1.SearchMetadataResponse{}, nil
}

func (s *ratingsServer) GetPersonDetail(context.Context, *pluginv1.GetPersonDetailRequest) (*pluginv1.GetPersonDetailResponse, error) {
	return &pluginv1.GetPersonDetailResponse{}, nil
}

func (s *ratingsServer) GetSeasons(context.Context, *pluginv1.GetSeasonsRequest) (*pluginv1.GetSeasonsResponse, error) {
	return &pluginv1.GetSeasonsResponse{}, nil
}

func (s *ratingsServer) GetEpisodes(context.Context, *pluginv1.GetEpisodesRequest) (*pluginv1.GetEpisodesResponse, error) {
	return &pluginv1.GetEpisodesResponse{}, nil
}

func (s *ratingsServer) GetImages(context.Context, *pluginv1.GetImagesRequest) (*pluginv1.GetImagesResponse, error) {
	return &pluginv1.GetImagesResponse{}, nil
}

func (s *ratingsServer) ResolveImageURL(context.Context, *pluginv1.ResolveImageURLRequest) (*pluginv1.ResolveImageURLResponse, error) {
	return &pluginv1.ResolveImageURLResponse{}, nil
}

func (s *ratingsServer) ResolveImageURLs(context.Context, *pluginv1.ResolveImageURLsRequest) (*pluginv1.ResolveImageURLsResponse, error) {
	return &pluginv1.ResolveImageURLsResponse{}, nil
}
