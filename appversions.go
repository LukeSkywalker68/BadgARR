package main

import (
	"cmp"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// A title with several files (editions, or versions of one). Silo's overlay
// summary is its best file's, and an app never says which one is picked on
// its page, so the badges show what is right for all of them: each
// resolution there is, and of the rest what every file has. The values are
// worked out as in webplayer.js (versionList), after Silo's own
// internal/overlays/summary.go.

type siloVersion struct {
	Resolution string      `json:"resolution"`
	HDR        bool        `json:"hdr"`
	CodecVideo string      `json:"codec_video"`
	CodecAudio string      `json:"codec_audio"`
	Container  string      `json:"container"`
	Edition    string      `json:"edition_key"`
	FileName   string      `json:"file_name"`
	FilePath   string      `json:"file_path"`
	Video      []siloVideo `json:"video_tracks"`
	Audio      []siloAudio `json:"audio_tracks"`
}

type siloVideo struct {
	Codec       string  `json:"codec"`
	Range       string  `json:"video_range_type"`
	Transfer    string  `json:"color_transfer"`
	DolbyVision string  `json:"dolby_vision"`
	DVProfile   float64 `json:"dv_profile"`
	HDR10Plus   bool    `json:"hdr10_plus"`
}

type siloAudio struct {
	Codec         string  `json:"codec"`
	Profile       string  `json:"profile"`
	Title         string  `json:"title"`
	EmbeddedTitle string  `json:"embedded_title"`
	Channels      float64 `json:"channels"`
	Default       bool    `json:"default"`
}

// quality is what the badges say about a title's files: one has what is
// right for all of them, and looks each resolution with its HDR and audio,
// the best first. For a title with one file, or several alike, both are
// Silo's own summary.
func (t *siloTitle) quality() (one siloOverlay, looks []siloOverlay) {
	one = t.Overlay
	if len(t.Versions) < 2 {
		return one, []siloOverlay{one}
	}
	files := make([]siloOverlay, len(t.Versions))
	for i, v := range t.Versions {
		files[i] = v.summary()
	}
	for _, f := range []func(*siloOverlay) *string{
		func(o *siloOverlay) *string { return &o.Resolution },
		func(o *siloOverlay) *string { return &o.HDR },
		func(o *siloOverlay) *string { return &o.Audio },
		func(o *siloOverlay) *string { return &o.Channels },
		func(o *siloOverlay) *string { return &o.Codec },
		func(o *siloOverlay) *string { return &o.Container },
		func(o *siloOverlay) *string { return &o.ReleaseType },
		func(o *siloOverlay) *string { return &o.Edition },
	} {
		first := *f(&files[0])
		if first == "" || slices.ContainsFunc(files, func(o siloOverlay) bool { return *f(&o) != first }) {
			*f(&one) = ""
		}
	}
	for _, o := range files {
		look := siloOverlay{Resolution: o.Resolution, HDR: o.HDR, Audio: o.Audio}
		if !slices.Contains(looks, look) {
			looks = append(looks, look)
		}
	}
	if len(looks) == 1 {
		return one, []siloOverlay{t.Overlay}
	}
	slices.SortStableFunc(looks, func(a, b siloOverlay) int { return cmp.Compare(lines(b.Resolution), lines(a.Resolution)) })
	return one, looks
}

// lines is a resolution's height: 2160 for "2160p".
func lines(resolution string) int {
	n, _ := strconv.Atoi(strings.TrimRight(resolution, "pi"))
	return n
}

// summary is a file's values: resolution, HDR and audio by the names Silo's
// poster badges have for them, the rest only to compare with other files.
func (v siloVersion) summary() siloOverlay {
	res := strings.ToLower(strings.TrimSpace(v.Resolution))
	if res == "4k" || res == "uhd" {
		res = "2160p"
	}
	return siloOverlay{
		Resolution: res, HDR: v.hdr(), Audio: v.audio(), Channels: v.channels(), Codec: v.codec(),
		Container: strings.ToUpper(strings.TrimSpace(v.Container)), ReleaseType: v.release(), Edition: strings.ToLower(strings.TrimSpace(v.Edition)),
	}
}

var (
	hdr10Range = regexp.MustCompile(`^HDR10$|WithHDR10$`)
	hlgRange   = regexp.MustCompile(`^HLG$|WithHLG$`)
)

func (v siloVersion) hdr() string {
	dv, kind := false, ""
	for _, t := range v.Video {
		dv = dv || strings.TrimSpace(t.DolbyVision) != "" || t.DVProfile > 0 || strings.HasPrefix(t.Range, "DOVI")
		if kind != "" {
			continue
		}
		transfer := strings.ToLower(t.Transfer)
		switch {
		case t.HDR10Plus || strings.Contains(t.Range, "HDR10Plus"):
			kind = "HDR10+"
		case hdr10Range.MatchString(t.Range):
			kind = "HDR10"
		case hlgRange.MatchString(t.Range):
			kind = "HLG"
		case strings.Contains(transfer, "smpte2084"):
			kind = "HDR10"
		case strings.Contains(transfer, "arib-std-b67"):
			kind = "HLG"
		}
	}
	switch {
	case dv:
		return strings.TrimSpace("DV " + kind)
	case kind == "" && v.HDR:
		return "HDR"
	}
	return kind
}

var audioNames = []struct {
	is   *regexp.Regexp
	name string
}{
	{regexp.MustCompile(`atmos`), "Atmos"}, {regexp.MustCompile(`truehd`), "TrueHD"}, {regexp.MustCompile(`dts-hd|dts:x|dtsx`), "DTS-HD"},
	{regexp.MustCompile(`dts`), "DTS"}, {regexp.MustCompile(`eac3|e-ac-3|dd\+`), "EAC3"}, {regexp.MustCompile(`ac3|ac-3`), "AC3"},
	{regexp.MustCompile(`aac`), "AAC"}, {regexp.MustCompile(`flac`), "FLAC"},
}

// audioName is the audio format the first of these texts names.
func audioName(texts ...string) string {
	for _, t := range texts {
		t = strings.ToLower(t)
		for _, a := range audioNames {
			if a.is.MatchString(t) {
				return a.name
			}
		}
	}
	return ""
}

// format is a track's audio format; its title only refines a codec it can
// belong to.
func (t siloAudio) format() string {
	if strings.Contains(strings.ToLower(t.Profile), "atmos") {
		return "Atmos"
	}
	codec, title := audioName(t.Codec), audioName(t.Title, t.EmbeddedTitle)
	if codec == "" || codec == "DTS" && title == "DTS-HD" || (codec == "EAC3" || codec == "TrueHD") && title == "Atmos" {
		return title
	}
	return codec
}

func (v siloVersion) audio() string {
	first, preset := "", false
	for _, t := range v.Audio {
		f := t.format()
		if t.Default {
			if preset = true; f != "" {
				return f
			}
		}
		first = cmp.Or(first, f)
	}
	if preset {
		return cmp.Or(audioName(v.CodecAudio), first)
	}
	return cmp.Or(first, audioName(v.CodecAudio))
}

func (v siloVersion) channels() string {
	n := 0.0
	for _, t := range v.Audio {
		if t.Default && t.Channels > 0 {
			n = t.Channels
			break
		}
		n = max(n, t.Channels)
	}
	if n <= 0 {
		return ""
	}
	return strconv.Itoa(int(n))
}

var videoCodecs = map[string]string{"h265": "HEVC", "h.265": "HEVC", "x265": "HEVC", "h.264": "H264", "avc": "H264", "x264": "H264", "xvid": "MPEG4"}

func (v siloVersion) codec() string {
	c := ""
	for _, t := range v.Video {
		c = cmp.Or(c, strings.TrimSpace(t.Codec))
	}
	c = strings.ToLower(cmp.Or(c, strings.TrimSpace(v.CodecVideo)))
	return cmp.Or(videoCodecs[c], strings.ToUpper(c))
}

var (
	releaseWord  = regexp.MustCompile(`(?i)\b(?:BluRay|BDRip|WEB-DL|WEBRip|HDTV|DVDRip|BRRip|REMUX)\b`)
	releaseNames = map[string]string{"bdrip": "bluray", "brrip": "bluray"}
)

// release is where a file came from, by its name, which Silo gives only to
// those who may see file paths.
func (v siloVersion) release() string {
	name := path.Base(strings.ReplaceAll(cmp.Or(v.FileName, v.FilePath), `\`, "/"))
	word := strings.ToLower(releaseWord.FindString(strings.TrimSuffix(name, path.Ext(name))))
	return cmp.Or(releaseNames[word], word)
}
