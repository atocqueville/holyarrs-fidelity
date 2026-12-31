package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Golden values computed with the original Python scoring script (barème v3). Barème v4 lowered the 4K
// reference bitrate from 9 to 5.5 Mbit/s: the 4K case below is the v3 value recomputed with it (it was 6.7).
func TestNoteMatchesPython(t *testing.T) {
	cases := []struct {
		size             int64
		rt               float64
		year, res        int
		video, audio, ch string
		want             float64
	}{
		{5800000000, 6780, 2017, 1080, "hevc", "ac3", "5.1", 9.1},
		{26300000000, 6780, 2017, 1080, "h264", "truehd", "7.1", 9.6},
		{2400000000, 6780, 2017, 1080, "hevc", "eac3", "5.1", 6.7},
		{3700000000, 6000, 1960, 2160, "hevc", "flac", "1.0", 8.0},
		{1700000000, 7200, 2023, 1080, "h264", "aac", "5.1", 4.2},
		{9720000000, 12000, 2019, 1080, "hevc", "eac3", "5.1", 9.1},
		{8000000000, 9000, 1962, 1080, "h264", "dts", "2.0", 9.0},
		{60000000000, 10000, 2023, 2160, "hevc", "truehd", "7.1", 10.0},
		{1000000000, 5400, 1975, 720, "h264", "mp3", "2.0", 5.3},
		{4000000000, 7000, 2010, 1080, "av1", "opus", "5.1", 8.8},
	}
	for _, c := range cases {
		got := File{Size: c.size, Runtime: c.rt, Year: c.year, Res: c.res, Video: c.video, Audio: c.audio, Chans: c.ch}.Note()
		if got != c.want {
			t.Errorf("%+v: got %.1f, want %.1f", c, got, c.want)
		}
	}
}

func TestRenderPageEscapesAndCounts(t *testing.T) {
	s := &Snapshot{At: time.Unix(0, 0).UTC(), Rows: []Row{
		{Film: "<script>alert(1)</script> (2000)", Note: 4.2, Res: 1080, Video: "h264", Audio: "ac3", Chans: "5.1", Mbps: 2, GB: 1.7, Release: "x"},
		{Film: "Good (2010)", Note: 9.1, Res: 1080, Video: "hevc", Audio: "eac3", Chans: "5.1", Mbps: 9, GB: 8, Release: "y"},
	}}
	b, err := RenderPage(s)
	if err != nil {
		t.Fatal(err)
	}
	out := string(b)
	if strings.Contains(out, "<script>alert(1)") || strings.Contains(out, "alert(1)</script>") {
		t.Error("film title was not escaped in the data the page carries")
	}
	if !strings.Contains(out, "Good (2010)") || !strings.Contains(out, "2 movies") {
		t.Error("page is missing a movie or the count")
	}
	if i, j := strings.Index(out, `\u003cscript\u003ealert(1)`), strings.Index(out, "Good (2010)"); i < 0 || j < 0 || i > j {
		t.Errorf("movies are not sorted lowest first (%d, %d)", i, j)
	}
}

