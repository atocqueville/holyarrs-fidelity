package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Row is one movie of the library with its Fidelity score.
type Row struct {
	Film     string  `json:"film"`
	Year     int     `json:"year"`
	Note     float64 `json:"note"`
	Res      int     `json:"res"`
	Video    string  `json:"video"`
	Audio    string  `json:"audio"`
	Chans    string  `json:"chans"`
	Mbps     float64 `json:"mbps"`
	GB       float64 `json:"gb"`
	Release  string  `json:"release"`
	ID       int     `json:"id"`                 // the HolyArrs title id, 0 for a made-up movie
	Limit    Limit   `json:"limit"`              // what holds the score back
	Episodes int     `json:"episodes"`           // for a show or a season, how many episode files the score averages; 0 otherwise
	Children []Row   `json:"children,omitempty"` // a show's seasons (the episodes are read by the page, when a season opens)
	Size     int64   `json:"size,omitempty"`     // a movie's or an episode's file size in bytes, with Secs what the page scores it from
	Secs     float64 `json:"secs,omitempty"`     // and its running time in seconds
	Points   int     `json:"points,omitempty"`   // for a show or a season, the sum of its episodes' scores out of 100 (each one rounded)
	FPS      float64 `json:"fps,omitempty"`      // a movie's images a second, with Size and Secs what the page scores it from
	Depth    int     `json:"depth,omitempty"`    // and its bits a colour
	Season   int     `json:"season"`             // for a season or an episode, its number (0 for the specials)
	Runtime  int     `json:"runtime,omitempty"`  // for a show, the minutes an episode runs when the episode itself does not say
}

// Snapshot is the whole scored library at one moment.
type Snapshot struct {
	At     time.Time `json:"at"`
	Rows   []Row     `json:"rows"`    // movies, lowest score first
	Shows  []Row     `json:"shows"`   // TV shows, one row each, lowest score first
	NoFile []string  `json:"no_file"` // movies in the library with no file yet
	// Partial says some titles could not be read in this scan, so their files are missing from it.
	Partial bool `json:"partial,omitempty"`
}

type apiTitle struct {
	ID      int    `json:"id"`
	Name    string `json:"name"`
	Year    int    `json:"year"`
	Kind    string `json:"kind"`
	Runtime int    `json:"runtime_minutes"`
	// Slots carry a movie's file in the list itself, with its media info: one request tells all movies.
	Slots []apiSlot `json:"slots"`
}

type apiMedia struct {
	Width   int     `json:"width"`
	Height  int     `json:"height"`
	ACodec  string  `json:"audio_codec"`
	VCodec  string  `json:"video_codec"`
	AChans  any     `json:"audio_channels"`
	Seconds float64 `json:"runtime_seconds"`
	FPS     any     `json:"frame_rate"` // images a second; a number, or missing
	Depth   any     `json:"bit_depth"`  // 8, 10 or 12: from 10 up the codec counts for 10% more
}

// asFloat reads a number the API may send as a number or as text, 0 when it is neither.
func asFloat(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case string:
		f, _ := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f
	}
	return 0
}

type apiFile struct {
	State       string    `json:"State"`
	Role        string    `json:"Role"`
	Size        int64     `json:"Size"`
	ReleaseName string    `json:"ReleaseName"`
	MediaInfo   *apiMedia `json:"MediaInfo"`
}

// analysed says HolyArrs has read the file: it knows its size in pixels or its video codec. A file it has not
// read yet (media info missing, null or empty) would be scored as a 480p file, so it is left out until it is read.
func (f *apiFile) analysed() bool {
	m := f.MediaInfo
	return m != nil && (m.Width > 0 || m.Height > 0 || m.VCodec != "")
}

// apiSlot is one version of an episode. Episodes that share one file (S01E01E02) share its file_id.
type apiSlot struct {
	FileID *int64   `json:"file_id"`
	File   *apiFile `json:"file"`
}

// apiEpisode is one episode of a show, with the files of its versions (?files=1).
type apiEpisode struct {
	Season  int       `json:"season"`
	Episode int       `json:"episode"`
	Name    string    `json:"name"`
	Runtime *int      `json:"runtime"`
	Slots   []apiSlot `json:"slots"`
}

