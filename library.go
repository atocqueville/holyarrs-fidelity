package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

// Row is one movie of the library with its Fidelity score.
type Row struct {
	Film      string  `json:"film"`
	Year      int     `json:"year"`
	Note      float64 `json:"note"`
	Res       int     `json:"res"`
	Video     string  `json:"video"`
	Audio     string  `json:"audio"`
	Chans     string  `json:"chans"`
	Mbps      float64 `json:"mbps"`
	GB        float64 `json:"gb"`
	Release   string  `json:"release"`
	Estimated bool    `json:"estimated"` // true when the file is still downloading (score from the release name)
	ID        int     `json:"id"`        // the HolyArrs title id, 0 for a made-up movie
	Limit     Limit   `json:"limit"`     // what holds the score back
}

// Snapshot is the whole scored library at one moment.
type Snapshot struct {
	At     time.Time `json:"at"`
	Rows   []Row     `json:"rows"`
	NoFile []string  `json:"no_file"` // movies in the library with no file yet
}

type apiTitle struct {
	ID      int    `json:"id"`
	Name    string `json:"name"`
	Year    int    `json:"year"`
	Kind    string `json:"kind"`
	Runtime int    `json:"runtime_minutes"`
}

type apiMedia struct {
	Width   int     `json:"width"`
	Height  int     `json:"height"`
	ACodec  string  `json:"audio_codec"`
	VCodec  string  `json:"video_codec"`
	AChans  any     `json:"audio_channels"`
	Seconds float64 `json:"runtime_seconds"`
}

type apiFile struct {
	State       string    `json:"State"`
	Role        string    `json:"Role"`
	Size        int64     `json:"Size"`
	ReleaseName string    `json:"ReleaseName"`
	MediaInfo   *apiMedia `json:"MediaInfo"`
}

type apiDownload struct {
	State   string `json:"state"`
	TitleID int    `json:"title_id"`
	Name    string `json:"name"`
	Size    int64  `json:"size"`
}

// Fetch reads the library through the HolyArrs API and scores every movie.
func Fetch(ctx context.Context, c *Client) (*Snapshot, error) {
	var tl struct {
		Titles []apiTitle `json:"titles"`
	}
	if err := c.JSON(ctx, http.MethodGet, "/api/v1/titles?limit=1000", nil, &tl); err != nil {
		return nil, fmt.Errorf("titles: %w", err)
	}
	var movies []apiTitle
	for _, t := range tl.Titles {
		if t.Kind == "movie" {
			movies = append(movies, t)
		}
	}

	// Downloads in progress stand in for the file that is not there yet.
	active := map[int]apiDownload{}
	var dv struct {
		Downloads []apiDownload `json:"downloads"`
	}
	if err := c.JSON(ctx, http.MethodGet, "/api/v1/downloads/view", nil, &dv); err == nil {
		for _, d := range dv.Downloads {
			if (d.State == "downloading" || d.State == "queued") && d.TitleID != 0 {
				active[d.TitleID] = d
			}
		}
	}

	files := make([][]apiFile, len(movies))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for i, t := range movies {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, id int) {
			defer wg.Done()
			defer func() { <-sem }()
			var cp struct {
				Files []apiFile `json:"files"`
			}
			if err := c.JSON(ctx, http.MethodGet, fmt.Sprintf("/api/v1/titles/%d/copies", id), nil, &cp); err == nil {
				files[i] = cp.Files
			}
		}(i, t.ID)
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	snap := &Snapshot{At: time.Now().UTC()}
	for i, t := range movies {
		rt := float64(t.Runtime) * 60
		if t.Runtime == 0 {
			rt = 120 * 60
		}
		label := fmt.Sprintf("%s (%d)", t.Name, t.Year)
		if d, ok := active[t.ID]; ok {
			res, v, a, ch := ParseRelease(d.Name)
			r := newRow(label, File{d.Size, rt, t.Year, res, v, a, ch}, d.Name, true)
			r.ID = t.ID
			snap.Rows = append(snap.Rows, r)
			continue
		}
		var best *apiFile
		for j := range files[i] {
			f := &files[i][j]
			if f.State != "present" || (f.Role != "" && f.Role != "main") {
				continue
			}
			if best == nil || f.Size > best.Size {
				best = f
			}
		}
		if best == nil {
			snap.NoFile = append(snap.NoFile, label)
			continue
		}
		r := newRow(label, fileFromCopy(best, t, rt), best.ReleaseName, false)
		r.ID = t.ID
		snap.Rows = append(snap.Rows, r)
	}
	sort.Slice(snap.Rows, func(a, b int) bool { return snap.Rows[a].Note < snap.Rows[b].Note })
	return snap, nil
}