// A fake HolyArrs that implements the library routes and the pages hook as we understand them.
func TestServeAgainstFakeHolyArrs(t *testing.T) {
	var mu sync.Mutex
	var declared, answered []byte
	served := false
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/titles", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"titles":[{"id":1,"name":"Old Film","year":1962,"kind":"movie","runtime_minutes":100},{"id":2,"name":"Odd Thing","year":2020,"kind":"album"},{"id":3,"name":"Some Show","year":2020,"kind":"show","runtime_minutes":45}]}`)
	})
	mux.HandleFunc("/api/v1/titles/3/episodes", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("files") != "1" {
			t.Error("the episodes are asked for without their files")
		}
		f := `{"file":{"State":"present","Role":"main","Size":1000000000,"MediaInfo":{"width":1920,"height":1080,"audio_codec":"aac","video_codec":"h264","audio_channels":"2.0","runtime_seconds":2700}}}`
		io.WriteString(w, `{"episodes":[{"season":1,"episode":1,"name":"Pilot","slots":[`+f+`]},{"season":1,"episode":2,"name":"Two","slots":[`+f+`]},{"season":2,"episode":1,"name":"Back","slots":[`+f+`]},{"season":2,"episode":2,"name":"No file","slots":[{"state":"missing"}]}]}`)
	})
	mux.HandleFunc("/api/v1/downloads/view", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, `{"downloads":[]}`) })
	mux.HandleFunc("/api/v1/titles/1/copies", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"files":[{"State":"present","Role":"main","Size":6000000000,"ReleaseName":"Old.Film.1962.1080p","MediaInfo":{"width":1920,"height":1080,"audio_codec":"ac3","video_codec":"h264","audio_channels":"2.0","runtime_seconds":6000}}]}`)
	})
	mux.HandleFunc("/api/v1/plugin-hooks/pages", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			http.Error(w, "no", 401)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		b, _ := io.ReadAll(r.Body)
		switch r.Method {
		case "PUT":
			declared = b
		case "POST":
			answered = b
		case "GET":
			if !served {
				served = true
				io.WriteString(w, `{"id":"j1","op":"file","payload":{"path":"fidelity.html"}}`)
				return
			}
			w.WriteHeader(204)
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c := NewClient(srv.URL, "tok", "")
	go serve(ctx, c, NewCache(c, time.Minute))
	for i := 0; i < 100; i++ {
		mu.Lock()
		done := answered != nil
		mu.Unlock()
		if done {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if !strings.Contains(string(declared), `"file":"fidelity.html"`) {
		t.Errorf("page not declared: %s", declared)
	}
	if !strings.Contains(string(declared), `"sidebar":{"section":"library"}`) {
		t.Errorf("the page suggests last in the Library section, under Statistics: %s", declared)
	}
	var out struct {
		Job  string `json:"job"`
		Data struct {
			Status int    `json:"status"`
			Body   []byte `json:"body"` // base64 on the wire, as HolyArrs reads it
		} `json:"data"`
	}
	if err := json.Unmarshal(answered, &out); err != nil || out.Job != "j1" {
		t.Fatalf("bad answer %s (%v)", answered, err)
	}
	body := string(out.Data.Body)
	if !strings.Contains(body, `["Old Film",1962,6000000000,6000,1080,"h264","ac3","2.0",1,0,0]`) || strings.Contains(body, "Odd Thing") {
		t.Errorf("page body wrong: movie missing or another kind included")
	}
	if !strings.Contains(body, `"n":"Some Show","y":2020,"id":3`) {
		t.Errorf("page body wrong: the show is missing")
	}
}

func TestLimitPicksTheBiggestLever(t *testing.T) {
	// A starved 1080p H.264 file with AC3: the bitrate is the problem, and the card says so.
	low := File{Size: 1_700_000_000, Runtime: 7200, Year: 2023, Res: 1080, Video: "h264", Audio: "ac3", Chans: "5.1"}
	if l := low.Limit(); l.Short != "low bitrate" || !strings.Contains(l.Detail, "Mb/s") {
		t.Errorf("starved file: %+v", l)
	}
	// Plenty of bitrate but a lossy mono-ish track: audio is the weak spot.
	aud := File{Size: 26_300_000_000, Runtime: 6780, Year: 2017, Res: 1080, Video: "h264", Audio: "aac", Chans: "2.0"}
	if l := aud.Limit(); l.Short != "audio" {
		t.Errorf("audio file: %+v", l)
	}
	// A 1080p remux with lossless sound is stopped only by the resolution.
	cap := File{Size: 30_000_000_000, Runtime: 7200, Year: 2020, Res: 1080, Video: "h264", Audio: "truehd", Chans: "7.1"}
	if l := cap.Limit(); l.Short != "resolution cap" {
		t.Errorf("1080p remux: %+v", l)
	}
	// A 4K remux has nothing to gain.
	top := File{Size: 60_000_000_000, Runtime: 10000, Year: 2023, Res: 2160, Video: "hevc", Audio: "truehd", Chans: "7.1"}
	if l := top.Limit(); l.Short != "no weak spot" {
		t.Errorf("4K remux: %+v", l)
	}
}

func TestCardsFollowHolyArrsRules(t *testing.T) {
	s := demoSnapshot()
	for i := range s.Rows {
		s.Rows[i].ID = i + 1
	}
	check := func(name string, c Card) {
		if c.Title == "" || len(c.Rows) == 0 || len(c.Rows) > 20 {
			t.Errorf("%s: bad card %+v", name, c)
		}
		for _, r := range c.Rows {
			for _, x := range []string{r.Text, r.Sub} {
				if strings.ContainsAny(x, "<>") || len([]rune(x)) > 200 {
					t.Errorf("%s: text refused by HolyArrs: %q", name, x)
				}
			}
			if r.Text == "" {
				t.Errorf("%s: empty text", name)
			}
			if r.Link != "" && !regexp.MustCompile(`^/[a-z0-9][a-z0-9/_\-?=&.]*$`).MatchString(r.Link) {
				t.Errorf("%s: link refused: %q", name, r.Link)
			}
		}
		// HolyArrs refuses unknown fields, so only these four may ever appear.
		b, _ := json.Marshal(c)
		var generic struct {
			Rows []map[string]any `json:"rows"`
		}
		_ = json.Unmarshal(b, &generic)
		for _, row := range generic.Rows {
			for k := range row {
				if k != "value" && k != "text" && k != "sub" && k != "title_id" && k != "link" {
					t.Errorf("%s: unknown field %q", name, k)
				}
			}
		}
	}
	w := WidgetCard(s)
	check("widget", w)
	if len(w.Rows) != 1 || w.Rows[0].Value == "" || w.Rows[0].Link != pagePath || w.Rows[0].Sub == "" {
		t.Errorf("widget should be one figure that links to the page, with a sub line: %+v", w.Rows)
	}
	if r, ok := s.FindRow(3); !ok {
		t.Fatal("row 3 not found")
	} else {
		sc := SectionCard(r)
		check("section", sc)
		if len(sc.Rows) != 2 || sc.Rows[0].Value == "" || sc.Rows[0].Text != "/ 100" {
			t.Errorf("section: %+v", sc)
		}
	}
	if _, ok := s.FindRow(0); ok {
		t.Error("id 0 must never match")
	}
	check("empty widget", WidgetCard(&Snapshot{}))
}

func TestSectionsAndWidgetAgainstFakeHolyArrs(t *testing.T) {
	var mu sync.Mutex
	var widget, answer []byte
	served := false
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/titles", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"titles":[{"id":7,"name":"Old Film","year":1962,"kind":"movie","runtime_minutes":100}]}`)
	})
	mux.HandleFunc("/api/v1/downloads/view", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, `{"downloads":[]}`) })
	mux.HandleFunc("/api/v1/titles/7/copies", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"files":[{"State":"present","Role":"main","Size":6000000000,"ReleaseName":"Old.Film.1962.1080p","MediaInfo":{"width":1920,"height":1080,"audio_codec":"ac3","video_codec":"h264","audio_channels":"2.0","runtime_seconds":6000}}]}`)
	})
	mux.HandleFunc("/api/v1/plugin-hooks/home-widget", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		widget, _ = io.ReadAll(r.Body)
	})
	mux.HandleFunc("/api/v1/plugin-hooks/sections", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case "POST":
			answer, _ = io.ReadAll(r.Body)
		case "GET":
			if !served && widget != nil { // ask once the first scan is done
				served = true
				io.WriteString(w, `{"id":"s1","op":"section","payload":{"title_id":7}}`)
				return
			}
			w.WriteHeader(204)
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c := NewClient(srv.URL, "tok", "")
	cache := NewCache(c, time.Minute)
	go keepWidget(ctx, c, cache, Options{Home: true, MoviePage: true})
	go serveSections(ctx, c, cache, Options{Home: true, MoviePage: true})
	for i := 0; i < 100; i++ {
		mu.Lock()
		done := answer != nil
		mu.Unlock()
		if done {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if !strings.Contains(string(widget), "library average") || !strings.Contains(string(widget), `"value"`) {
		t.Errorf("widget: %s", widget)
	}
	if !strings.Contains(string(answer), `"job":"s1"`) || !strings.Contains(string(answer), "/ 100") || !strings.Contains(string(answer), "Held back by") {
		t.Errorf("section answer: %s", answer)
	}
}

func TestOptions(t *testing.T) {
	t.Setenv("HOLYARRS_PLUGIN_SETTING_SHOW_HOME", "")
	t.Setenv("HOLYARRS_PLUGIN_SETTING_SHOW_MOVIE_PAGE", "")
	if o := LoadOptions(); !o.Home || !o.MoviePage {
		t.Errorf("both cards should be on by default: %+v", o)
	}
	t.Setenv("HOLYARRS_PLUGIN_SETTING_SHOW_MOVIE_PAGE", "false")
	if o := LoadOptions(); !o.Home || o.MoviePage {
		t.Errorf("only the movie page card should be off: %+v", o)
	}
}

func TestFilterOptionsFollowTheLibrary(t *testing.T) {
	rows := []pageRow{
		{Row: Row{Res: 1080, Video: "h264", Audio: "ac3"}, ResLabel: "1080p"},
		{Row: Row{Res: 2160, Video: "hevc", Audio: "eac3"}, ResLabel: "4K"},
		{Row: Row{Res: 1080, Video: "hevc", Audio: "ac3"}, ResLabel: "1080p"},
		{Row: Row{Res: 1080, Video: "hevc", Audio: ""}, ResLabel: "1080p"},
	}
	res, video, audio := options(rows)
	if len(res) != 2 || res[0].Label != "4K" || res[1].Label != "1080p" || res[1].N != 3 {
		t.Errorf("resolutions should be the ones present, highest first: %+v", res)
	}
	if len(video) != 2 || video[0].Label != "HEVC" || video[0].N != 3 {
		t.Errorf("video codecs should be the ones present, most common first: %+v", video)
	}
	if len(audio) != 2 || audio[0].Value != "ac3" || audio[0].N != 2 {
		t.Errorf("audio codecs should skip an empty one: %+v", audio)
	}
}

// The manifest is what HolyArrs reads: its settings must be the ones the plugin looks up, and it
// must ask for the HolyArrs version the page and the cards were built for.
func TestManifest(t *testing.T) {
	b, err := os.ReadFile("holyarrs-plugin.json")
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Version  string `json:"version"`
		MinApp   string `json:"min_app_version"`
		WhatsNew string `json:"whats_new"`
		Settings []struct {
			Key, Type string
			Default   any
		} `json:"settings"`
	}
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if m.MinApp != "1.4.1" {
		t.Errorf("min_app_version should be 1.4.1 (HolyArrs 1.4.0 refuses the sidebar of the page declaration), got %q", m.MinApp)
	}
	if n := len([]rune(m.WhatsNew)); n > 300 { // the catalog check refuses a longer one
		t.Errorf("whats_new is %d characters, the most is 300", n)
	}
	keys := map[string]bool{}
	for _, s := range m.Settings {
		keys[s.Key] = true
		if s.Type != "toggle" || s.Default != true {
			t.Errorf("setting %q should be a toggle that is on by default: %+v", s.Key, s)
		}
	}
	for _, want := range []string{"show_home", "show_movie_page"} {
		if !keys[want] {
			t.Errorf("manifest has no setting %q, which LoadOptions reads", want)
		}
	}
}

func TestShowRowAveragesItsEpisodes(t *testing.T) {
	ep := func(season, n int, size int64, h int, v string) apiEpisode {
		f := apiFile{State: "present", Role: "main", Size: size, MediaInfo: &apiMedia{Width: h * 16 / 9, Height: h, VCodec: v, ACodec: "aac", AChans: "2.0", Seconds: 2700}}
		e := apiEpisode{Season: season, Episode: n, Name: "Ep"}
		e.Slots = append(e.Slots, apiSlot{File: &f})
		return e
	}
	show := apiTitle{ID: 7, Name: "Show", Year: 2020, Kind: "show", Runtime: 45}
	eps := []apiEpisode{ep(2, 1, 5_000_000_000, 1080, "hevc"), ep(1, 1, 1_000_000_000, 1080, "h264"), ep(1, 2, 1_000_000_000, 1080, "h264"), ep(0, 1, 500_000_000, 720, "h264"),
		{Season: 3, Episode: 1, Slots: []apiSlot{{File: &apiFile{State: "missing", Role: "main"}}}}}
	r, ok := showRow(show, eps)
	if !ok {
		t.Fatal("a show with files gets a row")
	}
	note := func(e apiEpisode) float64 {
		return newRow("", fileFromCopy(e.Slots[0].File, show, 2700), "").Note
	}
	near := func(got, want float64) bool { return got > want-0.011 && got < want+0.011 }
	if want := (note(eps[0]) + note(eps[1]) + note(eps[2]) + note(eps[3])) / 4; !near(r.Note, want) {
		t.Errorf("show note = %v, want the average of its four episodes, %v", r.Note, want)
	}
	if r.Episodes != 4 || r.Film != "Show (2020)" || r.ID != 7 || r.Res != 1080 {
		t.Errorf("show row = %+v", r)
	}
	// Seasons in order, the specials last, and a season with no file is not listed.
	var names []string
	for _, s := range r.Children {
		names = append(names, s.Film)
	}
	if strings.Join(names, ",") != "Season 1,Season 2,Specials" {
		t.Fatalf("seasons = %v", names)
	}
	s1 := r.Children[0]
	if s1.Episodes != 2 || s1.Season != 1 || len(s1.Children) != 0 || !near(s1.Note, note(eps[1])) {
		t.Errorf("season 1 = %+v", s1)
	}
	if _, ok := showRow(show, []apiEpisode{eps[4]}); ok {
		t.Error("a show with no file present gets no row")
	}
}

func TestPageHasTheSelectorAndBothKinds(t *testing.T) {
	b, err := RenderPage(demoSnapshot())
	if err != nil {
		t.Fatal(err)
	}
	out := string(b)
	for _, want := range []string{`data-k="movie" aria-pressed="true"`, `data-k="show" aria-pressed="false"`, `class="card" data-kind="movie"`, `class="card" data-kind="show" hidden`, `class="fl" data-kind="show" hidden`, "Sample Series", "Episodes", `"n":"Season 2"`, `"s":2`, `placeholder="Search"`, "Fidelity.episodeRows", `id="data"`, "open:'/library/'+id", "data-to", `id="again"`, "Scores updated"} {
		if !strings.Contains(out, want) {
			t.Errorf("page is missing %q", want)
		}
	}
	// The episodes are not in the page: it reads them when a season opens.
	if strings.Contains(out, "S02E03") {
		t.Error("the page carries episode rows")
	}
	// The home and movie page cards stay about movies.
	if strings.Contains(WidgetCard(demoSnapshot()).Title+fmtRows(WidgetCard(demoSnapshot())), "Sample Series") {
		t.Error("the Home card must not count TV shows")
	}
}

func fmtRows(c Card) string {
	var sb strings.Builder
	for _, r := range c.Rows {
		sb.WriteString(r.Value + r.Text + r.Sub)
	}
	return sb.String()
}

// The Refresh button reloads the page, and the plugin can only tell that a person asked again by the request itself.
// So a page view scans again when the last scan is older than 15 minutes, where the Home card's cache time is
// ten minutes; a view just after a scan shows it as it is.
func TestOpeningThePageAgainScansAgainAfterFifteenMinutes(t *testing.T) {
	var scans int
	var mu sync.Mutex
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/titles", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("kind") == "movie" { // a scan asks for the movies and for the shows
			mu.Lock()
			scans++
			mu.Unlock()
		}
		io.WriteString(w, `{"titles":[{"id":1,"name":"Old Film","year":1962,"kind":"movie","runtime_minutes":100}]}`)
	})
	mux.HandleFunc("/api/v1/titles/1/copies", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"files":[{"State":"present","Role":"main","Size":6000000000,"MediaInfo":{"width":1920,"height":1080,"audio_codec":"ac3","video_codec":"h264","audio_channels":"2.0","runtime_seconds":6000}}]}`)
	})
	mux.HandleFunc("/api/v1/downloads/view", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, `{"downloads":[]}`) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c := NewClient(srv.URL, "tok", "")
	cache := NewCache(c, 10*time.Minute)
	ctx := context.Background()
	count := func() int { mu.Lock(); defer mu.Unlock(); return scans }

	if _, err := cache.Page(ctx); err != nil || count() != 1 {
		t.Fatalf("the first view scans once: %v, %d scans", err, count())
	}
	if _, err := cache.Page(ctx); err != nil || count() != 1 {
		t.Errorf("a view right after a scan shows it as it is: %d scans", count())
	}
	age := func(d time.Duration) { cache.mu.Lock(); cache.snap.At = time.Now().Add(-d); cache.mu.Unlock() }
	age(14 * time.Minute)
	if _, err := cache.Page(ctx); err != nil || count() != 1 {
		t.Errorf("a view 14 minutes after a scan shows it as it is: %d scans", count())
	}
	age(16 * time.Minute)
	if _, err := cache.Page(ctx); err != nil || count() != 2 {
		t.Errorf("a view 16 minutes after a scan scans again: %d scans", count())
	}
}

