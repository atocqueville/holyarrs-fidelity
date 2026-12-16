package main

import (
	"encoding/json"
	"fmt"
	"math"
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
		} else if fps := []any{nil, 23.976, 24.0, 25.0, 29.97, 50.0, 59.94, 60.0, 120.0, "30", "", -5.0}[rng.Intn(12)]; fps != nil {
			e.Slots[0].File.MediaInfo.FPS = fps // the images a second, which move the reference bitrate
		}
		if mi := e.Slots[0].File.MediaInfo; mi != nil {
			mi.Depth = []any{nil, 8.0, 10.0, 12.0, "10", "", -1.0}[rng.Intn(7)] // the bits a colour: 10 and up lift the codec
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

// A library of 30,000 movies must not make the page too big either. The page carries each movie as a small
// record and scores it in the page, so the page stays far below the 15 MB HolyArrs can read.
func TestThirtyThousandMoviesKeepThePageSmall(t *testing.T) {
	rng := rand.New(rand.NewSource(3))
	snap := &Snapshot{At: time.Unix(0, 0).UTC()}
	for i := 0; i < 30000; i++ {
		f := File{Size: int64(800_000_000 + rng.Intn(20_000_000_000)), Runtime: 6000, Year: 1950 + rng.Intn(75), Res: []int{720, 1080, 2160}[rng.Intn(3)],
			Video: []string{"h264", "hevc"}[rng.Intn(2)], Audio: []string{"aac", "ac3", "eac3", "truehd"}[rng.Intn(4)], Chans: "5.1"}
		snap.Rows = append(snap.Rows, newRow(fmt.Sprintf("A movie with a rather long title number %d (%d)", i, f.Year), f, "Some.Release.Name.1080p.WEB-DL.x264-GRP", false))
	}
	page, err := RenderPage(snap)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("30,000 movies: the page is %.1f MB (%.1f MB as base64)", float64(len(page))/1e6, float64(len(page))*4/3/1e6)
	if mb := float64(len(page)) / 1e6; mb > 5 {
		t.Errorf("the page is %.1f MB for 30,000 movies, it should stay under 5 MB", mb)
	}
	if strings.Contains(string(page), "Some.Release.Name") {
		t.Error("the page carries release names it does not show")
	}
}

// The page scores a movie in JavaScript from its record: the note, the figures and the text of what holds it back
// must be the ones the Go score gives (which the Home card and the movie page card still use).
func TestScoreJSMatchesGoForMovies(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	rng := rand.New(rand.NewSource(11))
	pick := func(of ...string) string { return of[rng.Intn(len(of))] }
	var files []File
	for i := 0; i < 2000; i++ {
		files = append(files, File{Size: int64(50_000_000 + rng.Intn(60_000_000_000)), Runtime: float64(rng.Intn(14000)), Year: []int{0, 1930, 1950, 1965, 1980, 1985, 2000, 2024}[rng.Intn(8)],
			Res: []int{480, 720, 1080, 2160}[rng.Intn(4)], Video: pick("h264", "hevc", "av1", "vp9", "mpeg2"),
			Audio: pick("aac", "ac3", "eac3", "dts", "dtshd", "truehd", "flac", "opus", "vorbis", "mp3"), Chans: pick("1.0", "1", "2.0", "2", "5.1", "7.1", "6"),
			FPS: []float64{0, 23.976, 24, 25, 29.97, 30, 48, 50, 59.94, 60, 120}[rng.Intn(11)], Depth: []int{0, 8, 10, 12}[rng.Intn(4)]})
	}
	type js struct {
		Size    int64   `json:"size"`
		Runtime float64 `json:"runtime"`
		Year    int     `json:"year"`
		Res     int     `json:"res"`
		Video   string  `json:"video"`
		Audio   string  `json:"audio"`
		Chans   string  `json:"chans"`
		FPS     float64 `json:"fps"`
		Depth   int     `json:"depth"`
	}
	var in []js
	for _, f := range files {
		in = append(in, js{f.Size, f.Runtime, f.Year, f.Res, f.Video, f.Audio, f.Chans, f.FPS, f.Depth})
	}
	dir := t.TempDir()
	body, _ := json.Marshal(in)
	for name, content := range map[string]string{"score.js": scoreJS, "in.json": string(body),
		"run.js": `const F=require('./score.js');const a=JSON.parse(require('fs').readFileSync('./in.json','utf8'));process.stdout.write(JSON.stringify(a.map(F.scoreFile)));`} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command(node, "run.js")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("node: %v", err)
	}
	var got []struct {
		Note                float64
		Res                 int
		Video, Audio, Chans string
		Mbps, GB            float64
		Limit               struct{ Head, Short, Detail string }
	}
	if err := json.Unmarshal(out, &got); err != nil || len(got) != len(files) {
		t.Fatalf("answer: %v (%d of %d)", err, len(got), len(files))
	}
	bad := 0
	for i, f := range files {
		w := newRow("", f, "", false)
		g := got[i]
		if g.Note != w.Note || g.Mbps != w.Mbps || g.GB != w.GB || g.Res != w.Res || g.Limit.Head != w.Limit.Head || g.Limit.Short != w.Limit.Short || g.Limit.Detail != w.Limit.Detail {
			if bad++; bad <= 5 {
				t.Errorf("file %d %+v differs:\n go: %v %v %v %+v\n js: %+v", i, f, w.Note, w.Mbps, w.GB, w.Limit, g)
			}
		}
	}
	if bad > 0 {
		t.Errorf("%d of %d movies differ between score.js and the Go score", bad, len(files))
	}
}

