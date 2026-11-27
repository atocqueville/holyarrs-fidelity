package main

import (
	"math"
	"regexp"
	"strings"
)

// Fidelity score ("barème v3"): a /10 note built from the file's total bitrate,
// codec efficiency, resolution, film age and audio codec. 85% video, 15% audio.

// File describes one movie file as the score sees it.
type File struct {
	Size    int64   // bytes
	Runtime float64 // seconds
	Year    int
	Res     int    // 480, 720, 1080 or 2160
	Video   string // hevc, h264, av1, vp9
	Audio   string // truehd, dtshd, eac3, dts, ac3, aac, opus, flac, vorbis
	Chans   string // "5.1", "7.1", "2.0", "1.0"
}

var (
	audioMbps = map[string]float64{"truehd": 4.0, "dtshd": 3.5, "eac3": 0.45, "dts": 1.5, "ac3": 0.45, "aac": 0.3, "opus": 0.15}
	codecEff  = map[string]float64{"hevc": 1.5, "av1": 1.8, "vp9": 1.3, "h264": 1.0}
	refMbps   = map[int]float64{2160: 9, 1080: 3.5, 720: 2.0, 480: 1.0}
	capNote   = map[int]float64{2160: 10, 1080: 9.5, 720: 7, 480: 5}
	audioBase = map[string]float64{"eac3": 8.5, "dts": 8, "ac3": 7.5, "aac": 7, "opus": 8, "vorbis": 6.5}
)

// TotalMbps is the file's overall bitrate.
func (f File) TotalMbps() float64 {
	rt := f.Runtime
	if rt < 1 {
		rt = 1
	}
	return float64(f.Size) * 8 / rt / 1e6
}

func (f File) audioNote() float64 {
	lossless := f.Audio == "truehd" || f.Audio == "dtshd" || f.Audio == "flac"
	if f.Chans == "1.0" || f.Chans == "1" {
		if f.Year <= 1950 {
			return 7
		}
		return 4
	}
	b, ok := audioBase[f.Audio]
	if lossless {
		b = 10
	} else if !ok {
		b = 6.5
	}
	if (f.Chans == "2.0" || f.Chans == "2") && !lossless {
		if f.Year <= 1980 {
			b = 7.5
		} else {
			b = 6
		}
	}
	if f.Chans == "7.1" {
		b = math.Min(10, b+0.5)
	}
	return b
}

// Note returns the /10 score with one decimal.
func (f File) Note() float64 {
	y := f.Year
	if y == 0 {
		y = 2000
	}
	am, ok := audioMbps[f.Audio]
	if !ok {
		am = 0.4
	}
	ce, ok := codecEff[f.Video]
	if !ok {
		ce = 0.7
	}
	res := f.Res
	if _, ok := refMbps[res]; !ok {
		res = 480
	}
	vm := math.Max(f.TotalMbps()-am, 0.2)
	ref := refMbps[res]
	if y <= 1965 {
		ref *= 0.6
	} else if y <= 1985 {
		ref *= 0.8
	}
	v := math.Min(10*(1-math.Exp(-vm*ce/ref)), capNote[res])
	return math.Round((0.85*v+0.15*f.audioNote())*10) / 10
}

var (
	reHevc   = regexp.MustCompile(`X265|HEVC|H\.?265`)
	reDTSHD  = regexp.MustCompile(`DTS[ .-]?HD|HDMA`)
	reEAC3   = regexp.MustCompile(`DDP|EAC3|E-AC-3`)
	reStereo = regexp.MustCompile(`2\.0`)
)

// ParseRelease reads resolution, codec, audio and channels from a release name.
func ParseRelease(name string) (res int, video, audio, chans string) {
	u := strings.ToUpper(name)
	switch {
	case strings.Contains(u, "2160"):
		res = 2160
	case strings.Contains(u, "1080"):
		res = 1080
	case strings.Contains(u, "720"):
		res = 720
	case strings.Contains(u, "480"):
		res = 480
	default:
		res = 1080
	}
	switch {
	case reHevc.MatchString(u):
		video = "hevc"
	case strings.Contains(u, "AV1"):
		video = "av1"
	default:
		video = "h264"
	}
	switch {
	case strings.Contains(u, "TRUEHD"):
		audio = "truehd"
	case reDTSHD.MatchString(u):
		audio = "dtshd"
	case reEAC3.MatchString(u):
		audio = "eac3"
	case strings.Contains(u, "DTS"):
		audio = "dts"
	case strings.Contains(u, "AAC"):
		audio = "aac"
	default:
		audio = "ac3"
	}
	switch {
	case strings.Contains(u, "7.1"):
		chans = "7.1"
	case reStereo.MatchString(u):
		chans = "2.0"
	default:
		chans = "5.1"
	}
	return
}