// HolyArrs waits 10 seconds for a page file and then drops the request (the plugin's late answer gets a 404).
// So a page view whose scan is slow is told so after a moment, and the scan carries on on its own, whatever the age of the old scores.
func TestASlowScanDoesNotHoldThePageBack(t *testing.T) {
	var mu sync.Mutex
	slow := false
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/titles", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		s := slow
		mu.Unlock()
		if s {
			time.Sleep(600 * time.Millisecond)
		}
		io.WriteString(w, `{"titles":[{"id":1,"name":"Old Film","year":1962,"kind":"movie","runtime_minutes":100}]}`)
	})
	mux.HandleFunc("/api/v1/titles/1/copies", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"files":[]}`)
	})
	mux.HandleFunc("/api/v1/downloads/view", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, `{"downloads":[]}`) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	cache := NewCache(NewClient(srv.URL, "tok", ""), 10*time.Minute)
	ctx := context.Background()
	// Nothing to show yet and a scan that is not quick: the loader, and the scan goes on.
	mu.Lock()
	slow = true
	mu.Unlock()
	start := time.Now()
	if _, err := cache.PageWithin(ctx, 100*time.Millisecond); !errors.Is(err, errScanning) || time.Since(start) > 400*time.Millisecond {
		t.Fatalf("the first view is told the library is being scanned, quickly: %v, %s", err, time.Since(start))
	}
	time.Sleep(900 * time.Millisecond)
	first := cache.Peek()
	if first == nil {
		t.Fatal("the scan carries on after the answer")
	}
	// Old scores and a scan that is slow: still the loader, however long the scan has run.
	age := func(d time.Duration) { cache.mu.Lock(); cache.snap.At = time.Now().Add(-d); cache.mu.Unlock() }
	age(time.Hour)
	if _, err := cache.PageWithin(ctx, 100*time.Millisecond); !errors.Is(err, errScanning) {
		t.Fatalf("a scan that has just begun is waited for: %v", err)
	}
	time.Sleep(900 * time.Millisecond)
	age(time.Hour)
	if _, err := cache.PageWithin(ctx, 100*time.Millisecond); !errors.Is(err, errScanning) {
		t.Fatalf("old scores are not shown while a scan runs: %v", err)
	}
	time.Sleep(900 * time.Millisecond)
	// A quick scan is just waited for.
	mu.Lock()
	slow = false
	mu.Unlock()
	time.Sleep(700 * time.Millisecond)
	age(time.Hour)
	if s, err := cache.PageWithin(ctx, time.Second); err != nil || s == nil || time.Since(s.At) > 10*time.Second {
		t.Errorf("a quick scan gives fresh scores: %v", err)
	}
}

// The loader page says how far the scan is, and asks again by itself.
func TestTheLoaderPageSaysHowFarTheScanIs(t *testing.T) {
	page := func(p Progress, d time.Duration, ok bool) string { return string(loaderPage(p, d, ok)) }
	for _, c := range []struct {
		name string
		got  string
		want []string
	}{
		{"asking", page(Progress{Phase: "list"}, 3*time.Second, true), []string{"Asking HolyArrs for your titles", "Running for 3 s", "location.reload()", "--ha-bg"}},
		{"listing", page(Progress{Phase: "list", Done: 12400}, 9*time.Second, true), []string{"12,400 titles read so far", "Running for 9 s"}},
		{"details", page(Progress{Phase: "details", Done: 120, Total: 400}, 40*time.Second, true), []string{"Reading the files: 120 of 400", `<progress max="400" value="120"`}},
		{"waiting", page(Progress{}, 0, false), []string{"The scores appear as soon as the scan is done"}},
	} {
		for _, w := range c.want {
			if !strings.Contains(c.got, w) {
				t.Errorf("%s: the loader lacks %q", c.name, w)
			}
		}
	}
	if strings.Contains(page(Progress{Phase: "list", Done: 5}, time.Second, true), "<progress") {
		t.Error("no bar while the total is not known")
	}
}

// The titles are read as they arrive: a list far over 64 MB is no problem, a title with a field of the wrong type
// is skipped and counted, and other keys of the answer are passed over.
func TestTitlesAreReadAsTheyArrive(t *testing.T) {
	pad := strings.Repeat("x", 1000)
	mux := http.NewServeMux()
	mux.HandleFunc("/big", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"count":3,"titles":[`)
		for i := 1; i <= 70000; i++ { // about 70 MB
			if i > 1 {
				io.WriteString(w, ",")
			}
			fmt.Fprintf(w, `{"id":%d,"name":"Film %d","year":2010,"kind":"movie","overview":"%s"}`, i, i, pad)
			if i == 5 {
				io.WriteString(w, `,{"id":"oops","name":"Bad","year":"nineteen","kind":"movie"}`)
			}
		}
		io.WriteString(w, `],"after":{"x":1}}`)
	})
	mux.HandleFunc("/down", func(w http.ResponseWriter, r *http.Request) { http.Error(w, "no", 503) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c := NewClient(srv.URL, "tok", "")
	n, last := 0, 0
	skipped, err := c.Titles(context.Background(), "/big", func(t apiTitle) { n++; last = t.ID })
	if err != nil || n != 70000 || last != 70000 || skipped != 1 {
		t.Errorf("70,000 titles, one skipped: %v, read %d, last %d, skipped %d", err, n, last, skipped)
	}
	if _, err := c.Titles(context.Background(), "/down", func(apiTitle) {}); err == nil || !strings.Contains(err.Error(), "503") {
		t.Errorf("an error status is an error: %v", err)
	}
}

// libraryServer serves a small library whose pieces the tests change: the movies' titles and downloads, and
// whether the request for the episodes of show 50 fails.
func libraryServer(t *testing.T, titles, downloads string, failShow *bool) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/titles", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, titles) })
	mux.HandleFunc("/api/v1/downloads/view", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, downloads) })
	mux.HandleFunc("/api/v1/titles/50/episodes", func(w http.ResponseWriter, r *http.Request) {
		if failShow != nil && *failShow {
			http.Error(w, "busy", 503)
			return
		}
		f := `{"file":{"State":"present","Role":"main","Size":1000000000,"MediaInfo":{"width":1280,"height":720,"audio_codec":"aac","video_codec":"h264","audio_channels":"2.0","runtime_seconds":2700}}}`
		io.WriteString(w, `{"episodes":[{"season":1,"episode":1,"name":"One","slots":[`+f+`]}]}`)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

const goodFile = `{"State":"present","Role":"main","Size":12000000000,"MediaInfo":{"width":1920,"height":1080,"audio_codec":"eac3","video_codec":"hevc","audio_channels":"5.1","runtime_seconds":6000}}`

// A download is never scored: a movie that is only a download is not on the page, and one that has a file
// keeps the score of that file.
func TestADownloadIsNeverScored(t *testing.T) {
	titles := `{"titles":[
{"id":1,"name":"Has File","year":2010,"kind":"movie","runtime_minutes":100,"slots":[{"file":` + goodFile + `}]},
{"id":2,"name":"Only Download","year":2010,"kind":"movie","runtime_minutes":100,"slots":[{"state":"wanted"}]}]}`
	downloads := `{"downloads":[{"state":"queued","title_id":1,"name":"Has.File.2010.480p.x264-GRP","size":0},{"state":"downloading","title_id":2,"name":"Only.Download.2010.1080p.WEB.x265-GRP","size":8000000000}]}`
	srv := libraryServer(t, titles, downloads, nil)
	snap, err := Fetch(context.Background(), NewClient(srv.URL, "tok", ""))
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Rows) != 1 || snap.Rows[0].ID != 1 || snap.Rows[0].Res != 1080 || snap.Rows[0].GB != 12 {
		t.Errorf("only the movie that has a file is scored: %+v", snap.Rows)
	}
	if len(snap.NoFile) != 1 {
		t.Errorf("the movie with only a download has no file: %v", snap.NoFile)
	}
}

// A file HolyArrs has not read yet (no media info, or an empty one) is left out: it would be scored as a 480p file.
func TestAFileNotReadYetIsLeftOut(t *testing.T) {
	titles := `{"titles":[
{"id":1,"name":"Read","year":2010,"kind":"movie","runtime_minutes":100,"slots":[{"file":` + goodFile + `}]},
{"id":2,"name":"Null","year":2010,"kind":"movie","runtime_minutes":100,"slots":[{"file":{"State":"present","Role":"main","Size":5000000000,"MediaInfo":null}}]},
{"id":3,"name":"Empty","year":2010,"kind":"movie","runtime_minutes":100,"slots":[{"file":{"State":"present","Role":"main","Size":5000000000,"MediaInfo":{}}}]},
{"id":4,"name":"Nothing","year":2010,"kind":"movie","runtime_minutes":100,"slots":[{"state":"wanted"}]}]}`
	srv := libraryServer(t, titles, `{"downloads":[]}`, nil)
	snap, err := Fetch(context.Background(), NewClient(srv.URL, "tok", ""))
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Rows) != 1 || snap.Rows[0].ID != 1 {
		t.Errorf("only the file that was read is scored: %+v", snap.Rows)
	}
	if len(snap.NoFile) != 1 || snap.NoFile[0] != "Nothing (2010)" {
		t.Errorf("a file not read yet is not a movie without a file: %v", snap.NoFile)
	}
	eps := []apiEpisode{{Season: 1, Episode: 1, Slots: []apiSlot{{File: &apiFile{State: "present", Size: 1e9}}}}}
	if rows := episodeRows(apiTitle{Year: 2010}, eps); len(rows) != 0 {
		t.Errorf("an episode whose file was not read is left out: %+v", rows)
	}
}

