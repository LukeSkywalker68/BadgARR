package badgekit

// Extra ratings: IMDb, Rotten Tomatoes (critics and audience), Metacritic,
// Letterboxd, Trakt and Roger Ebert scores for titles Silo already identified. The plug-in serves them to Silo as a
// metadata provider; it asks the website, which looks them up with the
// MDBList API key (and Trakt client ID) of its own Docker container, so the
// keys never leave that container. The plug-in posts a RatingsRequest to
// its sync link + "/ratings" and gets a RatingsResponse, one result per item
// in the same order.

// MaxRatingsLookups is the most titles one request may ask about: Silo's
// bulk enrichment pass looks up at most this many at once.
const MaxRatingsLookups = 100

// RatingsLookup is one title: its kind (movie or show) and the IDs Silo has.
type RatingsLookup struct {
	Kind string `json:"kind"`
	IMDb string `json:"imdb,omitempty"`
	TMDB string `json:"tmdb,omitempty"`
}

// RatingScore is one source's score on Silo's common 0-100 scale, and how
// many votes made it (0 when unknown).
type RatingScore struct {
	Score float64 `json:"score"`
	Votes int64   `json:"votes,omitempty"`
}

// RatingsResult answers one lookup: the sources that rated the title (none
// when no site did), or Error, one of the Ratings* codes.
type RatingsResult struct {
	Sources map[string]RatingScore `json:"sources,omitempty"`
	Error   string                 `json:"error,omitempty"`
}

// The error codes of a RatingsResult, and of a refused request's "code".
const (
	RatingsOff   = "off"   // no MDBList key on this website, or not for this server
	RatingsQuota = "quota" // MDBList's daily or 5-minute limit is spent
	RatingsKey   = "key"   // MDBList refused the key
	RatingsDown  = "down"  // MDBList did not answer
	RatingsBad   = "bad"   // this title's IDs are unusable
)

// RatingsRequest and RatingsResponse are what the plug-in sends and gets back.
type RatingsRequest struct {
	Items []RatingsLookup `json:"items"`
}

type RatingsResponse struct {
	Results []RatingsResult `json:"results"`
}

// ExtraRatingSource is a source the plug-in declares to Silo: its ID, name
// and the scale Silo shows it on.
type ExtraRatingSource struct {
	ID      string
	Name    string
	Scale   float64
	Percent bool
}

// ExtraRatingSources are the sources BadgARR looks up, by the IDs Silo knows
// them by. IMDb is Silo's own; Rotten Tomatoes' two the plug-in declares
// (manifest rating_sources), as Silo keeps them only from a provider that does.
var ExtraRatingSources = []ExtraRatingSource{
	{ID: "imdb", Name: "IMDb", Scale: 10},
	{ID: "rt_critic", Name: "Rotten Tomatoes critics", Scale: 100, Percent: true},
	{ID: "rt_audience", Name: "Rotten Tomatoes audience", Scale: 100, Percent: true},
	{ID: "metacritic", Name: "Metacritic", Scale: 100},
	{ID: "letterboxd", Name: "Letterboxd", Scale: 5},
	{ID: "trakt", Name: "Trakt", Scale: 100, Percent: true},
	{ID: "rogerebert", Name: "Roger Ebert", Scale: 4},
}