// Progress says how far a scan is, for the loader page: Phase "list" while the titles are read (Done of them so
// far, the total is not known), "details" while the files of each show are read (Done of Total).
type Progress struct {
	Phase       string
	Done, Total int
}

// Fetch reads the library through the HolyArrs API and scores every movie.
func Fetch(ctx context.Context, c *Client) (*Snapshot, error) { return fetchWith(ctx, c, nil) }

// fetchWith is Fetch that tells report how far it is, now and then.
func fetchWith(ctx context.Context, c *Client, report func(Progress)) (*Snapshot, error) {
	if report == nil {
		report = func(Progress) {}
	}
	report(Progress{Phase: "list"})
	var read atomic.Int32
	// Movies and shows are asked for apart (kind=): the full list also builds every artist of a music library
	// and every season, which the scan never reads, and a failure of one list does not lose the other. Each
	// answer is sorted again by kind here, so a HolyArrs that ignores kind gives the same result.
	list := func(kind string) ([]apiTitle, error) {
		var out []apiTitle
		skipped, err := c.Titles(ctx, "/api/v1/titles?kind="+kind, func(t apiTitle) {
			if n := read.Add(1); n%250 == 0 {
				report(Progress{Phase: "list", Done: int(n)})
			}
			if t.Kind == kind {
				out = append(out, t)
			}
		})
		if skipped > 0 {
			log.Printf("scan: %d %s titles skipped: a field of theirs is not what the plugin reads", skipped, kind)
		}
		if err != nil {
			return nil, fmt.Errorf("%s titles: %w", kind, err)
		}
		return out, nil
	}
	var movies, shows []apiTitle
	var movieErr, showErr error
	var lists sync.WaitGroup
	lists.Add(2)
	go func() { defer lists.Done(); movies, movieErr = list("movie") }()
	go func() { defer lists.Done(); shows, showErr = list("show") }()
	lists.Wait()
	if movieErr != nil && showErr != nil {
		return nil, movieErr
	}
	listFailed := 0
	for _, err := range []error{movieErr, showErr} {
		if err != nil {
			log.Printf("scan: %v", err)
			listFailed++
		}
	}

	var failed, finished atomic.Int32
	var firstErr atomic.Value
	var slowest atomic.Int64
	total := 0 // the requests to come: one a show, and one a movie when the list does not hold the files
	note := func(start time.Time, err error) {
		if n := finished.Add(1); n%10 == 0 || int(n) == total {
			report(Progress{Phase: "details", Done: int(n), Total: total})
		}
		if d := int64(time.Since(start)); d > slowest.Load() {
			slowest.Store(d)
		}
		if err != nil && failed.Add(1) == 1 {
			firstErr.Store(err.Error())
		}
	}
	files := make([][]apiFile, len(movies))
	episodes := make([][]apiEpisode, len(shows))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	run := func(fn func()) {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			fn()
		}()
	}
	// The list already holds each movie's files when its slots carry them with their media info; then the
	// scan asks nothing more for movies. A HolyArrs that leaves them out gets one request a movie, as before.
	fromList := false
	for _, t := range movies {
		for _, sl := range t.Slots {
			if sl.File != nil && sl.File.MediaInfo != nil {
				fromList = true
			}
		}
	}
	total = len(shows)
	if !fromList {
		total += len(movies)
	}
	report(Progress{Phase: "details", Total: total})
	for i, t := range movies {
		i, id := i, t.ID
		if fromList {
			for _, sl := range t.Slots {
				if sl.File != nil {
					files[i] = append(files[i], *sl.File)
				}
			}
			continue
		}
		run(func() {
			var cp struct {
				Files []apiFile `json:"files"`
			}
			if err := c.pace.wait(ctx); err != nil {
				return // the plugin is stopping: the scan is dropped below
			}
			start := time.Now()
			err := c.JSON(ctx, http.MethodGet, fmt.Sprintf("/api/v1/titles/%d/copies", id), nil, &cp)
			note(start, err)
			if err == nil {
				files[i] = cp.Files
			}
		})
	}
	for i, t := range shows {
		i, id := i, t.ID
		run(func() {
			var ep struct {
				Episodes []apiEpisode `json:"episodes"`
			}
			if err := c.pace.wait(ctx); err != nil {
				return // the plugin is stopping: the scan is dropped below
			}
			start := time.Now()
			err := c.JSON(ctx, http.MethodGet, fmt.Sprintf("/api/v1/titles/%d/episodes?files=1", id), nil, &ep)
			note(start, err)
			if err == nil {
				episodes[i] = ep.Episodes
			}
		})
	}
	wg.Wait()
	if n := failed.Load(); n > 0 {
		// Those titles are scored as if they had no file, so the page looks incomplete rather than failing.
		log.Printf("scan: %d of %d title requests failed, the first with: %v", n, len(movies)+len(shows), firstErr.Load())
	}
	if d := time.Duration(slowest.Load()); d > 5*time.Second {
		log.Printf("scan: the slowest title request took %s", d.Round(time.Millisecond))
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	snap := &Snapshot{At: time.Now().UTC(), Partial: failed.Load() > 0 || listFailed > 0}
	for i, t := range movies {
		rt := float64(t.Runtime) * 60
		if t.Runtime == 0 {
			rt = 120 * 60
		}
		label := fmt.Sprintf("%s (%d)", t.Name, t.Year)
		var best *apiFile
		unread := false
		for j := range files[i] {
			f := &files[i][j]
			if f.State != "present" || (f.Role != "" && f.Role != "main") {
				continue
			}
			if !f.analysed() {
				unread = true
				continue
			}
			if best == nil || f.Size > best.Size {
				best = f
			}
		}
		if best == nil {
			// A download is never scored: a movie with no file read yet stays off the page.
			if !unread {
				snap.NoFile = append(snap.NoFile, label)
			}
			continue
		}
		r := newRow(label, fileFromCopy(best, t, rt), best.ReleaseName)
		r.ID = t.ID
		snap.Rows = append(snap.Rows, r)
	}
	for i, t := range shows {
		if r, ok := showRow(t, episodes[i]); ok {
			snap.Shows = append(snap.Shows, r)
		}
	}
	sortRows(snap.Rows)
	sortRows(snap.Shows)
	return snap, nil
}