// A scan that missed titles (a request failed) does not replace a whole one: the scores and the Home card stay
// as they were, and the next scan comes soon.
func TestAPartialScanDoesNotReplaceAWholeOne(t *testing.T) {
	titles := `{"titles":[
{"id":1,"name":"Film","year":2010,"kind":"movie","runtime_minutes":100,"slots":[{"file":` + goodFile + `}]},
{"id":50,"name":"Show","year":2015,"kind":"show","runtime_minutes":45,"slots":[]}]}`
	fail := false
	srv := libraryServer(t, titles, `{"downloads":[]}`, &fail)
	cache := NewCache(NewClient(srv.URL, "tok", ""), time.Minute)
	told := make(chan *Snapshot, 4)
	cache.OnScan(func(s *Snapshot) { told <- s })
	ctx := context.Background()

	whole, err := cache.refresh(ctx, true, time.Minute)
	if err != nil || whole.Partial || len(whole.Shows) != 1 || cache.NeedsRetry() {
		t.Fatalf("a whole scan: %v, partial=%v, shows=%d, retry=%v", err, whole != nil && whole.Partial, len(whole.Shows), cache.NeedsRetry())
	}
	<-told
	fail = true
	got, err := cache.refresh(ctx, true, time.Minute)
	if err != nil || got != whole {
		t.Fatalf("the whole scan stays: %v, same=%v", err, got == whole)
	}
	if !cache.NeedsRetry() {
		t.Error("the next scan should come soon")
	}
	select {
	case <-told:
		t.Error("Home is not told of a scan that missed titles")
	case <-time.After(100 * time.Millisecond):
	}
	fail = false
	again, err := cache.refresh(ctx, true, time.Minute)
	if err != nil || again == whole || again.Partial || cache.NeedsRetry() || len(again.Shows) != 1 {
		t.Errorf("the next whole scan is kept: %v, partial=%v, retry=%v", err, again != nil && again.Partial, cache.NeedsRetry())
	}
	// With nothing whole to keep, a partial scan is better than none, and the retry is due.
	fail = true
	first := NewCache(NewClient(srv.URL, "tok", ""), time.Minute)
	if s, err := first.refresh(ctx, true, time.Minute); err != nil || !s.Partial || !first.NeedsRetry() || len(s.Rows) != 1 {
		t.Errorf("a first scan that is partial is shown: %v, %+v", err, s)
	}
}

