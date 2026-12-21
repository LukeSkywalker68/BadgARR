package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	pluginv1 "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginproto/silo/plugin/v1"
	"google.golang.org/grpc/codes"
	grpcstatus "google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/structpb"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

// fakeRatingsSite answers the plug-in's ratings requests as the website does.
type fakeRatingsSite struct {
	srv      *httptest.Server
	requests atomic.Int32
	mu       sync.Mutex
	sizes    []int
	refuse   int    // a status to answer with instead
	code     string // its "code"
	itemErr  string // an error for every title
}

func newFakeRatingsSite(t *testing.T) *fakeRatingsSite {
	f := &fakeRatingsSite{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/sync/bgr_good/ratings" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		f.requests.Add(1)
		var req badgekit.RatingsRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		f.mu.Lock()
		f.sizes = append(f.sizes, len(req.Items))
		refuse, code, itemErr := f.refuse, f.code, f.itemErr
		f.mu.Unlock()
		if refuse != 0 {
			w.WriteHeader(refuse)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "refused here", "code": code})
			return
		}
		out := badgekit.RatingsResponse{Results: make([]badgekit.RatingsResult, len(req.Items))}
		for i, it := range req.Items {
			switch {
			case itemErr != "":
				out.Results[i].Error = itemErr
			case it.IMDb == "tt0111161" || it.TMDB == "278":
				out.Results[i].Sources = map[string]badgekit.RatingScore{
					"metacritic":  {Score: 82, Votes: 25},
					"letterboxd":  {Score: 90, Votes: 900000},
					"trakt":       {Score: 89.4, Votes: 81000},
					"rogerebert":  {Score: 87.5},
					"imdb":        {Score: 71.5, Votes: 3000000},
					"rt_critic":   {Score: 89},
					"rt_audience": {Score: 97.6, Votes: 250000},
					"tomatoes":    {Score: 50}, // not one of Silo's IDs: dropped
				}
			default:
				out.Results[i].Sources = map[string]badgekit.RatingScore{}
			}
		}
		_ = json.NewEncoder(w).Encode(out)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func metadataRequest(itemType string, ids map[string]any) *pluginv1.GetMetadataRequest {
	p, _ := structpb.NewStruct(ids)
	return &pluginv1.GetMetadataRequest{ItemType: itemType, ProviderIds: p}
}

func TestRatingsProvider(t *testing.T) {
	site := newFakeRatingsSite(t)
	rt, _ := newTestRuntime(t, "http://silo.invalid")
	configure(t, rt, "k", site.srv.URL+"/sync/bgr_good")
	rp := newRatingsServer(rt)
	ctx := context.Background()

	resp, err := rp.GetMetadata(ctx, metadataRequest("movie", map[string]any{"imdb": "tt0111161", "tmdb": float64(278)}))
	if err != nil {
		t.Fatal(err)
	}
	all := resp.GetItem().GetRatings().AsMap()
	src := all["sources"].(map[string]any)
	if len(src) != 7 || src["tomatoes"] != nil || resp.GetItem().GetItemType() != "movie" {
		t.Fatalf("sources: %v", src)
	}
	// Silo's own columns: IMDb out of 10, Rotten Tomatoes whole numbers.
	if all["imdb"] != 7.15 || all["rt_critic"] != 89.0 || all["rt_audience"] != 98.0 || all["tmdb"] != nil {
		t.Errorf("flat ratings: %v", all)
	}
	if im := src["imdb"].(map[string]any); im["score"] != 71.5 || im["votes"] != 3000000.0 {
		t.Errorf("imdb: %v", im)
	}
	if mc := src["metacritic"].(map[string]any); mc["score"] != 82.0 || mc["votes"] != 25.0 {
		t.Errorf("metacritic: %v", mc)
	}
	if re := src["rogerebert"].(map[string]any); re["score"] != 87.5 || re["votes"] != nil {
		t.Errorf("roger ebert: %v", re)
	}

	// A title no site rated is an empty answer, not an error.
	if resp, err = rp.GetMetadata(ctx, metadataRequest("series", map[string]any{"tmdb": "1399"})); err != nil || resp.GetItem() != nil {
		t.Errorf("unrated: %v %v", resp, err)
	}
	// Episodes, people and titles without IDs never reach BadgARR.
	before := site.requests.Load()
	for _, req := range []*pluginv1.GetMetadataRequest{
		metadataRequest("episode", map[string]any{"imdb": "tt0111161"}),
		metadataRequest("person", map[string]any{"imdb": "nm0000151"}),
		metadataRequest("movie", map[string]any{"tvdb": "81189"}),
	} {
		if resp, err := rp.GetMetadata(ctx, req); err != nil || resp.GetItem() != nil {
			t.Errorf("%s: %v %v", req.GetItemType(), resp, err)
		}
	}
	if site.requests.Load() != before {
		t.Error("BadgARR was asked about titles it cannot rate")
	}

	// The other methods answer empty, as Silo calls them on every provider.
	if r, err := rp.Search(ctx, &pluginv1.SearchMetadataRequest{}); err != nil || len(r.GetResults()) != 0 {
		t.Errorf("Search: %v %v", r, err)
	}
	if _, err := rp.GetImages(ctx, &pluginv1.GetImagesRequest{}); err != nil {
		t.Errorf("GetImages: %v", err)
	}
}

