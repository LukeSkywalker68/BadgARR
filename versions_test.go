package main

import (
	"os/exec"
	"strings"
	"testing"
)

// versionsScript is the part of the web player script that works out the
// badges of a title's files and which one the page has picked.
func versionsScript(t *testing.T) (node, script string) {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs node")
	}
	for _, part := range [][2]string{
		{"  function text(", "  function imageFor("},
		{"  function resKey(", "  // values are those of the badge row"},
	} {
		from, to := strings.Index(webPlayerJS, part[0]), strings.Index(webPlayerJS, part[1])
		if from < 0 || to < from {
			t.Fatalf("webplayer.js: %q not found", part[0])
		}
		script += webPlayerJS[from:to]
	}
	return node, script
}

// twoEditions is a film with a 4K file and a 1080p IMAX one, then two more
// 1080p files that share their chips with it or with each other.
const twoEditions = `
var body = {
  overlay_summary: {resolution: "2160p", hdr: "DV HDR10", audio: "DTS-HD", audio_channels: "5.1", video_codec: "H.265", container: "MKV", release_type: "BluRay"},
  content_rating: "R", studios: ["Syncopy"],
  versions: [
    {file_id: "1", resolution: "2160p", codec_video: "hevc", codec_audio: "dts", hdr: true, container: "mkv",
      video_tracks: [{codec: "hevc", dv_profile: 8, video_range_type: "DOVIWithHDR10"}],
      audio_tracks: [{codec: "dts", title: "DTS-HD MA 5.1", channels: 6, default: true}]},
    {file_id: "2", resolution: "1080p", codec_video: "hevc", codec_audio: "eac3", hdr: true, container: "mkv", edition_key: "imax", edition_raw: "IMAX",
      file_name: "Film.2023.IMAX.1080p.WEB-DL.DV.mkv",
      video_tracks: [{codec: "hevc", dolby_vision: "Profile 8", color_transfer: "smpte2084", width: 1920, height: 1080}],
      audio_tracks: [{codec: "eac3", channels: 6, default: true}]},
    {file_id: "3", resolution: "1080p", codec_video: "h264", codec_audio: "aac", container: "mp4", file_name: "Film.2023.1080p.BluRay.mp4",
      audio_tracks: [{codec: "aac", channels: 2}]},
    {file_id: "4", resolution: "1080p", codec_video: "av1", codec_audio: "aac", container: "mp4", edition_key: "director_cut", file_path: "/films/WEBRip/Film.mp4",
      video_tracks: [{aspect_ratio: "239:100"}], audio_tracks: [{codec: "aac", channels: 1}]}
  ]};
var list = versionList(body);
function pick(res, hdr, audio, labels) {
  var v = pickVersion(list, {res: res, hdr: hdr, audio: audio}, labels || []);
  if (!v) return "none";
  var o = v.values;
  return [o.resolution, o.hdr, o.audio, o.audio_channels, o.video_codec, o.container, o.aspect_ratio, o.release_type, o.edition, o.studio].join("|");
}
`

// TestPickedVersion: the badges are those of the edition or version picked
// on Silo's title page, told by its chips and its buttons' words.
func TestPickedVersion(t *testing.T) {
	node, script := versionsScript(t)
	const (
		uhd      = "2160p|DV HDR10|DTS-HD|5.1|H.265|MKV||BluRay||Syncopy" // its name is not given: Silo's own values
		imax     = "1080p|DV HDR10|EAC3|5.1|H.265|MKV|16:9|WEB-DL|IMAX|Syncopy"
		plain    = "1080p||AAC|Stereo|H.264|MP4||BluRay||Syncopy"
		director = "1080p||AAC|Mono|AV1|MP4|2.39:1||Director's Cut|Syncopy"
	)
	for _, c := range []struct{ name, call, want string }{
		{"4K", `pick("2160p", "DV HDR10", "DTS", ["Standard"])`, uhd},
		{"4K by another name", `pick("4K", "DV HDR10", "DTS")`, uhd},
		{"IMAX", `pick("1080p", "DV HDR10", "EAC3", ["IMAX"])`, imax},
		{"IMAX by its chips alone", `pick("1080p", "DV HDR10", "EAC3")`, imax},
		{"same chips, no edition", `pick("1080p", "", "AAC", ["Standard"])`, plain},
		{"same chips, an edition", `pick("1080p", "", "AAC", ["Director Cut"])`, director},
		{"same chips, the version button", `pick("1080p", "", "AAC", ["Auto \u00b7 1080p \u00b7 AV1 \u00b7 AAC"])`, director},
		{"a resolution no file has", `pick("720p", "", "AAC")`, "none"},
		{"one file", `String(versionList({versions: [body.versions[0]]}).length)`, "0"},
		{"no files", `String(versionList({}).length)`, "0"},
	} {
		out, err := exec.Command(node, "-e", script+twoEditions+`console.log(`+c.call+`)`).Output()
		if got := strings.TrimSpace(string(out)); err != nil || got != c.want {
			t.Errorf("%s:\n got %s\nwant %s (%v)", c.name, got, c.want, err)
		}
	}
}

