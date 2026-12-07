package main

import (
	"os"
	"testing"
	"time"
)

// demoSnapshot returns a few made-up movies and shows, for the tests and to look at the page without a HolyArrs.
// It lives in a test file so it is not part of the plugin that gets built.
func demoSnapshot() *Snapshot {
	mk := func(name string, f File, rel string, est bool) Row { return newRow(name, f, rel, est) }
	rows := []Row{
		mk("Sample Drama (2017)", File{5_800_000_000, 6780, 2017, 1080, "hevc", "ac3", "5.1"}, "Sample.Drama.2017.VOF.1080p.BluRay.AC3.5.1.x265-GRP", false),
		mk("Old Classic (1962)", File{8_000_000_000, 9000, 1962, 1080, "h264", "dts", "2.0"}, "Old.Classic.1962.1080p.BluRay.DTS.2.0.x264-GRP", false),
		mk("Tiny Rip (2023)", File{1_700_000_000, 7200, 2023, 1080, "h264", "aac", "5.1"}, "Tiny.Rip.2023.1080p.WEBRip.5.1-GRP", false),
		mk("Big Blockbuster (2023)", File{60_000_000_000, 10000, 2023, 2160, "hevc", "truehd", "7.1"}, "Big.Blockbuster.2023.2160p.UHD.BluRay.TrueHD.7.1.x265-GRP", false),
		mk("Light Encode (2019)", File{2_400_000_000, 6780, 2019, 1080, "hevc", "eac3", "5.1"}, "Light.Encode.2019.1080p.HDLight.EAC3.5.1.x265-GRP", false),
		mk("Mono Gem (1960)", File{3_700_000_000, 6000, 1960, 2160, "hevc", "flac", "1.0"}, "Mono.Gem.1960.2160p.WEB-DL.FLAC.1.0.x265-GRP", false),
		mk("Fresh Download (2025)", File{9_720_000_000, 12000, 2025, 1080, "hevc", "eac3", "5.1"}, "Fresh.Download.2025.1080p.WEB-DL.EAC3.5.1.x265-GRP", true),
		mk("Seventies Cut (1975)", File{1_000_000_000, 5400, 1975, 720, "h264", "mp3", "2.0"}, "Seventies.Cut.1975.720p.DVDRip.2.0.x264-GRP", false),
	}
	sortRows(rows)
	return &Snapshot{At: time.Now().UTC(), Rows: rows, Shows: demoShows(), NoFile: []string{"Missing File (2024)"}}
}

// demoShows returns a few made-up shows, with seasons and episodes.
func demoShows() []Row {
	file := func(size int64, w, h int, v, a, ch string) apiFile {
		return apiFile{State: "present", Role: "main", Size: size, MediaInfo: &apiMedia{Width: w, Height: h, VCodec: v, ACodec: a, AChans: ch, Seconds: 2700}}
	}
	// season builds the episodes of one season, each from a file that differs a little.
	season := func(n, count int, size int64, w, h int, v, a, ch string) []apiEpisode {
		var out []apiEpisode
		for e := 1; e <= count; e++ {
			f := file(size+int64(e%3)*size/5, w, h, v, a, ch)
			ep := apiEpisode{Season: n, Episode: e, Name: "Episode " + itoa(e)}
			ep.Slots = append(ep.Slots, struct {
				File *apiFile `json:"file"`
			}{&f})
			out = append(out, ep)
		}
		return out
	}
	var out []Row
	add := func(name string, year int, eps ...[]apiEpisode) {
		var all []apiEpisode
		for _, e := range eps {
			all = append(all, e...)
		}
		if r, ok := showRow(apiTitle{Name: name, Year: year, Kind: "show", Runtime: 45}, all); ok {
			out = append(out, r)
		}
	}
	add("Sample Series", 2019, season(1, 6, 1_300_000_000, 1920, 1080, "h264", "aac", "2.0"), season(2, 8, 2_600_000_000, 1920, 1080, "hevc", "eac3", "5.1"))
	add("Long Running Show", 2008, season(1, 4, 650_000_000, 1280, 720, "h264", "ac3", "5.1"), season(2, 4, 700_000_000, 1280, 720, "h264", "ac3", "5.1"), season(3, 5, 1_100_000_000, 1920, 1080, "h264", "ac3", "5.1"))
	add("Prestige Drama", 2022, season(1, 6, 4_500_000_000, 3840, 2160, "hevc", "eac3", "5.1"))
	sortRows(out)
	return out
}

// TestWriteDemoPage writes the page built from the made-up library, to look at it in a browser:
//
//	DEMO_PAGE=/tmp/fidelity.html go test -run TestWriteDemoPage
func TestWriteDemoPage(t *testing.T) {
	path := os.Getenv("DEMO_PAGE")
	if path == "" {
		t.Skip("set DEMO_PAGE to a file to write the page to")
	}
	page, err := RenderPage(demoSnapshot())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, page, 0o644); err != nil {
		t.Fatal(err)
	}
}
