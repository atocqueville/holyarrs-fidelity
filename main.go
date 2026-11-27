// Fidelity is a HolyArrs plugin that adds a page scoring every movie file out of 10.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"
)

const (
	pagesPath = "/api/v1/plugin-hooks/pages"
	pageID    = "fidelity"
	pageFile  = "fidelity.html"
	cacheTime = 10 * time.Minute
)

// job is what HolyArrs hands out on the pages hook.
type job struct {
	ID      json.RawMessage `json:"id"`
	Op      string          `json:"op"`
	Payload json.RawMessage `json:"payload"`
}

func main() {
	render := flag.String("render", "", "local preview: write the page to this file and exit (needs HOLYARRS_PLUGIN_TARGET and HOLYARRS_DEV_API_KEY)")
	demo := flag.String("demo", "", "local preview with made-up movies: write the page to this file and exit")
	flag.Parse()
	log.SetFlags(0)

	if *demo != "" {
		page, err := RenderPage(demoSnapshot())
		if err != nil {
			log.Fatal(err)
		}
		if err := os.WriteFile(*demo, page, 0o644); err != nil {
			log.Fatal(err)
		}
		log.Printf("wrote %s with made-up movies", *demo)
		return
	}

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
	serve(ctx, client, NewCache(client, cacheTime))
	log.Print("stopping")
}

// serve declares the page, then answers page requests until stopped.
func serve(ctx context.Context, c *Client, cache *Cache) {
	declared := false
	backoff := time.Second
	for ctx.Err() == nil {
		if !declared {
			pages := []map[string]string{{"id": pageID, "title": "Library scores", "file": pageFile}}
			if err := c.JSON(ctx, "PUT", pagesPath, pages, nil); err != nil {
				log.Printf("declaring the page failed: %v", err)
				sleep(ctx, &backoff)
				continue
			}
			declared = true
			log.Print("page declared")
		}
		code, body, err := c.Raw(ctx, "GET", pagesPath, nil)
		if err != nil {
			if ctx.Err() == nil {
				log.Printf("waiting for a request failed: %v", err)
				declared = false // HolyArrs may have restarted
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
		reply(ctx, c, cache, j)
	}
}

// feedAnswer is what HolyArrs reads back for a page file: a status, a type and the file bytes
// (a Go []byte travels as base64 in JSON, which is what HolyArrs decodes).
type feedAnswer struct {
	Status int    `json:"status"`
	Type   string `json:"type,omitempty"`
	Body   []byte `json:"body,omitempty"`
}

// reply answers one page request. HolyArrs asks with op "file" and {"path": "<file>"}.
func reply(ctx context.Context, c *Client, cache *Cache, j job) {
	log.Printf("page request: op=%q payload=%s", j.Op, truncate(string(j.Payload), 300))
	var want struct {
		Path string `json:"path"`
	}
	_ = json.Unmarshal(j.Payload, &want)
	out := map[string]any{"job": json.RawMessage(j.ID)}
	if j.Op != "file" || want.Path != pageFile {
		out["data"] = feedAnswer{Status: 404}
	} else if snap, err := cache.Get(ctx); err != nil {
		log.Printf("could not read the library: %v", err)
		out["error"] = "could not read the library"
	} else if page, err := RenderPage(snap); err != nil {
		log.Printf("could not build the page: %v", err)
		out["error"] = "could not build the page"
	} else {
		out["data"] = feedAnswer{Status: 200, Type: "text/html; charset=utf-8", Body: page}
	}
	if err := c.JSON(ctx, "POST", pagesPath, out, nil); err != nil {
		log.Printf("answering failed: %v", err)
	}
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