// A scan asks for the movies and for the shows apart, never for the artists of a music library. Each list is
// sorted by kind again, so a HolyArrs that ignores kind does not give a title twice; and when one list fails the
// scan is partial and the other list is still read.
func TestTheScanAsksForMoviesAndShowsApart(t *testing.T) {
	all := `[{"id":1,"name":"Film","year":2010,"kind":"movie","runtime_minutes":100,"slots":[{"file":` + goodFile + `}]},
{"id":50,"name":"Show","year":2015,"kind":"show","runtime_minutes":45,"slots":[]},
{"id":90,"name":"Artist","year":0,"kind":"artist","slots":[]}]`
	var mu sync.Mutex
	var asked []string
	var failShows, honour bool
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/titles", func(w http.ResponseWriter, r *http.Request) {
		kind := r.URL.Query().Get("kind")
		mu.Lock()
		asked = append(asked, kind)
		fs, h := failShows, honour
		mu.Unlock()
		if kind == "show" && fs {
			http.Error(w, "busy", 503)
			return
		}
		var list []map[string]any
		var raw []map[string]any
		json.Unmarshal([]byte(all), &raw)
		for _, x := range raw {
			if !h || x["kind"] == kind {
				list = append(list, x)
			}
		}
		json.NewEncoder(w).Encode(map[string]any{"titles": list})
	})
	mux.HandleFunc("/api/v1/titles/50/episodes", func(w http.ResponseWriter, r *http.Request) {
		f := `{"file":{"State":"present","Role":"main","Size":1000000000,"MediaInfo":{"width":1280,"height":720,"audio_codec":"aac","video_codec":"h264","audio_channels":"2.0","runtime_seconds":2700}}}`
		io.WriteString(w, `{"episodes":[{"season":1,"episode":1,"name":"One","slots":[`+f+`]}]}`)
	})
	mux.HandleFunc("/api/v1/downloads/view", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, `{"downloads":[]}`) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c := NewClient(srv.URL, "tok", "")
	for _, h := range []bool{true, false} {
		honour = h
		snap, err := Fetch(context.Background(), c)
		if err != nil || snap.Partial || len(snap.Rows) != 1 || len(snap.Shows) != 1 {
			t.Fatalf("honouring kind=%v: %v, %d movies, %d shows", h, err, len(snap.Rows), len(snap.Shows))
		}
	}
	sort.Strings(asked)
	if strings.Join(asked, ",") != "movie,movie,show,show" {
		t.Errorf("each scan asks for movies and for shows: %v", asked)
	}
	failShows = true
	snap, err := Fetch(context.Background(), c)
	if err != nil || !snap.Partial || len(snap.Rows) != 1 || len(snap.Shows) != 0 {
		t.Errorf("a failing list of shows leaves a partial scan with the movies: %v, %+v", err, snap)
	}
}