// Lookups that arrive together go to BadgARR in one request.
func TestRatingsProviderBatches(t *testing.T) {
	site := newFakeRatingsSite(t)
	rt, _ := newTestRuntime(t, "http://silo.invalid")
	configure(t, rt, "k", site.srv.URL+"/sync/bgr_good")
	rp := newRatingsServer(rt)
	rp.batch.window = 200 * time.Millisecond

	const n = badgekit.MaxRatingsLookups + 30
	var wg sync.WaitGroup
	var rated atomic.Int32
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			ids := map[string]any{"imdb": "tt0111161"}
			if i%2 == 1 {
				ids = map[string]any{"imdb": "tt0068646"}
			}
			resp, err := rp.GetMetadata(context.Background(), metadataRequest("movie", ids))
			if err != nil {
				t.Error(err)
				return
			}
			if resp.GetItem() != nil {
				rated.Add(1)
			}
		}(i)
	}
	wg.Wait()
	site.mu.Lock()
	sizes := append([]int(nil), site.sizes...)
	site.mu.Unlock()
	if len(sizes) != 2 || sizes[0]+sizes[1] != n || (sizes[0] != badgekit.MaxRatingsLookups && sizes[1] != badgekit.MaxRatingsLookups) {
		t.Errorf("batches %v, want one of %d and the rest", sizes, badgekit.MaxRatingsLookups)
	}
	if rated.Load() != n/2 {
		t.Errorf("%d rated, want %d", rated.Load(), n/2)
	}
}

// Each failure gets the status Silo's rules ask for.
func TestRatingsProviderErrors(t *testing.T) {
	site := newFakeRatingsSite(t)
	rt, _ := newTestRuntime(t, "http://silo.invalid")
	rp := newRatingsServer(rt)
	ctx := context.Background()
	movie := metadataRequest("movie", map[string]any{"imdb": "tt0111161"})
	code := func() codes.Code {
		t.Helper()
		_, err := rp.GetMetadata(ctx, movie)
		return grpcstatus.Code(err)
	}

	if c := code(); c != codes.FailedPrecondition {
		t.Errorf("not connected: %v", c)
	}
	configure(t, rt, "k", site.srv.URL+"/sync/bgr_good")
	set := func(refuse int, c, itemErr string) {
		site.mu.Lock()
		site.refuse, site.code, site.itemErr = refuse, c, itemErr
		site.mu.Unlock()
	}
	for _, c := range []struct {
		refuse  int
		code    string
		itemErr string
		want    codes.Code
	}{
		{http.StatusServiceUnavailable, badgekit.RatingsOff, "", codes.FailedPrecondition},
		{http.StatusServiceUnavailable, "", "", codes.Unavailable},
		{http.StatusTooManyRequests, "", "", codes.ResourceExhausted},
		{http.StatusInternalServerError, "", "", codes.Unavailable},
		{0, "", badgekit.RatingsQuota, codes.ResourceExhausted},
		{0, "", badgekit.RatingsKey, codes.Unauthenticated},
		{0, "", badgekit.RatingsDown, codes.Unavailable},
		{0, "", badgekit.RatingsOff, codes.FailedPrecondition},
		{0, "", badgekit.RatingsBad, codes.InvalidArgument},
	} {
		set(c.refuse, c.code, c.itemErr)
		if got := code(); got != c.want {
			t.Errorf("%d %q %q: %v, want %v", c.refuse, c.code, c.itemErr, got, c.want)
		}
	}
	// An older BadgARR without the route.
	set(0, "", "")
	configure(t, rt, "k", site.srv.URL+"/sync/bgr_old")
	if c := code(); c != codes.FailedPrecondition {
		t.Errorf("no route: %v", c)
	}
	// BadgARR down.
	configure(t, rt, "k", "http://127.0.0.1:1/sync/bgr_good")
	if c := code(); c != codes.Unavailable {
		t.Errorf("unreachable: %v", c)
	}
	// A caller that gives up gets its own context's error.
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := rp.GetMetadata(cctx, movie); grpcstatus.Code(err) != codes.Canceled && err != context.Canceled {
		t.Errorf("cancelled: %v", err)
	}
}