// episodeRows scores the episodes that have a file, in the order they come. The page does the same
// in JavaScript when a season opens (score.js), and a test keeps the two the same.
//
// A file that holds several episodes (S01E01E02) is one file_id on each of them. Each episode gets its
// share: the size divided by the number of episodes, and the running time of one episode, so the
// bitrate and the score are those of a normal single episode and the file's size counts once.
func episodeRows(t apiTitle, eps []apiEpisode) []Row {
	type pick struct {
		ep   apiEpisode
		f    *apiFile
		file int64
	}
	var picks []pick
	share := map[int64]int{}
	for _, e := range eps {
		var best *apiFile
		var id int64
		for _, sl := range e.Slots {
			f := sl.File
			if f == nil || f.State != "present" || (f.Role != "" && f.Role != "main") || !f.analysed() {
				continue
			}
			if best == nil || f.Size > best.Size {
				best, id = f, 0
				if sl.FileID != nil {
					id = *sl.FileID
				}
			}
		}
		if best == nil {
			continue
		}
		picks = append(picks, pick{e, best, id})
		if id != 0 {
			share[id]++
		}
	}
	rows := make([]Row, 0, len(picks))
	for _, p := range picks {
		rt := float64(t.Runtime) * 60
		if p.ep.Runtime != nil && *p.ep.Runtime > 0 {
			rt = float64(*p.ep.Runtime) * 60
		}
		if rt == 0 {
			rt = 45 * 60
		}
		file := fileFromCopy(p.f, t, rt)
		if n := share[p.file]; p.file != 0 && n > 1 {
			file.Size = int64(math.Round(float64(file.Size) / float64(n)))
			if p.f.MediaInfo != nil && p.f.MediaInfo.Seconds > 0 {
				file.Runtime /= float64(n) // the running time of the whole file, cut between its episodes
			}
		}
		label := fmt.Sprintf("S%02dE%02d", p.ep.Season, p.ep.Episode)
		if p.ep.Name != "" {
			label += " · " + p.ep.Name
		}
		r := newRow(label, file, p.f.ReleaseName)
		r.Year, r.Season = 0, p.ep.Season
		rows = append(rows, r)
	}
	return rows
}

