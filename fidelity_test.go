package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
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
	if !strings.Contains(string(out.Data.Body), "Old Film<span>1962</span>") || strings.Contains(string(out.Data.Body), ">Show<") {
		t.Errorf("page body wrong: movie missing or series included")
	}
}