// The Home figure is the average score of every file: a movie counts for one and an episode counts for one, so a
// show of 200 episodes weighs 200 times a movie, whatever its seasons are.
func TestTheHomeAverageCountsEveryFileOnce(t *testing.T) {
	movie := newRow("Movie (2015)", File{Size: 9_000_000_000, Runtime: 7200, Year: 2015, Res: 2160, Video: "hevc", Audio: "eac3", Chans: "5.1"}, "", false)
	show := apiTitle{ID: 9, Name: "Show", Year: 2020, Kind: "show", Runtime: 45}
	var eps []apiEpisode
	for i := 1; i <= 20; i++ { // two seasons of ten small, poor files and a few fine ones
		size := int64(300_000_000)
		if i%5 == 0 {
			size = 3_000_000_000
		}
		eps = append(eps, episodeFile((i-1)/10+1, (i-1)%10+1, int64(100+i), size, 720, "h264", "ac3", "2.0", 2700))
	}
	row, ok := showRow(show, eps)
	if !ok {
		t.Fatal("no show row")
	}
	msum, ssum := score100(movie.Note), 0
	for _, e := range episodeRows(show, eps) {
		ssum += score100(e.Note)
	}
	want := fmt.Sprint(int(math.Round(float64(msum+ssum) / 21)))
	c := WidgetCard(&Snapshot{Rows: []Row{movie}, Shows: []Row{row}})
	if got := c.Rows[0].Value; got != want {
		t.Errorf("the average over 1 movie and 20 episodes is %s, the card says %s", want, got)
	}
	at := time.Date(2026, 12, 14, 11, 14, 0, 0, time.UTC)
	if sub := WidgetCard(&Snapshot{At: at, Rows: []Row{movie}}).Rows[0].Sub; sub != "Synced "+at.In(time.Local).Format("Jan 2, 15:04 MST") {
		t.Errorf("the line under the figure is the time of the scan: %q", sub)
	}
	// Only shows, only movies, and nothing.
	if v := WidgetCard(&Snapshot{Shows: []Row{row}}).Rows[0].Value; v != fmt.Sprint(int(math.Round(float64(ssum)/20))) {
		t.Errorf("a library of shows only: %s", v)
	}
	if v := WidgetCard(&Snapshot{Rows: []Row{movie}}).Rows[0]; v.Value != fmt.Sprint(score100(movie.Note)) {
		t.Errorf("a library of movies only: %+v", v)
	}
	if c := WidgetCard(&Snapshot{}); c.Rows[0].Value != "" || !strings.Contains(c.Rows[0].Text, "No file") {
		t.Errorf("an empty library: %+v", c)
	}
}

