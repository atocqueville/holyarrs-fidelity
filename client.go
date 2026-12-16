package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Client talks to HolyArrs at HOLYARRS_PLUGIN_TARGET.
type Client struct {
	Target string // like http://127.0.0.1:8080
	Token  string // HOLYARRS_PLUGIN_TOKEN, sent as a Bearer token
	DevKey string // optional: a HolyArrs API key, only for local previews with -render
	HTTP   *http.Client
}

func NewClient(target, token, devKey string) *Client {
	return &Client{
		Target: strings.TrimRight(target, "/"),
		Token:  token,
		DevKey: devKey,
		HTTP:   &http.Client{Timeout: 120 * time.Second},
	}
}

func (c *Client) req(ctx context.Context, method, path string, body []byte) (*http.Request, error) {
	var r io.Reader
	if body != nil {
		r = bytes.NewReader(body)
	}
	rq, err := http.NewRequestWithContext(ctx, method, c.Target+path, r)
	if err != nil {
		return nil, err
	}
	if c.DevKey != "" {
		rq.Header.Set("X-Api-Key", c.DevKey)
	} else if c.Token != "" {
		rq.Header.Set("Authorization", "Bearer "+c.Token)
	}
	if body != nil {
		rq.Header.Set("Content-Type", "application/json")
	}
	return rq, nil
}

// do sends a request and returns the answer with its body still to read. It waits and retries on 429.
func (c *Client) do(ctx context.Context, method, path string, body []byte) (*http.Response, error) {
	for try := 0; ; try++ {
		rq, err := c.req(ctx, method, path, body)
		if err != nil {
			return nil, err
		}
		resp, err := c.HTTP.Do(rq)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode == http.StatusTooManyRequests && try < 5 {
			resp.Body.Close()
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Duration(try+1) * 5 * time.Second):
			}
			continue
		}
		return resp, nil
	}
}

// Raw sends a request and returns the status and body (at most 64 MB of it).
func (c *Client) Raw(ctx context.Context, method, path string, body []byte) (int, []byte, error) {
	resp, err := c.do(ctx, method, path, body)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return 0, nil, err
	}
	return resp.StatusCode, b, nil
}

// Titles reads a list answer ({"titles": [...]}) one title at a time, as it arrives, and hands each to each.
// Nothing holds the whole answer, so a library of any size can be read: only what the caller keeps takes room.
// A title whose fields do not fit what the plugin reads is skipped, and counted, rather than failing the list.
func (c *Client) Titles(ctx context.Context, path string, each func(apiTitle)) (skipped int, err error) {
	resp, err := c.do(ctx, http.MethodGet, path, nil)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return 0, fmt.Errorf("GET %s: HTTP %d", path, resp.StatusCode)
	}
	dec := json.NewDecoder(resp.Body)
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return 0, fmt.Errorf("GET %s: not a list answer", path)
	}
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return skipped, err
		}
		if key != "titles" {
			var skip json.RawMessage
			if err := dec.Decode(&skip); err != nil {
				return skipped, err
			}
			continue
		}
		if tok, err := dec.Token(); err != nil || tok != json.Delim('[') {
			return skipped, fmt.Errorf("GET %s: titles is not a list", path)
		}
		for dec.More() {
			var t apiTitle
			if err := dec.Decode(&t); err != nil {
				var bad *json.UnmarshalTypeError
				if errors.As(err, &bad) {
					skipped++
					continue
				}
				return skipped, err
			}
			each(t)
		}
		if _, err := dec.Token(); err != nil { // the closing ]
			return skipped, err
		}
	}
	return skipped, nil
}

// JSON sends v as JSON (when not nil) and decodes a JSON answer into out (when not nil).
func (c *Client) JSON(ctx context.Context, method, path string, v, out any) error {
	var body []byte
	if v != nil {
		var err error
		if body, err = json.Marshal(v); err != nil {
			return err
		}
	}
	code, b, err := c.Raw(ctx, method, path, body)
	if err != nil {
		return err
	}
	if code < 200 || code > 299 {
		return fmt.Errorf("%s %s: HTTP %d", method, path, code)
	}
	if out != nil && len(b) > 0 {
		return json.Unmarshal(b, out)
	}
	return nil
}
