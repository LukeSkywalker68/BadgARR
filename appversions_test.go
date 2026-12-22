package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// files is a film with these files.
func files(t *testing.T, versions ...string) *siloTitle {
	t.Helper()
	return film(t, strings.Replace(appFilm, `"title": "A Film",`, `"versions": [`+strings.Join(versions, ",")+`],`, 1))
}

const (
	file4K = `{"file_id": "1", "resolution": "4K", "hdr": true, "codec_video": "hevc", "codec_audio": "truehd", "container": "mkv", "file_name": "A.Film.2160p.BluRay.mkv",
		"video_tracks": [{"codec": "hevc", "dolby_vision": "Profile 8", "video_range_type": "DOVIWithHDR10Plus"}], "audio_tracks": [{"codec": "truehd", "title": "Atmos", "channels": 8, "default": true}]}`
	fileHD = `{"file_id": "2", "resolution": "1080p", "hdr": false, "codec_video": "h264", "codec_audio": "ac3", "container": "MKV", "file_name": "A.Film.1080p.BDRip.mkv",
		"video_tracks": [{"codec": "h264"}], "audio_tracks": [{"codec": "ac3", "channels": 6, "default": true}]}`
)

// The apps don't say which version is picked, so what the badges say is
// right for every one.
func TestAppVersions(t *testing.T) {
	doc := images(false, map[string]map[string]any{
		"resolution": {"2160p": "r4k", "1080p": "rhd"}, "hdr": {"DV HDR10+": "dv", "HDR10": "hdr"}, "audio": {"Atmos": "atmos", "AC3": "ac3"},
		"audio_channels": {"7.1": "71"}, "video_codec": {"H.265": "hevc"}, "container": {"MKV": "mkv"}, "release_type": {"BluRay": "bluray"}, "edition": {"IMAX": "imax"},
	})
	both := images(true, map[string]map[string]any{"resolution_hdr": {"2160p DV HDR10+": "dv4k", "1080p": "hd"}, "resolution": {"2160p": "r4k", "1080p": "rhd"}, "audio": {"Atmos": "atmos"}})
	with := func(file string, change ...string) string { return strings.NewReplacer(change...).Replace(file) }
	all := "resolution=silo:r4k hdr=silo:dv audio=silo:atmos audio_channels=silo:71 video_codec=silo:hevc container=silo:mkv release_type=silo:bluray"
	for _, c := range []struct {
		name  string
		title *siloTitle
		doc   *overlayDoc
		want  string
	}{
		{"one file", files(t, file4K), doc, all},
		{"two alike", files(t, file4K, file4K), doc, all},
		// Whichever comes first, the best one does here.
		{"4K and 1080p", files(t, fileHD, file4K), doc, "resolution=silo:r4k resolution=silo:rhd container=silo:mkv release_type=silo:bluray"},
		{"another sound", files(t, file4K, with(file4K, `"title": "Atmos", "channels": 8`, `"channels": 6`)), doc,
			"resolution=silo:r4k hdr=silo:dv video_codec=silo:hevc container=silo:mkv release_type=silo:bluray"},
		{"another HDR", files(t, file4K, with(file4K, `"dolby_vision": "Profile 8", "video_range_type": "DOVIWithHDR10Plus"`, `"video_range_type": "HDR10"`)), doc,
			"resolution=silo:r4k audio=silo:atmos audio_channels=silo:71 video_codec=silo:hevc container=silo:mkv release_type=silo:bluray"},
		{"files without names", files(t, with(file4K, "file_name", "x"), with(fileHD, "file_name", "x")), doc, "resolution=silo:r4k resolution=silo:rhd container=silo:mkv"},
		// Only "4K" would be wrong for the other one.
		{"a resolution without an image", files(t, file4K, with(fileHD, "1080p", "720p")), doc, "container=silo:mkv release_type=silo:bluray"},
		{"a resolution not known", files(t, file4K, with(fileHD, `"1080p"`, `""`)), doc, "container=silo:mkv release_type=silo:bluray"},
		{"a combined badge", files(t, file4K, fileHD), both, "resolution=silo:dv4k resolution=silo:hd"},
		{"a combined badge without the other's image", files(t, file4K, with(fileHD, `"hdr": false`, `"hdr": true`)), both, "resolution=silo:r4k resolution=silo:rhd"},
	} {
		ri := defaultRatingIcons()
		ri.AppBadges = []string{"resolution", "hdr", "audio", "audio_channels", "video_codec", "container", "release_type", "edition"}
		if got := shown(appRows(ri, c.title, c.doc, nil)); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, c.want)
		}
	}
}

// A file's values, as the web player works them out (webplayer.js).
func TestVersionSummary(t *testing.T) {
	for _, c := range []struct{ file, want string }{
		{file4K, "2160p|DV HDR10+|Atmos|8|HEVC|MKV|bluray|"},
		{fileHD, "1080p||AC3|6|H264|MKV|bluray|"},
		{`{"resolution": "UHD", "hdr": true, "codec_video": "x265", "codec_audio": "eac3", "file_path": "C:\\films\\a\\Film.WEB-DL.mkv", "edition_key": "IMAX"}`, "2160p|HDR|EAC3||HEVC||web-dl|imax"},
		{`{"video_tracks": [{"video_range_type": "HLG"}], "audio_tracks": [{"codec": "dts", "title": "DTS-HD MA 5.1"}, {"codec": "aac", "channels": 2}]}`, "|HLG|DTS-HD|2||||"},
		{`{"video_tracks": [{"color_transfer": "smpte2084"}], "audio_tracks": [{"codec": "eac3", "profile": "Dolby Digital Plus + Dolby Atmos"}]}`, "|HDR10|Atmos|||||"},
		{`{"video_tracks": [{"color_transfer": "arib-std-b67"}, {"video_range_type": "HDR10"}], "audio_tracks": [{"codec": "opus", "title": "Commentary"}]}`, "|HLG||||||"},
		{`{"video_tracks": [{"dv_profile": 5}], "codec_audio": "flac", "audio_tracks": [{"codec": "ac3", "title": "Atmos"}, {"codec": "opus", "default": true}]}`, "|DV|FLAC|||||"},
		{`{"video_tracks": [{"hdr10_plus": true}], "codec_audio": "opus", "audio_tracks": [{"codec": "aac"}, {"default": true}]}`, "|HDR10+|AAC|||||"},
		{`{"resolution": 5, "video_tracks": null, "file_name": "Film"}`, "|||||||"},
	} {
		var v siloVersion
		_ = json.Unmarshal([]byte(c.file), &v)
		o := v.summary()
		if got := strings.Join([]string{o.Resolution, o.HDR, o.Audio, o.Channels, o.Codec, o.Container, o.ReleaseType, o.Edition}, "|"); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.file, got, c.want)
		}
	}
}
