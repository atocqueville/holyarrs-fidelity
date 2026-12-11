package main

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// episodeFile is one episode with one file, made the way the API gives it.
func episodeFile(season, n int, id int64, size int64, h int, video, audio, chans string, secs float64) apiEpisode {
	f := apiFile{State: "present", Role: "main", Size: size, MediaInfo: &apiMedia{Width: h * 16 / 9, Height: h, VCodec: video, ACodec: audio, AChans: chans, Seconds: secs}}
	return apiEpisode{Season: season, Episode: n, Name: fmt.Sprintf("Episode %d", n), Slots: []apiSlot{{FileID: &id, File: &f}}}
}

// A file that holds two episodes counts once: its size is split between them, so the show's total is
// the file's size and each episode keeps the bitrate and the score of a normal single episode.
func TestAFileOfTwoEpisodesCountsOnce(t *testing.T) {
	show := apiTitle{ID: 1, Name: "Show", Year: 2020, Kind: "show", Runtime: 45}
	// 4 GB for S01E01E02, and no running time in the media info, so each episode runs the show's 45 minutes.
	double := []apiEpisode{episodeFile(1, 1, 10, 4_000_000_000, 1080, "h264", "aac", "2.0", 0), episodeFile(1, 2, 10, 4_000_000_000, 1080, "h264", "aac", "2.0", 0)}
	// The same two episodes as two files of 2 GB each.
	single := []apiEpisode{episodeFile(1, 1, 11, 2_000_000_000, 1080, "h264", "aac", "2.0", 0), episodeFile(1, 2, 12, 2_000_000_000, 1080, "h264", "aac", "2.0", 0)}
	d, ok := showRow(show, double)
	s, _ := showRow(show, single)
	if !ok {
		t.Fatal("no row")
	}
	if d.GB != 4 || d.Episodes != 2 {
		t.Errorf("the shared file counts %v GB over %d episodes, want 4 GB over 2", d.GB, d.Episodes)
	}
	if d.Note != s.Note || d.Mbps != s.Mbps {
		t.Errorf("shared file: note %v at %v Mb/s, two single files: note %v at %v Mb/s", d.Note, d.Mbps, s.Note, s.Mbps)
	}
	// With the whole file's running time in the media info (90 minutes), the answer is the same.
	timed := []apiEpisode{episodeFile(1, 1, 10, 4_000_000_000, 1080, "h264", "aac", "2.0", 5400), episodeFile(1, 2, 10, 4_000_000_000, 1080, "h264", "aac", "2.0", 5400)}
	if r, _ := showRow(show, timed); r.GB != 4 || r.Note != s.Note || r.Mbps != s.Mbps {
		t.Errorf("shared file with its running time: %v GB, note %v at %v Mb/s", r.GB, r.Note, r.Mbps)
	}
	// A file id alone on its episode, or no file id at all, is not shared.
	none := episodeFile(1, 1, 0, 2_000_000_000, 1080, "h264", "aac", "2.0", 0)
	none.Slots[0].FileID = nil
	if r, _ := showRow(show, []apiEpisode{none, none}); r.GB != 4 {
		t.Errorf("episodes with no file id were treated as one file: %v GB", r.GB)
	}
}

// A big library must not make the page too big: HolyArrs reads at most 20 MB of a plugin's answer, sent
// as base64, so the page may weigh 15 MB and no more. It carries the shows and their seasons, and the
// episodes are read when a season opens.
func TestABigLibraryKeepsThePageSmall(t *testing.T) {
	const shows, seasons, perSeason = 400, 6, 10 // 400 shows of 60 episodes: 24,000 episodes
	rng := rand.New(rand.NewSource(1))
	snap := &Snapshot{At: time.Unix(0, 0).UTC()}
	for i := 0; i < shows; i++ {
		var eps []apiEpisode
		for s := 1; s <= seasons; s++ {
			for e := 1; e <= perSeason; e++ {
				size := int64(400_000_000 + rng.Intn(3_000_000_000))
				eps = append(eps, episodeFile(s, e, int64(i*1000+s*100+e), size, []int{720, 1080, 2160}[rng.Intn(3)], []string{"h264", "hevc"}[rng.Intn(2)], []string{"aac", "ac3", "eac3"}[rng.Intn(3)], []string{"2.0", "5.1"}[rng.Intn(2)], 2700))
			}
		}
		r, ok := showRow(apiTitle{ID: i + 1, Name: fmt.Sprintf("Show number %d with a rather long title", i), Year: 1990 + i%35, Kind: "show", Runtime: 45}, eps)
		if !ok {
			t.Fatal("no row")
		}
		if r.Episodes != seasons*perSeason || len(r.Children) != seasons {
			t.Fatalf("show = %d episodes, %d seasons", r.Episodes, len(r.Children))
		}
		snap.Shows = append(snap.Shows, r)
	}
	page, err := RenderPage(snap)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d shows of %d episodes: the page is %.1f MB (%.1f MB as base64)", shows, seasons*perSeason, float64(len(page))/1e6, float64(len(page))*4/3/1e6)
	if mb := float64(len(page)) / 1e6; mb > 5 {
		t.Errorf("the page is %.1f MB for %d episodes, it should stay under 5 MB", mb, shows*seasons*perSeason)
	}
	if strings.Contains(string(page), "S01E01") {
		t.Error("the page carries episode rows")
	}
}

