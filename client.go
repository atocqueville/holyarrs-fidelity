package main

import (
	"bytes"
	"context"
	"encoding/json"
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

// Raw sends a request and returns the status and body. It waits and retries on 429.
func (c *Client) Raw(ctx context.Context, method, path string, body []byte) (int, []byte, error) {
	for try := 0; ; try++ {
		rq, err := c.req(ctx, method, path, body)
		if err != nil {
			return 0, nil, err
		}
		resp, err := c.HTTP.Do(rq)
		if err != nil {
			return 0, nil, err
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
		resp.Body.Close()
		if err != nil {
			return 0, nil, err
		}
		if resp.StatusCode == http.StatusTooManyRequests && try < 5 {
			select {
			case <-ctx.Done():
				return 0, nil, ctx.Err()
			case <-time.After(time.Duration(try+1) * 5 * time.Second):
			}
			continue
		}
		return resp.StatusCode, b, nil
	}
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
