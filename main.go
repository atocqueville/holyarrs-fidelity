// Fidelity is a HolyArrs plugin that adds a page, a Home widget and a card on each movie page, scoring every movie file out of 100.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

const (
	pagesPath    = "/api/v1/plugin-hooks/pages"
	sectionsPath = "/api/v1/plugin-hooks/sections"
	widgetPath   = "/api/v1/plugin-hooks/home-widget"
	pageID       = "fidelity"
	pageFile     = "fidelity.html"
	cacheTime    = 10 * time.Minute
	keepTime     = 6 * time.Hour   // between two scans nobody asked for
	retryTime    = 2 * time.Minute // after a scan that failed or missed titles
)

// job is what HolyArrs hands out on the pages hook.
type job struct {
	ID      json.RawMessage `json:"id"`
	Op      string          `json:"op"`
	Payload json.RawMessage `json:"payload"`
}

func main() {
	render := flag.String("render", "", "local preview: write the page to this file and exit (needs HOLYARRS_PLUGIN_TARGET and HOLYARRS_DEV_API_KEY)")
	flag.Parse()
	log.SetFlags(0)

	target := os.Getenv("HOLYARRS_PLUGIN_TARGET")
	client := NewClient(target, os.Getenv("HOLYARRS_PLUGIN_TOKEN"), os.Getenv("HOLYARRS_DEV_API_KEY"))
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()

	if *render != "" {
		if target == "" {
			log.Fatal("set HOLYARRS_PLUGIN_TARGET (for example https://your-holyarrs-address)")
		}
		snap, err := Fetch(ctx, client)
		if err != nil {
			log.Fatalf("scan failed: %v", err)
		}
		page, err := RenderPage(snap)
		if err != nil {
			log.Fatalf("render failed: %v", err)
		}
		if err := os.WriteFile(*render, page, 0o644); err != nil {
			log.Fatal(err)
		}
		log.Printf("wrote %s (%d movies scored, %d without a file)", *render, len(snap.Rows), len(snap.NoFile))
		return
	}

	data := os.Getenv("HOLYARRS_PLUGIN_DATA")
	log.Printf("started, data in %s", data)
	if target == "" {
		log.Print("HOLYARRS_PLUGIN_TARGET is not set: nothing to serve (HolyArrs sets it when it runs the plugin)")
		<-ctx.Done()
		log.Print("stopping")
		return
	}
	cache := NewCache(client, cacheTime)
	opts := LoadOptions()
	log.Printf("cards: Home %v, movie page %v", opts.Home, opts.MoviePage)
	go keepWidget(ctx, client, cache, opts)
	go serveSections(ctx, client, cache, opts)
	serve(ctx, client, cache)
	log.Print("stopping")
}

// serve declares the page, then answers page requests until stopped.
func serve(ctx context.Context, c *Client, cache *Cache) {
	declare := func(ctx context.Context) error {
		// sidebar only suggests the place: the owner still turns "In the sidebar" on, and may move it. Last in the
		// Library section is right under Statistics, whatever the number of kinds before it.
		pages := []map[string]any{{"id": pageID, "title": "Fidelity", "file": pageFile, "sidebar": map[string]any{"section": "library"}}}
		if err := c.JSON(ctx, "PUT", pagesPath, pages, nil); err != nil {
			return err
		}
		log.Print("page declared")
		return nil
	}
	pollHook(ctx, c, pagesPath, declare, func(ctx context.Context, j job) map[string]any { return reply(ctx, cache, j) })
}

// serveSections answers title pages: the card with a movie's score and what holds it back.
// HolyArrs waits two seconds for the answer, so this reads the last scan and never starts one.
func serveSections(ctx context.Context, c *Client, cache *Cache, opts Options) {
	pollHook(ctx, c, sectionsPath, nil, func(ctx context.Context, j job) map[string]any {
		out := map[string]any{"job": json.RawMessage(j.ID)}
		var want struct {
			TitleID int `json:"title_id"`
		}
		_ = json.Unmarshal(j.Payload, &want)
		if !opts.MoviePage {
			out["error"] = "the movie page card is turned off in the plugin settings"
			return out
		}
		snap := cache.Peek()
		if snap == nil {
			out["error"] = "the library is not scored yet"
			return out
		}
		row, ok := snap.FindRow(want.TitleID)
		if !ok {
			out["error"] = "no movie file to score"
			return out
		}
		out["data"] = SectionCard(row)
		return out
	})
}