// A file with more images a second needs more bits for the same picture, so the reference bitrate rises in proportion
// (at most 2.5 times, which is 60 images a second) and the same file scores lower. Go and score.js must agree on it:
// the page scores the movies and the episodes of a season itself, and the Home card uses the Go score.
func TestImagesPerSecondMoveTheReferenceBitrate(t *testing.T) {
	base := File{Size: 5_000_000_000, Runtime: 6000, Year: 2020, Res: 1080, Video: "hevc", Audio: "eac3", Chans: "5.1"}
	at := func(fps float64) File { b := base; b.FPS = fps; return b }
	want := map[float64]float64{} // note by images a second, filled below
	for _, fps := range []float64{0, 23.976, 24, 25, 30, 48, 60, 120} {
		want[fps] = at(fps).Note()
	}
	if want[0] != want[24] || want[23.976] != want[24] {
		t.Errorf("a file that does not say, or at 23.976, must score as at 24: %v %v %v", want[0], want[23.976], want[24])
	}
	if !(want[24] > want[30] && want[30] > want[48] && want[48] > want[60]) {
		t.Errorf("more images a second must lower the note at the same bitrate: 24:%v 30:%v 48:%v 60:%v", want[24], want[30], want[48], want[60])
	}
	if want[120] != want[60] {
		t.Errorf("the factor stops at 2.5 (60 images a second): 60:%v 120:%v", want[60], want[120])
	}
	if f := fpsFactor(60); f != 2.5 {
		t.Errorf("fpsFactor(60) = %v, want 2.5", f)
	}
	if a, b := at(24).refFor(), at(48).refFor(); b != 2*a {
		t.Errorf("at 48 images a second the reference is twice the one at 24: %v and %v", b, a)
	}
	// score.js gives the same notes, texts included.
	node, err := exec.LookPath("node")
	if err != nil {
		return
	}
	dir := t.TempDir()
	var in []map[string]any
	for _, fps := range []float64{0, 23.976, 24, 30, 48, 60, 120} {
		f := at(fps)
		in = append(in, map[string]any{"size": f.Size, "runtime": f.Runtime, "year": f.Year, "res": f.Res, "video": f.Video, "audio": f.Audio, "chans": f.Chans, "fps": fps})
	}
	body, _ := json.Marshal(in)
	for name, content := range map[string]string{"score.js": scoreJS, "in.json": string(body),
		"run.js": `const F=require('./score.js');const a=JSON.parse(require('fs').readFileSync('./in.json','utf8'));process.stdout.write(JSON.stringify(a.map(x=>F.scoreFile(x))));`} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command(node, "run.js")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("node: %v", err)
	}
	var got []struct {
		Note  float64
		Limit struct{ Detail string }
	}
	if err := json.Unmarshal(out, &got); err != nil || len(got) != len(in) {
		t.Fatalf("answer: %v", err)
	}
	for i, m := range in {
		f := at(m["fps"].(float64))
		if got[i].Note != f.Note() || got[i].Limit.Detail != f.Limit().Detail {
			t.Errorf("%v images a second: score.js says %v (%q), Go says %v (%q)", m["fps"], got[i].Note, got[i].Limit.Detail, f.Note(), f.Limit().Detail)
		}
	}
	// And the API's frame_rate reaches the score: as a number, as text, or missing.
	for _, tc := range []struct {
		fps  any
		want float64
	}{{60.0, 60}, {"59.94", 59.94}, {nil, 0}, {"abc", 0}, {-5.0, 0}} {
		f := fileFromCopy(&apiFile{Size: 1, MediaInfo: &apiMedia{Width: 1920, Height: 1080, FPS: tc.fps}}, apiTitle{Year: 2020}, 6000)
		if f.FPS != tc.want {
			t.Errorf("frame_rate %v read as %v, want %v", tc.fps, f.FPS, tc.want)
		}
	}
}

