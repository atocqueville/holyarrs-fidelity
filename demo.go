package main

import "time"

// demoSnapshot returns a few made-up movies, only to look at the page without a HolyArrs.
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
	return &Snapshot{At: time.Now().UTC(), Rows: rows, NoFile: []string{"Missing File (2024)"}}
}