// showRow scores a show: one row for the show and one for each season under it. Each carries the
// average of the scores of the episodes below it, so a show's score is the average of all its
// episodes, not of its seasons. The resolution and the codecs are the ones most of those episodes
// have, the size is their sum, and what holds the score back is what holds back the most of them.
// The episodes themselves are not kept: the page reads them when a season opens. An episode with no
// file is left out, and a show with no file at all gets no row.
func showRow(t apiTitle, eps []apiEpisode) (Row, bool) {
	all := episodeRows(t, eps)
	if len(all) == 0 {
		return Row{}, false
	}
	bySeason := map[int][]Row{}
	var seasons []int
	for _, r := range all {
		if _, ok := bySeason[r.Season]; !ok {
			seasons = append(seasons, r.Season)
		}
		bySeason[r.Season] = append(bySeason[r.Season], r)
	}
	sort.SliceStable(seasons, func(a, b int) bool { // specials (season 0) come last
		x, y := seasons[a], seasons[b]
		if (x == 0) != (y == 0) {
			return y == 0
		}
		return x < y
	})
	show := aggregate(fmt.Sprintf("%s (%d)", t.Name, t.Year), all)
	show.Year, show.ID, show.Runtime = t.Year, t.ID, t.Runtime
	for _, n := range seasons {
		label := fmt.Sprintf("Season %d", n)
		if n == 0 {
			label = "Specials"
		}
		sr := aggregate(label, bySeason[n])
		sr.Season = n
		show.Children = append(show.Children, sr)
	}
	return show, true
}

// aggregate makes one row of several episode rows: the average score, the most common resolution and
// codecs, the sum of the sizes and the one thing that holds back the most of them.
func aggregate(label string, eps []Row) Row {
	var note, mbps, gb float64
	var points int
	for _, e := range eps {
		points += score100(e.Note)
		note += e.Note
		mbps += e.Mbps
		gb += e.GB
	}
	n := float64(len(eps))
	lim := mostCommon(eps, func(e Row) string { return e.Limit.Short })
	r := Row{
		Film: label, Note: round2(note / n),
		Res:   atoi(mostCommon(eps, func(e Row) string { return strconv.Itoa(e.Res) })),
		Video: mostCommon(eps, func(e Row) string { return e.Video }),
		Audio: mostCommon(eps, func(e Row) string { return e.Audio }),
		Chans: mostCommon(eps, func(e Row) string { return e.Chans }),
		Mbps:  round1(mbps / n), GB: round1(gb), Episodes: len(eps), Points: points,
	}
	k := 0
	for _, e := range eps {
		if e.Limit.Short == lim {
			k++
			if r.Limit.Head == "" {
				r.Limit = e.Limit
			}
		}
	}
	if k < len(eps) && lim != "" {
		r.Limit.Detail = fmt.Sprintf("%d of %d episodes. %s", k, len(eps), r.Limit.Detail)
	}
	return r
}

// mostCommon returns the value of key that most rows have, the first one met on a tie.
func mostCommon(rows []Row, key func(Row) string) string {
	count := map[string]int{}
	best := ""
	for _, r := range rows {
		v := key(r)
		count[v]++
		if count[v] > count[best] {
			best = v
		}
	}
	return best
}

func round2(x float64) float64 { return float64(int(x*100+0.5)) / 100 }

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
	return File{Size: f.Size, Runtime: rt, Year: t.Year, Res: res, Video: vc, Audio: ac, Chans: ch, FPS: math.Max(asFloat(m.FPS), 0), Depth: int(math.Max(asFloat(m.Depth), 0))}
}

func newRow(label string, f File, release string) Row {
	year := f.Year
	return Row{
		Film: label, Year: year, Note: f.Note(), Res: f.Res, Video: f.Video, Audio: f.Audio, Chans: f.Chans,
		Mbps: round1(f.TotalMbps()), GB: round1(float64(f.Size) / 1e9), Release: release,
		Limit: f.Limit(), Size: f.Size, Secs: f.Runtime, FPS: f.FPS, Depth: f.Depth,
	}
}