func fileFromCopy(f *apiFile, t apiTitle, rt float64) File {
	m := f.MediaInfo
	if m == nil {
		m = &apiMedia{}
	}
	res := 480
	switch {
	case m.Width >= 3000 || m.Height >= 1700:
		res = 2160
	case m.Width >= 1700 || m.Height >= 900:
		res = 1080
	case m.Width >= 1100 || m.Height >= 620:
		res = 720
	}
	if m.Seconds > 0 {
		rt = m.Seconds
	}
	ac := strings.ToLower(strings.ReplaceAll(m.ACodec, "-", ""))
	switch ac {
	case "":
		ac = "ac3"
	case "ec3":
		ac = "eac3"
	}
	if strings.Contains(ac, "dtshd") || strings.Contains(ac, "dts_hd") {
		ac = "dtshd"
	}
	vc := strings.ToLower(m.VCodec)
	if vc == "" {
		vc = "h264"
	}
	ch, _ := m.AChans.(string)
	if ch == "" {
		ch = "5.1"
	}
	return File{Size: f.Size, Runtime: rt, Year: t.Year, Res: res, Video: vc, Audio: ac, Chans: ch}
}

func newRow(label string, f File, release string, est bool) Row {
	year := f.Year
	return Row{
		Film: label, Year: year, Note: f.Note(), Res: f.Res, Video: f.Video, Audio: f.Audio, Chans: f.Chans,
		Mbps: round1(f.TotalMbps()), GB: round1(float64(f.Size) / 1e9), Release: release, Estimated: est,
		Limit: f.Limit(),
	}
}

func round1(x float64) float64 { return float64(int(x*10+0.5)) / 10 }

// Cache keeps the last snapshot so a page view does not rescan the library each time.
type Cache struct {
	fetch sync.Mutex // one scan at a time
	mu    sync.RWMutex
	c     *Client
	snap  *Snapshot
	ttl   time.Duration
}

func NewCache(c *Client, ttl time.Duration) *Cache { return &Cache{c: c, ttl: ttl} }

// Peek returns the last snapshot at once, however old, or nil before the first scan.
// A title page waits two seconds at most, so it must never wait for a scan.
func (k *Cache) Peek() *Snapshot {
	k.mu.RLock()
	defer k.mu.RUnlock()
	return k.snap
}

// Get returns a snapshot younger than the cache time, or builds a new one.
func (k *Cache) Get(ctx context.Context) (*Snapshot, error) { return k.refresh(ctx, false) }

// refresh scans the library unless a fresh snapshot exists (and force is off).
func (k *Cache) refresh(ctx context.Context, force bool) (*Snapshot, error) {
	k.fetch.Lock()
	defer k.fetch.Unlock()
	if s := k.Peek(); s != nil && !force && time.Since(s.At) < k.ttl {
		return s, nil
	}
	s, err := Fetch(ctx, k.c)
	if err != nil {
		if old := k.Peek(); old != nil {
			return old, nil // keep showing the last good one
		}
		return nil, err
	}
	k.mu.Lock()
	k.snap = s
	k.mu.Unlock()
	return s, nil
}

// MarshalSnapshot is used by tests and by the page.
func MarshalSnapshot(s *Snapshot) ([]byte, error) { return json.Marshal(s) }

func sortRows(r []Row) { sort.Slice(r, func(a, b int) bool { return r[a].Note < r[b].Note }) }