// The page scores episodes in JavaScript (score.js) and the Go code scores them for the show and season
// rows. Both must give the same answer for the same files, down to the text of what holds a score back.
func TestScoreJSMatchesGo(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	rng := rand.New(rand.NewSource(7))
	pick := func(of ...string) string { return of[rng.Intn(len(of))] }
	var eps []apiEpisode
	for i := 0; i < 1500; i++ {
		h := []int{480, 576, 720, 1080, 1080, 2160}[rng.Intn(6)]
		secs := []float64{0, 2400, 2700, 3000, 5400}[rng.Intn(5)]
		size := int64(100_000_000 + rng.Intn(12_000_000_000))
		e := episodeFile(1+i/300, 1+i%300, int64(i/2+1), size, h, pick("h264", "hevc", "av1", "vp9", "mpeg2", ""), pick("aac", "ac3", "eac3", "ec3", "dts", "dts-hd ma", "truehd", "flac", "opus", "vorbis", "mp3", ""), pick("2.0", "5.1", "7.1", "1.0", "", "6"), secs)
		if rng.Intn(10) == 0 {
			e.Slots[0].File.MediaInfo = nil
		}
		if rng.Intn(4) == 0 {
			m := 20 + rng.Intn(60)
			e.Runtime = &m
		}
		if rng.Intn(15) == 0 {
			e.Slots[0].File.State = "missing"
		}
		if rng.Intn(20) == 0 {
			e.Slots = append(e.Slots, e.Slots[0])
			e.Slots[1].File = &apiFile{State: "present", Role: "main", Size: size / 2}
		}
		if rng.Intn(3) == 0 {
			e.Slots[0].FileID = nil
		}
		eps = append(eps, e)
	}
	title := apiTitle{ID: 9, Name: "Show", Year: 1978, Kind: "show", Runtime: 50}
	want := episodeRows(title, eps)

	dir := t.TempDir()
	body, _ := json.Marshal(map[string]any{"episodes": eps})
	write := func(name, s string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	write("score.js", scoreJS)
	write("in.json", string(body))
	runner := write("run.js", `const F=require('./score.js');const b=JSON.parse(require('fs').readFileSync('./in.json','utf8'));
process.stdout.write(JSON.stringify(F.episodeRows(b.episodes,{year:`+fmt.Sprint(title.Year)+`,runtime:`+fmt.Sprint(title.Runtime)+`})));`)
	cmd := exec.Command(node, runner)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("node: %v", err)
	}
	var got []struct {
		Film                string
		Season              int
		Note                float64
		Res                 int
		Video, Audio, Chans string
		Mbps, GB            float64
		Limit               struct{ Head, Short, Detail string }
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) || len(want) < 1000 {
		t.Fatalf("JavaScript scored %d episodes, Go %d", len(got), len(want))
	}
	bad := 0
	for i, w := range want {
		g := got[i]
		if g.Film != w.Film || g.Season != w.Season || g.Note != w.Note || g.Res != w.Res || g.Video != w.Video || g.Audio != w.Audio || g.Chans != w.Chans ||
			g.Mbps != w.Mbps || g.GB != w.GB || g.Limit.Head != w.Limit.Head || g.Limit.Short != w.Limit.Short || g.Limit.Detail != w.Limit.Detail {
			if bad++; bad <= 5 {
				t.Errorf("episode %d differs:\n go: %+v\n js: %+v", i, w, g)
			}
		}
	}
	if bad > 0 {
		t.Errorf("%d of %d episodes differ between score.js and the Go score", bad, len(want))
	}
}