func round1(x float64) float64 { return float64(int(x*10+0.5)) / 10 }

// Cache keeps the last snapshot so a page view does not rescan the library each time.
type Cache struct {
	fetch     sync.Mutex // one scan at a time
	mu        sync.RWMutex
	c         *Client
	snap      *Snapshot
	ttl       time.Duration
	took      time.Duration   // how long the last scan took
	onScan    func(*Snapshot) // told of every new scan, whoever asked for it
	scanning  bool            // a scan is running
	scanStart time.Time       // since when
	progress  Progress        // how far it is
	retry     bool            // the last scan did not give a whole picture: the next one should come soon
	lastEnd   time.Time       // when the last scan ended, and with which error: a caller that queued before reuses it
	lastErr   error
	next      time.Time     // when the next scan nobody asked for is due, zero when none is planned
	stale     bool          // a person asked for a new scan: no snapshot is young enough until one is made
	scanned   chan struct{} // told, without waiting, each time a scan ends
}

func (k *Cache) setRetry(v bool) {
	k.mu.Lock()
	k.retry = v
	k.mu.Unlock()
}

// NeedsRetry says the last scan did not give a whole picture, so the next one should not wait long.
func (k *Cache) NeedsRetry() bool {
	k.mu.RLock()
	defer k.mu.RUnlock()
	return k.retry
}

// OnScan sets what runs after each scan: the Home card follows a scan started from the page too.
func (k *Cache) OnScan(f func(*Snapshot)) {
	k.mu.Lock()
	k.onScan = f
	k.mu.Unlock()
}

func NewCache(c *Client, ttl time.Duration) *Cache {
	return &Cache{c: c, ttl: ttl, scanned: make(chan struct{}, 1)}
}

// Scanned says, on each receive, that a scan has ended (whoever started it) since the last one was received.
func (k *Cache) Scanned() <-chan struct{} { return k.scanned }

// SetNext notes when the next scan nobody asked for is due; the page tells it.
func (k *Cache) SetNext(t time.Time) {
	k.mu.Lock()
	k.next = t
	k.mu.Unlock()
}

// NextScan is when the next scan nobody asked for is due, zero when none is planned.
func (k *Cache) NextScan() time.Time {
	k.mu.RLock()
	defer k.mu.RUnlock()
	return k.next
}

// LastScan is when the last scan ended, zero before the first.
func (k *Cache) LastScan() time.Time {
	k.mu.RLock()
	defer k.mu.RUnlock()
	return k.lastEnd
}

// Rescan asks for a new scan whatever the age of the last one, and starts it. The request is noted before it
// returns, so a page view that follows cannot be answered with the old snapshot.
func (k *Cache) Rescan(ctx context.Context) {
	k.mu.Lock()
	k.stale = true
	k.mu.Unlock()
	go k.refresh(ctx, false, pageAge)
}

// Peek returns the last snapshot at once, however old, or nil before the first scan.
// A title page waits two seconds at most, so it must never wait for a scan.
func (k *Cache) Peek() *Snapshot {
	k.mu.RLock()
	defer k.mu.RUnlock()
	return k.snap
}

// Get returns a snapshot younger than the cache time, or builds a new one.
func (k *Cache) Get(ctx context.Context) (*Snapshot, error) { return k.refresh(ctx, false, k.ttl) }

// pageAge is the youngest a snapshot must be for a page view to take it as it is, whatever the size of the library.
const pageAge = 15 * time.Minute

// Page is for a person who opens or reloads the page: a snapshot younger than 15 minutes is shown as it is,
// an older one is scanned again.
func (k *Cache) Page(ctx context.Context) (*Snapshot, error) {
	if s := k.held(); s != nil {
		return s, nil
	}
	return k.refresh(ctx, false, pageAge)
}

// held is the snapshot a page view takes however old it is: the last scan failed or missed titles, and the next
// try is running or not due yet. Without it, a title that keeps failing would have each view scan again, and a
// library that takes longer than quickWait would never leave the loader.
func (k *Cache) held() *Snapshot {
	k.mu.RLock()
	defer k.mu.RUnlock()
	if !k.retry || k.stale || (!k.scanning && time.Since(k.lastEnd) >= retryTime) {
		return nil
	}
	return k.snap
}