// reply gives the loader page while the first scan runs, not an error.
func TestReplyGivesTheLoaderWhileTheFirstScanRuns(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/titles", func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(1500 * time.Millisecond)
		io.WriteString(w, `{"titles":[]}`)
	})
	mux.HandleFunc("/api/v1/downloads/view", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, `{"downloads":[]}`) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	cache := NewCache(NewClient(srv.URL, "tok", ""), time.Minute)
	j := job{ID: json.RawMessage(`"j1"`), Op: "file", Payload: json.RawMessage(`{"path":"fidelity.html"}`)}
	start := time.Now()
	out := reply(context.Background(), cache, j)
	ans, ok := out["data"].(feedAnswer)
	if !ok || ans.Status != 200 || !strings.Contains(string(ans.Body), "Reading your library") || out["error"] != nil {
		t.Fatalf("the loader page is the answer: %+v", out)
	}
	if time.Since(start) > time.Second {
		t.Errorf("the loader comes quickly: %s", time.Since(start))
	}
}

// A scan tells how far it is: the titles read so far, then the requests made out of the total of them.
func TestAScanReportsItsProgress(t *testing.T) {
	titles := `{"titles":[
{"id":1,"name":"Film","year":2010,"kind":"movie","runtime_minutes":100,"slots":[{"file":` + goodFile + `}]},
{"id":50,"name":"Show","year":2015,"kind":"show","runtime_minutes":45,"slots":[]}]}`
	srv := libraryServer(t, titles, `{"downloads":[]}`, nil)
	var mu sync.Mutex
	var got []Progress
	_, err := fetchWith(context.Background(), NewClient(srv.URL, "tok", ""), func(p Progress) {
		mu.Lock()
		got = append(got, p)
		mu.Unlock()
	})
	if err != nil || len(got) < 3 {
		t.Fatalf("%v, %v", err, got)
	}
	if got[0].Phase != "list" {
		t.Errorf("it starts by reading the list: %v", got[0])
	}
	last := got[len(got)-1]
	if last.Phase != "details" || last.Total != 1 || last.Done != 1 {
		t.Errorf("it ends with the one show read, of one request in all (the movie's file came with the list): %+v", last)
	}
}

