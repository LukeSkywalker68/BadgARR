// Package badgekit holds what the BadgARR website and its Silo plug-in share:
// Silo's poster badge values, the rating badges, badge sizes and the formats
// the two speak (sync link, pairing).
package badgekit

// Target is one Silo poster-badge value that can carry an image: a badge id
// from contracts/settings/v1/schemas/card-overlays.json and a value key from
// docs/architecture/card-overlays.md ("Value keys"). Keys must equal what the
// Silo API sends in overlay_summary, because clients match them exactly.
type Target struct {
	Badge   string   `json:"badge"`
	Key     string   `json:"key"`
	Label   string   `json:"label"`
	Samples []string `json:"-"` // release-name tokens a Nuvio regex for this value should match
	Aliases []string `json:"-"` // normalized badge names that mean this value
	// Parts marks a combined value (such as "DV HDR10"). Combined values take
	// the image of a dedicated combined Nuvio badge, or else the first part's.
	Parts []string `json:"parts,omitempty"`
	// RequireName accepts a badge only when its name contains one of the
	// aliases, for values whose release-name tokens are ambiguous (a "TS"
	// badge usually means Telesync, not the M2TS container).
	RequireName bool `json:"-"`
}

// ID is the stable identifier the UI and the apply request use.
func (t Target) ID() string { return t.Badge + "|" + t.Key }

// BadgeLabels are the names the Silo admin UI uses for each badge.
var BadgeLabels = map[string]string{
	"resolution":     "Resolution",
	"hdr":            "HDR / Dolby Vision",
	"audio":          "Audio format",
	"audio_channels": "Audio channels",
	"video_codec":    "Video codec",
	"container":      "Container",
	"release_type":   "Release type",
	"edition":        "Edition",
	"aspect_ratio":   "Aspect ratio",
}

// DefaultPositions mirror the Silo web registry (web/src/lib/overlays/registry),
// used only when the stored document has no entry for a badge yet.
var DefaultPositions = map[string]string{
	"resolution":     "top-left",
	"hdr":            "top-left",
	"audio":          "top-left",
	"audio_channels": "top-left",
	"video_codec":    "top-left",
	"container":      "bottom-left",
	"release_type":   "bottom-left",
	"edition":        "bottom-left",
	"aspect_ratio":   "bottom-right",
}

func t(badge, key string, samples []string, aliases ...string) Target {
	return Target{Badge: badge, Key: key, Label: key, Samples: samples, Aliases: aliases}
}

func combo(badge, key string, samples []string, parts ...string) Target {
	return Target{Badge: badge, Key: key, Label: key, Samples: samples, Parts: parts}
}

