package main

import (
	"fmt"
	"math"
	"regexp"
	"strings"
)

// Fidelity score ("barème v4"): a /10 note (shown out of 100) built from the file's total bitrate,
// codec efficiency, resolution, film age and audio codec. 85% video, 15% audio.

// File describes one movie file as the score sees it.
type File struct {
	Size    int64   // bytes
	Runtime float64 // seconds
	Year    int
	Res     int     // 480, 720, 1080 or 2160
	Video   string  // hevc, h264, av1, vp9
	Audio   string  // truehd, dtshd, eac3, dts, ac3, aac, opus, flac, vorbis
	Chans   string  // "5.1", "7.1", "2.0", "1.0"
	FPS     float64 // frames per second, 0 when the file does not say
	Depth   int     // bits a colour has, 8 or 10, 0 when the file does not say
}

var (
	audioMbps = map[string]float64{"truehd": 4.0, "dtshd": 3.5, "eac3": 0.45, "dts": 1.5, "ac3": 0.45, "aac": 0.3, "opus": 0.15}
	codecEff  = map[string]float64{"hevc": 1.5, "av1": 1.8, "vp9": 1.3, "h264": 1.0}
	refMbps   = map[int]float64{2160: 5.5, 1080: 3.5, 720: 2.0, 480: 1.0}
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

// audioRate is the bitrate the audio track is assumed to take.
func (f File) audioRate() float64 {
	if am, ok := audioMbps[f.Audio]; ok {
		return am
	}
	return 0.4
}

// videoMbps is the bitrate left for the video once the audio is taken out.
func (f File) videoMbps() float64 { return math.Max(f.TotalMbps()-f.audioRate(), 0.2) }

// refFor is the reference video bitrate for this file's resolution and the age of the film.
func (f File) refFor() float64 {
	y := f.Year
	if y == 0 {
		y = 2000
	}
	res := f.Res
	if _, ok := refMbps[res]; !ok {
		res = 480
	}
	ref := refMbps[res]
	if y <= 1965 {
		ref *= 0.6
	} else if y <= 1985 {
		ref *= 0.8
	}
	return ref * fpsFactor(f.FPS)
}

// fpsFactor says how many more bits a file needs for the same picture because it has more images a second than
// the 24 the reference bitrates are for: in proportion, at most 2.5 times (60 images a second). A file at 24
// (23.976), at 25, or one that does not say, counts as 24: nothing below 24 lowers the reference.
func fpsFactor(fps float64) float64 {
	return math.Max(1, math.Min(2.5, fps/24))
}

// depthBonus is what a 10-bit (or more) encode gains: it keeps flat colours and gradients free of bands and holds
// the same picture with a little less bitrate, so its codec counts for 10% more.
const depthBonus = 1.1

func (f File) codecEff() float64 {
	ce, ok := codecEff[f.Video]
	if !ok {
		ce = 0.7
	}
	if f.Depth >= 10 {
		ce *= depthBonus
	}
	return ce
}

// videoNote is the /10 video score for a video bitrate, and whether the resolution's cap held it back.
func (f File) videoNote(vm float64) (v float64, capped bool) {
	res := f.Res
	if _, ok := refMbps[res]; !ok {
		res = 480
	}
	raw := 10 * (1 - math.Exp(-vm*f.codecEff()/f.refFor()))
	if raw >= capNote[res] {
		return capNote[res], true
	}
	return raw, false
}

// Note returns the /10 score with one decimal.
func (f File) Note() float64 {
	v, _ := f.videoNote(f.videoMbps())
	return math.Round((0.85*v+0.15*f.audioNote())*10) / 10
}

// Limit says what holds a file's score back.
type Limit struct {
	Head   string // a short sentence, such as "Held back by its bitrate"
	Short  string // two or three words, such as "low bitrate"
	Detail string // one or two sentences with the numbers
}

// Limit finds the one thing that would lift the score most: the video bitrate, the audio track or
// the resolution's ceiling. It never changes the score.
func (f File) Limit() Limit {
	vm := f.videoMbps()
	v, capped := f.videoNote(vm)
	audioGain := 0.15 * (10 - f.audioNote()) // what perfect audio would add, out of 10
	var videoGain float64                    // what 50% more video bitrate would add, out of 10
	if !capped {
		more, _ := f.videoNote(vm * 1.5)
		videoGain = 0.85 * (more - v)
	}
	const worth = 0.2 // two points out of 100
	switch {
	case !capped && v < 9 && videoGain >= audioGain && videoGain >= worth:
		target := math.Log(10)*f.refFor()/f.codecEff() + f.audioRate()
		return Limit{
			Head:  "Held back by its bitrate",
			Short: "low bitrate",
			Detail: fmt.Sprintf("%.1f Mb/s is low for %s %s. About %.0f Mb/s would score 90 on the video.",
				f.TotalMbps(), resName(f.Res), codecName(f.Video), target),
		}
	case audioGain >= worth:
		return Limit{
			Head:  "Held back by its audio",
			Short: "audio",
			Detail: fmt.Sprintf("%s %s is the weak spot. Lossless audio would add about %d points.",
				strings.ToUpper(f.Audio), f.Chans, int(math.Round(audioGain*10))),
		}
	case capped && f.Res < 2160:
		return Limit{
			Head:   "Held back by its resolution",
			Short:  "resolution cap",
			Detail: fmt.Sprintf("%s tops out at %d. Only a 4K file can score higher.", resName(f.Res), int(capNote[f.Res]*10)),
		}
	}
	return Limit{Head: "Nothing holds it back", Short: "no weak spot", Detail: "Close to the best this film can score."}
}

func resName(res int) string {
	if res >= 2160 {
		return "4K"
	}
	return fmt.Sprintf("%dp", res)
}

func codecName(v string) string {
	switch v {
	case "h264":
		return "H.264"
	case "hevc":
		return "HEVC"
	}
	return strings.ToUpper(v)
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