// Callers queued behind a failing scan take its result instead of each running a scan of their own.
func TestQueuedCallersShareAFailedScan(t *testing.T) {
	var scans atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("kind") == "movie" {
			scans.Add(1)
		}
		time.Sleep(150 * time.Millisecond)
		http.Error(w, "busy", http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	cache := NewCache(NewClient(srv.URL, "tok", ""), time.Minute)
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := cache.Page(context.Background()); err == nil {
				t.Error("no snapshot and a failed scan: want an error")
			}
		}()
		time.Sleep(10 * time.Millisecond)
	}
	wg.Wait()
	if n := scans.Load(); n != 1 {
		t.Errorf("%d scans for callers that queued behind one, want 1", n)
	}
}

// The refresh button loads rescan-<time>.js: the plugin then scans again at once, even right after a scan, and
// the page view that follows gets the new scores, not the old ones.
func TestTheRefreshButtonForcesAScan(t *testing.T) {
	var scans atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/titles", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("kind") == "movie" {
			scans.Add(1)
		}
		io.WriteString(w, `{"titles":[]}`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	cache := NewCache(NewClient(srv.URL, "tok", ""), 10*time.Minute)
	ctx := context.Background()
	if _, err := cache.Page(ctx); err != nil || scans.Load() != 1 {
		t.Fatalf("first view: %v, %d scans", err, scans.Load())
	}
	if _, err := cache.Page(ctx); err != nil || scans.Load() != 1 {
		t.Fatalf("a view right after a scan shows it as it is: %d scans", scans.Load())
	}
	before := cache.LastScan()
	j := job{ID: json.RawMessage(`1`), Op: "file", Payload: json.RawMessage(`{"path":"rescan-1700000000000.js"}`)}
	out := reply(ctx, cache, j)
	if a, ok := out["data"].(feedAnswer); !ok || a.Status != 200 || len(a.Body) != 0 {
		t.Fatalf("the rescan file answers at once and empty: %+v", out["data"])
	}
	if _, err := cache.Page(ctx); err != nil {
		t.Fatal(err)
	}
	if n := scans.Load(); n != 2 {
		t.Errorf("one more scan, whether the file's or the page view's: %d scans", n)
	}
	if !cache.LastScan().After(before) {
		t.Error("the time of the last scan moves, which starts the 15 minutes and the 6 hours again")
	}
}