// keepWidget scans the library now and then so the cards have something to show, and puts every scan on
// Home, a scan started from the page included. Nothing runs in the background when no card is turned on:
// the page scans when it is opened.
func keepWidget(ctx context.Context, c *Client, cache *Cache, opts Options) {
	if !opts.Home && !opts.MoviePage {
		return
	}
	if opts.Home {
		cache.OnScan(func(snap *Snapshot) {
			if err := c.JSON(ctx, "PUT", widgetPath, WidgetCard(snap), nil); err != nil && ctx.Err() == nil {
				log.Printf("updating the Home widget failed: %v", err)
			}
		})
	}
	for ctx.Err() == nil {
		wait := keepTime
		if _, err := cache.refresh(ctx, true, cacheTime); err != nil {
			if ctx.Err() == nil {
				log.Printf("could not read the library: %v", err)
			}
			wait = retryTime
		} else if cache.NeedsRetry() {
			wait = retryTime
		}
		// The wait counts from the end of the last scan, whoever started it: a scan from the page or from the
		// refresh button starts the six hours again.
		select {
		case <-cache.Scanned():
		default:
		}
		deadline := cache.LastScan().Add(wait)
		cache.SetNext(deadline)
		for ctx.Err() == nil && time.Now().Before(deadline) {
			select {
			case <-ctx.Done():
			case <-time.After(time.Until(deadline)):
			case <-cache.Scanned():
				wait = keepTime
				if cache.NeedsRetry() {
					wait = retryTime
				}
				deadline = cache.LastScan().Add(wait)
				cache.SetNext(deadline)
			}
		}
	}
}

// pollHook asks HolyArrs for work on one hook until stopped and posts each answer. declare, when
// not nil, runs first and again after any failure (HolyArrs may have restarted).
func pollHook(ctx context.Context, c *Client, path string, declare func(context.Context) error, handle func(context.Context, job) map[string]any) {
	declared := declare == nil
	backoff := time.Second
	for ctx.Err() == nil {
		if !declared {
			if err := declare(ctx); err != nil {
				log.Printf("declaring failed: %v", err)
				sleep(ctx, &backoff)
				continue
			}
			declared = true
		}
		code, body, err := c.Raw(ctx, "GET", path, nil)
		if err != nil {
			if ctx.Err() == nil {
				log.Printf("waiting for a request failed: %v", err)
				declared = declare == nil
				sleep(ctx, &backoff)
			}
			continue
		}
		backoff = time.Second
		if code == 204 {
			continue
		}
		if code != 200 {
			log.Printf("unexpected answer %d", code)
			sleep(ctx, &backoff)
			continue
		}
		var j job
		if err := json.Unmarshal(body, &j); err != nil {
			log.Printf("unreadable job: %v", err)
			continue
		}
		if err := c.JSON(ctx, "POST", path, handle(ctx, j), nil); err != nil {
			log.Printf("answering failed: %v", err)
		}
	}
}

// A page request waits quickWait for a scan; a scan still running after that gets the loader page, which asks
// again. HolyArrs gives up on the plugin after 10 seconds.
const quickWait = 400 * time.Millisecond

// rescanPrefix starts the name of the file the refresh button loads (rescan-<time>.js, a new name each time so
// that no cache answers for it).
const rescanPrefix = "rescan-"

// feedAnswer is what HolyArrs reads back for a page file: a status, a type and the file bytes
// (a Go []byte travels as base64 in JSON, which is what HolyArrs decodes).
type feedAnswer struct {
	Status int    `json:"status"`
	Type   string `json:"type,omitempty"`
	Body   []byte `json:"body,omitempty"`
}

// reply answers one page request. HolyArrs asks with op "file" and {"path": "<file>"}.
func reply(ctx context.Context, cache *Cache, j job) map[string]any {
	begin := time.Now()
	log.Printf("page request: op=%q payload=%s", j.Op, truncate(string(j.Payload), 300))
	defer func() { log.Printf("page request answered in %s", time.Since(begin).Round(time.Millisecond)) }()
	var want struct {
		Path string `json:"path"`
	}
	_ = json.Unmarshal(j.Payload, &want)
	out := map[string]any{"job": json.RawMessage(j.ID)}
	if j.Op == "file" && strings.HasPrefix(want.Path, rescanPrefix) && strings.HasSuffix(want.Path, ".js") {
		// The refresh button loads this "script": it is how the page tells the plugin to scan again now. The
		// answer is empty and at once, the scan goes on by itself and the page then asks for itself again.
		log.Printf("a rescan was asked from the page")
		cache.Rescan(ctx)
		out["data"] = feedAnswer{Status: 200, Type: "text/javascript; charset=utf-8", Body: []byte("")}
	} else if j.Op != "file" || want.Path != pageFile {
		out["data"] = feedAnswer{Status: 404}
	} else if snap, err := cache.PageWithin(ctx, quickWait); errors.Is(err, errScanning) {
		prog, elapsed, running := cache.ScanProgress()
		out["data"] = feedAnswer{Status: 200, Type: "text/html; charset=utf-8", Body: loaderPage(prog, elapsed, running)}
	} else if err != nil {
		log.Printf("could not read the library for the page: %v", err)
		out["error"] = "could not read the library"
	} else if page, err := RenderPageNext(snap, cache.NextScan()); err != nil {
		log.Printf("could not build the page: %v", err)
		out["error"] = "could not build the page"
	} else {
		out["data"] = feedAnswer{Status: 200, Type: "text/html; charset=utf-8", Body: page}
	}
	return out
}

func sleep(ctx context.Context, d *time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(*d):
	}
	if *d < time.Minute {
		*d *= 2
	}
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}
