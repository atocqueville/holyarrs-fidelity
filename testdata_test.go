package main

import (
	"strconv"
	"time"
)

// demoSnapshot returns a few made-up movies and shows for the tests.
func demoSnapshot() *Snapshot {
	mk := func(name string, f File, rel string, est bool) Row { return newRow(name, f, rel, est) }
	rows := []Row{
		mk("Sample Drama (2017)", File{Size: 5_800_000_000, Runtime: 6780, Year: 2017, Res: 1080, Video: "hevc", Audio: "ac3", Chans: "5.1"}, "Sample.Drama.2017.VOF.1080p.BluRay.AC3.5.1.x265-GRP", false),
		mk("Old Classic (1962)", File{Size: 8_000_000_000, Runtime: 9000, Year: 1962, Res: 1080, Video: "h264", Audio: "dts", Chans: "2.0"}, "Old.Classic.1962.1080p.BluRay.DTS.2.0.x264-GRP", false),
		mk("Tiny Rip (2023)", File{Size: 1_700_000_000, Runtime: 7200, Year: 2023, Res: 1080, Video: "h264", Audio: "aac", Chans: "5.1"}, "Tiny.Rip.2023.1080p.WEBRip.5.1-GRP", false),
		mk("Big Blockbuster (2023)", File{Size: 60_000_000_000, Runtime: 10000, Year: 2023, Res: 2160, Video: "hevc", Audio: "truehd", Chans: "7.1"}, "Big.Blockbuster.2023.2160p.UHD.BluRay.TrueHD.7.1.x265-GRP", false),
		mk("Light Encode (2019)", File{Size: 2_400_000_000, Runtime: 6780, Year: 2019, Res: 1080, Video: "hevc", Audio: "eac3", Chans: "5.1"}, "Light.Encode.2019.1080p.HDLight.EAC3.5.1.x265-GRP", false),
		mk("Mono Gem (1960)", File{Size: 3_700_000_000, Runtime: 6000, Year: 1960, Res: 2160, Video: "hevc", Audio: "flac", Chans: "1.0"}, "Mono.Gem.1960.2160p.WEB-DL.FLAC.1.0.x265-GRP", false),
		mk("Fresh Download (2025)", File{Size: 9_720_000_000, Runtime: 12000, Year: 2025, Res: 1080, Video: "hevc", Audio: "eac3", Chans: "5.1"}, "Fresh.Download.2025.1080p.WEB-DL.EAC3.5.1.x265-GRP", true),
		mk("Seventies Cut (1975)", File{Size: 1_000_000_000, Runtime: 5400, Year: 1975, Res: 720, Video: "h264", Audio: "mp3", Chans: "2.0"}, "Seventies.Cut.1975.720p.DVDRip.2.0.x264-GRP", false),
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
			ep := apiEpisode{Season: n, Episode: e, Name: "Episode " + strconv.Itoa(e)}
			ep.Slots = append(ep.Slots, apiSlot{File: &f})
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
