package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

// Golden values computed with the original Python scoring script (barème v3).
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
		{3700000000, 6000, 1960, 2160, "hevc", "flac", "1.0", 6.7},
		{1700000000, 7200, 2023, 1080, "h264", "aac", "5.1", 4.2},
		{9720000000, 12000, 2019, 1080, "hevc", "eac3", "5.1", 9.1},
		{8000000000, 9000, 1962, 1080, "h264", "dts", "2.0", 9.0},
		{60000000000, 10000, 2023, 2160, "hevc", "truehd", "7.1", 10.0},
		{1000000000, 5400, 1975, 720, "h264", "mp3", "2.0", 5.3},
		{4000000000, 7000, 2010, 1080, "av1", "opus", "5.1", 8.8},
	}
	for _, c := range cases {
		got := File{c.size, c.rt, c.year, c.res, c.video, c.audio, c.ch}.Note()
		if got != c.want {
			t.Errorf("%+v: got %.1f, want %.1f", c, got, c.want)
		}
	}
}

func TestParseRelease(t *testing.T) {
	res, v, a, ch := ParseRelease("Au.Revoir.La.Haut.2017.VOF.1080p.BluRay.AC3.5.1.x265-NOTAG")
	if res != 1080 || v != "hevc" || a != "ac3" || ch != "5.1" {
		t.Fatalf("got %d %s %s %s", res, v, a, ch)
	}
	res, v, a, ch = ParseRelease("Film.2160p.WEB-DL.DDP5.1.Atmos.TrueHD.7.1.AV1-GRP")
	if res != 2160 || v != "av1" || a != "truehd" || ch != "7.1" {
		t.Fatalf("got %d %s %s %s", res, v, a, ch)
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
	if strings.Contains(out, "<script>alert(1)") {
		t.Error("film title was not escaped")
	}
	if !strings.Contains(out, "Good (2010)") || !strings.Contains(out, "2 movies") {
		t.Error("page is missing a row or the count")
	}
	if strings.Index(out, "&lt;script&gt;") > strings.Index(out, "Good (2010)") {
		t.Error("rows are not sorted lowest first")
	}
}

// A fake HolyArrs that implements the library routes and the pages hook as we understand them.
func TestServeAgainstFakeHolyArrs(t *testing.T) {
	var mu sync.Mutex
	var declared, answered []byte
	served := false
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/titles", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"titles":[{"id":1,"name":"Old Film","year":1962,"kind":"movie","runtime_minutes":100},{"id":2,"name":"Show","year":2020,"kind":"series"}]}`)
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
	if !strings.Contains(string(out.Data.Body), `title="Old Film">Old Film</span><span class="y">1962</span>`) || strings.Contains(string(out.Data.Body), ">Show<") {
		t.Errorf("page body wrong: movie missing or series included")
	}
}

func TestLimitPicksTheBiggestLever(t *testing.T) {
	// A starved 1080p H.264 file with AC3: the bitrate is the problem, and the card says so.
	low := File{1_700_000_000, 7200, 2023, 1080, "h264", "ac3", "5.1"}
	if l := low.Limit(); l.Short != "low bitrate" || !strings.Contains(l.Detail, "Mb/s") {
		t.Errorf("starved file: %+v", l)
	}
	// Plenty of bitrate but a lossy mono-ish track: audio is the weak spot.
	aud := File{26_300_000_000, 6780, 2017, 1080, "h264", "aac", "2.0"}
	if l := aud.Limit(); l.Short != "audio" {
		t.Errorf("audio file: %+v", l)
	}
	// A 1080p remux with lossless sound is stopped only by the resolution.
	cap := File{30_000_000_000, 7200, 2020, 1080, "h264", "truehd", "7.1"}
	if l := cap.Limit(); l.Short != "resolution cap" {
		t.Errorf("1080p remux: %+v", l)
	}
	// A 4K remux has nothing to gain.
	top := File{60_000_000_000, 10000, 2023, 2160, "hevc", "truehd", "7.1"}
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
	if m.MinApp != "1.3.28" {
		t.Errorf("min_app_version should be 1.3.28 (plugin pages fill the window), got %q", m.MinApp)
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