// The page says when the next scan is: the planned one when there is one, else the age after which opening the page scans.
func TestThePageSaysWhenTheNextScanIs(t *testing.T) {
	s := demoSnapshot()
	at := time.Date(2026, 12, 16, 11, 18, 0, 0, time.UTC)
	s.At = at
	b, err := RenderPageNext(s, at.Add(6*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `Next scan <time class="ts" datetime="2026-12-16T17:18:00Z">`) {
		t.Error("the planned scan is the next one")
	}
	b, err = RenderPage(s)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `Next scan when the page is opened after <time class="ts" datetime="2026-12-16T11:33:00Z">`) {
		t.Error("with no planned scan, the next one is the first view after 15 minutes")
	}
}

// A title that keeps failing does not send each page view into a new scan: the last whole scores are shown
// until the next try is due, and the refresh button still scans.
func TestTheOldScoresAreShownUntilTheNextTry(t *testing.T) {
	var scans atomic.Int32
	var fail atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/titles" && r.URL.Query().Get("kind") == "movie":
			scans.Add(1)
			io.WriteString(w, `{"titles":[{"id":1,"name":"Old Film","year":1962,"kind":"movie","runtime_minutes":100}]}`)
		case r.URL.Path == "/api/v1/titles":
			io.WriteString(w, `{"titles":[]}`)
		case fail.Load():
			http.Error(w, "busy", http.StatusServiceUnavailable)
		default:
			io.WriteString(w, `{"files":[{"State":"present","Role":"main","Size":6000000000,"MediaInfo":{"width":1920,"height":1080,"video_codec":"h264","runtime_seconds":6000}}]}`)
		}
	}))
	defer srv.Close()
	cache := NewCache(NewClient(srv.URL, "tok", ""), time.Minute)
	ctx := context.Background()
	whole, err := cache.Page(ctx)
	if err != nil {
		t.Fatal(err)
	}
	old := func() { cache.mu.Lock(); cache.snap.At = time.Now().Add(-time.Hour); cache.mu.Unlock() }
	old()
	fail.Store(true)
	for i := 0; i < 3; i++ {
		if s, err := cache.PageWithin(ctx, time.Second); err != nil || s != whole {
			t.Fatalf("view %d: want the last whole scores, got %v", i, err)
		}
	}
	if n := scans.Load(); n != 2 {
		t.Errorf("%d scans, want 2: the first, then the one that missed a title", n)
	}
	cache.mu.Lock()
	cache.lastEnd = time.Now().Add(-retryTime)
	cache.mu.Unlock()
	if _, err := cache.Page(ctx); err != nil || scans.Load() != 3 {
		t.Errorf("once the next try is due, a view scans: %v, %d scans", err, scans.Load())
	}
	fail.Store(false)
	cache.Rescan(ctx)
	if s, err := cache.Page(ctx); err != nil || s == whole || scans.Load() != 4 {
		t.Errorf("the refresh button scans at once: %v, %d scans", err, scans.Load())
	}
}

func TestTheScanIsPaced(t *testing.T) {
	p := newPacer(5, 100)
	ctx := context.Background()
	start := time.Now()
	for i := 0; i < 5; i++ {
		if err := p.wait(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if d := time.Since(start); d > 20*time.Millisecond {
		t.Errorf("the burst waited %s", d)
	}
	for i := 0; i < 10; i++ {
		if err := p.wait(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if d := time.Since(start); d < 90*time.Millisecond {
		t.Errorf("10 calls past the burst at 100 a second took only %s", d)
	}
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	if p.wait(stopped) == nil {
		t.Error("a stopped plugin must not wait nor call")
	}
}