// Targets lists every value key Silo can attach an image to. Values come
// from internal/overlays/summary.go and internal/naming/variants.go in
// silo-server.
var Targets = []Target{
	// resolution: normalizeResolution ("4k"/"uhd" become "2160p").
	t("resolution", "2160p", []string{"2160p", "4K", "UHD"}, "4k", "2160p", "uhd", "4kuhd", "uhd4k"),
	t("resolution", "1440p", []string{"1440p"}, "1440p", "2k", "qhd"),
	t("resolution", "1080p", []string{"1080p", "1080i"}, "1080p", "fhd", "fullhd", "1080"),
	t("resolution", "720p", []string{"720p"}, "720p", "hd", "720"),
	t("resolution", "576p", []string{"576p"}, "576p", "576"),
	t("resolution", "480p", []string{"480p"}, "480p", "sd", "480"),

	// hdr: normalizeHDR.
	t("hdr", "DV", []string{"DV", "DoVi", "Dolby.Vision"}, "dv", "dolbyvision", "dovi"),
	t("hdr", "HDR10+", []string{"HDR10+", "HDR10Plus"}, "hdr10+", "hdr10plus"),
	t("hdr", "HDR10", []string{"HDR10"}, "hdr10"),
	t("hdr", "HLG", []string{"HLG"}, "hlg"),
	t("hdr", "HDR", []string{"HDR"}, "hdr"),
	combo("hdr", "DV HDR10", []string{"DV.HDR10"}, "DV", "HDR10"),
	combo("hdr", "DV HDR10+", []string{"DV.HDR10+"}, "DV", "HDR10+"),
	combo("hdr", "DV HLG", []string{"DV.HLG"}, "DV", "HLG"),

	// audio: normalizeAudioCandidates.
	t("audio", "Atmos", []string{"Atmos"}, "atmos", "dolbyatmos"),
	t("audio", "TrueHD", []string{"TrueHD"}, "truehd", "dolbytruehd"),
	t("audio", "DTS-HD", []string{"DTS-HD.MA", "DTS-HD", "DTS-X", "DTS:X"}, "dtshd", "dtshdma", "dtshdmasteraudio"),
	t("audio", "DTS", []string{"DTS"}, "dts"),
	t("audio", "EAC3", []string{"EAC3", "DDP", "DD+", "E-AC-3"}, "eac3", "ddp", "dd+", "dolbydigitalplus", "ddplus"),
	t("audio", "AC3", []string{"AC3", "DD", "Dolby.Digital"}, "ac3", "dd", "dolbydigital"),
	t("audio", "AAC", []string{"AAC"}, "aac"),
	t("audio", "FLAC", []string{"FLAC"}, "flac"),

	// audio_channels: normalizeAudioChannels.
	t("audio_channels", "7.1", []string{"7.1", "7 1"}, "71"),
	t("audio_channels", "6.1", []string{"6.1"}, "61"),
	t("audio_channels", "5.1", []string{"5.1", "5 1"}, "51"),
	t("audio_channels", "Stereo", []string{"2.0", "Stereo"}, "20", "stereo"),
	t("audio_channels", "Mono", []string{"1.0", "Mono"}, "10", "mono"),

	// video_codec: normalizeVideoCodec.
	t("video_codec", "H.265", []string{"HEVC", "x265", "H.265", "H265"}, "hevc", "h265", "x265"),
	t("video_codec", "H.264", []string{"AVC", "x264", "H.264", "H264"}, "avc", "h264", "x264"),
	t("video_codec", "AV1", []string{"AV1"}, "av1"),
	t("video_codec", "VP9", []string{"VP9"}, "vp9"),
	t("video_codec", "MPEG-4", []string{"XviD", "DivX"}, "xvid", "divx", "mpeg4"),
	t("video_codec", "MPEG-2", []string{"MPEG2", "MPEG-2"}, "mpeg2"),
	t("video_codec", "VC-1", []string{"VC-1", "VC1"}, "vc1"),

	// container: normalizeContainer (upper-cased extension).
	named(t("container", "MKV", []string{"MKV"}, "mkv")),
	named(t("container", "MP4", []string{"MP4"}, "mp4")),
	named(t("container", "AVI", []string{"AVI"}, "avi")),
	named(t("container", "M2TS", []string{"M2TS"}, "m2ts")),
	named(t("container", "WEBM", []string{"WEBM"}, "webm")),

	// release_type: normalizeReleaseType.
	t("release_type", "REMUX", []string{"REMUX", "BDRemux"}, "remux", "bdremux"),
	t("release_type", "BluRay", []string{"BluRay", "Blu-Ray", "BDRip", "BRRip"}, "bluray", "bdrip", "brrip", "bd"),
	t("release_type", "WEB-DL", []string{"WEB-DL", "WEBDL"}, "webdl", "web"),
	t("release_type", "WEBRip", []string{"WEBRip"}, "webrip"),
	t("release_type", "HDTV", []string{"HDTV"}, "hdtv"),
	t("release_type", "DVD", []string{"DVDRip", "DVD"}, "dvd", "dvdrip"),

	// edition: naming.EditionDisplayLabel.
	t("edition", "IMAX Enhanced", []string{"IMAX.Enhanced"}, "imaxenhanced"),
	t("edition", "IMAX", []string{"IMAX"}, "imax"),
	t("edition", "Director's Cut", []string{"Directors.Cut", "Director's Cut"}, "directorscut", "dc"),
	named(t("edition", "Extended Directors Cut", []string{"Extended.Directors.Cut"}, "extendeddirectorscut")),
	t("edition", "Extended", []string{"Extended", "Extended.Edition"}, "extended", "extendededition", "extendedcut"),
	t("edition", "Theatrical", []string{"Theatrical"}, "theatrical", "theatricalcut"),
	t("edition", "Unrated", []string{"Unrated"}, "unrated"),
	t("edition", "Uncut", []string{"Uncut"}, "uncut"),
	t("edition", "Remastered", []string{"Remastered"}, "remastered", "remaster"),
	named(t("edition", "Restored", []string{"Restored"}, "restored")),
	t("edition", "Open Matte", []string{"Open.Matte"}, "openmatte"),
	named(t("edition", "Special Edition", []string{"Special.Edition"}, "specialedition", "special")),
	named(t("edition", "Collector's Edition", []string{"Collectors.Edition"}, "collectorsedition", "collector")),
	named(t("edition", "Ultimate Edition", []string{"Ultimate.Edition"}, "ultimateedition", "ultimate")),
	t("edition", "Final Cut", []string{"Final.Cut"}, "finalcut"),
	t("edition", "Hybrid", []string{"Hybrid"}, "hybrid"),
	t("edition", "Fan Edit", []string{"Fan.Edit"}, "fanedit"),
	t("edition", "Black and White", []string{"Black.and.White"}, "blackandwhite"),
	t("edition", "Despecialized", []string{"Despecialized"}, "despecialized"),
}

func named(tg Target) Target { tg.RequireName = true; return tg }

// TargetByID finds a target by its id (badge|key).
var TargetByID = func() map[string]Target {
	m := make(map[string]Target, len(Targets))
	for _, tg := range Targets {
		m[tg.ID()] = tg
	}
	return m
}()

// BadgeOrder is the order the pages list badges in.
var BadgeOrder = []string{"resolution", "hdr", "audio", "audio_channels", "video_codec", "container", "release_type", "edition", "aspect_ratio"}