// errScanning says the library is still being read and there are no scores to show yet (or none worth showing).
var errScanning = errors.New("the library is still being scanned")

// PageWithin is Page for a request HolyArrs gives up on: it waits 10 seconds for the plugin's answer and then
// drops the request, so a late answer is refused with a 404. A scan that is not done after quick is left to
// finish, and the page is told so with errScanning: it shows a loader that asks again, however long the scan lasts.
func (k *Cache) PageWithin(ctx context.Context, quick time.Duration) (*Snapshot, error) {
	type result struct {
		s   *Snapshot
		err error
	}
	done := make(chan result, 1)
	go func() {
		s, err := k.Page(ctx)
		done <- result{s, err}
	}()
	select {
	case r := <-done:
		return r.s, r.err
	case <-time.After(quick):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return nil, errScanning
}

// ScanProgress says how far the running scan is and for how long it has run; ok is false when none runs.
func (k *Cache) ScanProgress() (p Progress, elapsed time.Duration, ok bool) {
	k.mu.RLock()
	defer k.mu.RUnlock()
	if !k.scanning {
		return Progress{}, 0, false
	}
	return k.progress, time.Since(k.scanStart), true
}

// refresh scans the library unless a snapshot younger than maxAge exists (and force is off).
func (k *Cache) refresh(ctx context.Context, force bool, maxAge time.Duration) (*Snapshot, error) {
	queued := time.Now()
	k.fetch.Lock()
	defer k.fetch.Unlock()
	if w := time.Since(queued); w > 2*time.Second {
		log.Printf("a scan waited %s for the scan already running", w.Round(time.Millisecond))
	}
	k.mu.RLock()
	stale := k.stale
	k.mu.RUnlock()
	if s := k.Peek(); s != nil && !force && !stale && time.Since(s.At) < maxAge {
		return s, nil
	}
	// A scan that ended while this caller waited is the answer: scanning again would only repeat it, and a failing
	// scan would be repeated once for each caller in the queue.
	k.mu.RLock()
	end, endErr := k.lastEnd, k.lastErr
	k.mu.RUnlock()
	if !force && !stale && end.After(queued) {
		if s := k.Peek(); s != nil {
			return s, nil
		}
		return nil, endErr
	}
	start := time.Now()
	k.mu.Lock()
	if k.stale {
		k.retry = false // a scan a person asked for is waited for, not covered by the old scores
	}
	k.scanning, k.scanStart, k.progress, k.stale = true, start, Progress{Phase: "list"}, false
	k.mu.Unlock()
	s, err := fetchWith(ctx, k.c, func(p Progress) {
		k.mu.Lock()
		k.progress = p
		k.mu.Unlock()
	})
	k.mu.Lock()
	k.scanning = false
	k.lastEnd, k.lastErr = time.Now(), err
	k.mu.Unlock()
	select {
	case k.scanned <- struct{}{}:
	default:
	}
	if err != nil {
		log.Printf("scan failed after %s: %v", time.Since(start).Round(time.Millisecond), err)
		if old := k.Peek(); old != nil {
			k.setRetry(true)
			return old, nil // keep showing the last good one
		}
		return nil, err
	}
	if s.Partial {
		// A scan that missed titles never replaces a whole one: the figures would drop for nothing.
		if old := k.Peek(); old != nil && !old.Partial {
			log.Printf("scan incomplete: keeping the scores from %s", old.At.Format(time.RFC3339))
			k.setRetry(true)
			return old, nil
		}
	}
	k.mu.Lock()
	k.snap = s
	k.retry = s.Partial
	k.took = time.Since(start)
	notify := k.onScan
	k.mu.Unlock()
	if notify != nil && !s.Partial {
		go notify(s)
	}
	if k.took > 5*time.Second {
		log.Printf("scan took %s (%d movies, %d shows)", k.took.Round(time.Millisecond), len(s.Rows), len(s.Shows))
	}
	return s, nil
}

// MarshalSnapshot is used by tests and by the page.
func MarshalSnapshot(s *Snapshot) ([]byte, error) { return json.Marshal(s) }

func sortRows(r []Row) { sort.Slice(r, func(a, b int) bool { return r[a].Note < r[b].Note }) }