// A 10-bit encode counts for 10% more than the same file in 8 bits, through the codec: the reference bitrate is the
// same, the bitrate it takes to score is a tenth lower. Go and score.js must agree, and the API's bit_depth must reach it.
func TestTenBitsLiftTheCodec(t *testing.T) {
	base := File{Size: 3_000_000_000, Runtime: 6000, Year: 2020, Res: 1080, Video: "hevc", Audio: "eac3", Chans: "5.1"}
	at := func(d int) File { b := base; b.Depth = d; return b }
	if at(0).Note() != at(8).Note() {
		t.Errorf("a file that does not say its bits scores as at 8: %v and %v", at(0).Note(), at(8).Note())
	}
	if !(at(10).Note() > at(8).Note()) || at(12).Note() != at(10).Note() {
		t.Errorf("10 bits must score above 8, and 12 as 10: 8:%v 10:%v 12:%v", at(8).Note(), at(10).Note(), at(12).Note())
	}
	if a, b := at(10).codecEff(), at(8).codecEff(); math.Abs(a/b-1.1) > 1e-9 {
		t.Errorf("10 bits count for 10%% more: %v over %v", a, b)
	}
	node, err := exec.LookPath("node")
	if err != nil {
		return
	}
	dir := t.TempDir()
	var in []map[string]any
	for _, d := range []int{0, 8, 10, 12} {
		f := at(d)
		in = append(in, map[string]any{"size": f.Size, "runtime": f.Runtime, "year": f.Year, "res": f.Res, "video": f.Video, "audio": f.Audio, "chans": f.Chans, "depth": d})
	}
	body, _ := json.Marshal(in)
	for name, content := range map[string]string{"score.js": scoreJS, "in.json": string(body),
		"run.js": `const F=require('./score.js');const a=JSON.parse(require('fs').readFileSync('./in.json','utf8'));process.stdout.write(JSON.stringify(a.map(x=>F.scoreFile(x))));`} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command(node, "run.js")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("node: %v", err)
	}
	var got []struct {
		Note  float64
		Limit struct{ Detail string }
	}
	if err := json.Unmarshal(out, &got); err != nil || len(got) != 4 {
		t.Fatalf("answer: %v", err)
	}
	for i, d := range []int{0, 8, 10, 12} {
		if got[i].Note != at(d).Note() || got[i].Limit.Detail != at(d).Limit().Detail {
			t.Errorf("%d bits: score.js says %v (%q), Go says %v (%q)", d, got[i].Note, got[i].Limit.Detail, at(d).Note(), at(d).Limit().Detail)
		}
	}
	for _, tc := range []struct {
		d    any
		want int
	}{{10.0, 10}, {"10", 10}, {8.0, 8}, {nil, 0}, {"x", 0}, {-1.0, 0}} {
		f := fileFromCopy(&apiFile{Size: 1, MediaInfo: &apiMedia{Width: 1920, Height: 1080, Depth: tc.d}}, apiTitle{Year: 2020}, 6000)
		if f.Depth != tc.want {
			t.Errorf("bit_depth %v read as %v, want %v", tc.d, f.Depth, tc.want)
		}
	}
}

// A movie that is only a download in progress is scored from its release name, and it is not in the Home average.
func TestTheHomeAverageLeavesOutMoviesThatAreOnlyDownloads(t *testing.T) {
	good := newRow("Good (2010)", File{Size: 8_000_000_000, Runtime: 6000, Year: 2010, Res: 1080, Video: "hevc", Audio: "eac3", Chans: "5.1"}, "", false)
	est := newRow("Queued (2020)", File{Size: 0, Runtime: 7200, Year: 2020, Res: 1080, Video: "h264", Audio: "ac3", Chans: "5.1"}, "Queued.2020.1080p-GRP", true)
	if est.Note >= 3 {
		t.Fatalf("the queued download scores low, which is why it must not count: %.1f", est.Note)
	}
	c := WidgetCard(&Snapshot{Rows: []Row{good, est}})
	if c.Rows[0].Value != fmt.Sprint(score100(good.Note)) {
		t.Errorf("the average is the one of the movie that has a file: %s, want %d", c.Rows[0].Value, score100(good.Note))
	}
	if c := WidgetCard(&Snapshot{Rows: []Row{est}}); c.Rows[0].Value != "" || !strings.Contains(c.Rows[0].Text, "No file") {
		t.Errorf("only a download: nothing to average: %+v", c.Rows[0])
	}
}