// TestVersionValues: a file's values are the ones Silo's overlay summary
// (internal/overlays/summary.go) would give it.
func TestVersionValues(t *testing.T) {
	node, script := versionsScript(t)
	var calls, wants []string
	for _, c := range [][2]string{
		{`audioOf({audio_tracks: [{codec: "eac3", title: "DTS 5.1", default: true}]})`, "EAC3"},
		{`audioOf({audio_tracks: [{codec: "dts", title: "English DTS-HD MA", default: true}]})`, "DTS-HD"},
		{`audioOf({audio_tracks: [{codec: "eac3", embedded_title: "Dolby Atmos", default: true}]})`, "Atmos"},
		{`audioOf({audio_tracks: [{codec: "", title: "DTS 5.1", default: true}]})`, "DTS"},
		{`audioOf({audio_tracks: [{codec: "truehd", profile: "Dolby TrueHD + Dolby Atmos"}]})`, "Atmos"},
		{`audioOf({audio_tracks: [{codec: "ac3"}, {codec: "flac", default: true}]})`, "FLAC"},
		{`audioOf({codec_audio: "aac", audio_tracks: [{codec: "ac3"}, {codec: "opus", default: true}]})`, "AAC"},
		{`audioOf({codec_audio: "opus"})`, ""},
		{`channelsOf({audio_tracks: [{channels: 8}, {channels: 2, default: true}]})`, "Stereo"},
		{`channelsOf({audio_tracks: [{channels: 6}, {channels: 8}, {channels: 0, default: true}]})`, "7.1"},
		{`channelsOf({audio_tracks: [{channels: 7}]}) + channelsOf({audio_tracks: [{channels: 12}]})`, "6.112ch"},
		{`channelsOf({})`, ""},
		{`hdrOf({hdr: true})`, "HDR"},
		{`hdrOf({})`, ""},
		{`hdrOf({video_tracks: [{video_range_type: "DOVI"}]})`, "DV"},
		{`hdrOf({video_tracks: [{hdr10_plus: true, dv_profile: 8}]})`, "DV HDR10+"},
		{`hdrOf({video_tracks: [{video_range_type: "HDR10"}]})`, "HDR10"},
		{`hdrOf({video_tracks: [{color_transfer: "arib-std-b67"}]})`, "HLG"},
		{`codecOf({codec_video: "hevc", video_tracks: [{codec: "vc1"}]})`, "VC-1"},
		{`codecOf({codec_video: "mpeg2video"})`, "MPEG-2"},
		{`codecOf({codec_video: "vp9"})`, "VP9"},
		{`ratioOf({video_tracks: [{aspect_ratio: "0:1", width: 3840, height: 1600}]})`, "2.39:1"},
		{`ratioOf({video_tracks: [{aspect_ratio: "4:3"}]})`, "4:3"},
		{`ratioOf({video_tracks: [{width: 1000, height: 400}]})`, "2.50:1"},
		{`ratioOf({video_tracks: [{}]})`, ""},
		{`releaseOf({file_path: "/tv/Show.BluRay/Show.S01E01.1080p.HDTV.x264.mkv"})`, "HDTV"},
		{`releaseOf({file_name: "Film.2160p.UHD.BluRay.REMUX.mkv"})`, "BluRay"},
		{`releaseOf({})`, ""},
		{`bestAudio({codec_audio: "ac3", audio_tracks: [{codec: "ac3"}, {codec: "truehd", title: "Atmos"}]})`, "TrueHD Atmos"},
		{`bestAudio({codec_audio: "eac3", audio_tracks: [{codec: "eac3", profile: "Dolby Digital Plus + Dolby Atmos"}]})`, "DD+ Atmos"},
		{`bestAudio({codec_audio: "ac3"})`, ""}, // Silo shows no chip for it
	} {
		calls, wants = append(calls, c[0]), append(wants, c[1])
	}
	out, err := exec.Command(node, "-e", script+`console.log([`+strings.Join(calls, ",\n")+`].join("\n"))`).Output()
	if err != nil {
		t.Fatalf("node: %v", err)
	}
	got := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if len(got) != len(wants) {
		t.Fatalf("%d answers, want %d: %q", len(got), len(wants), got)
	}
	for i := range wants {
		if got[i] != wants[i] {
			t.Errorf("%s = %q, want %q", calls[i], got[i], wants[i])
		}
	}
}
