// Package remote talks to the Mysterion Worker: vote tallies, votes and the pending queue.
package remote

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"mysterion/internal/library"
)

// DefaultAPI is set at release build time with -ldflags "-X mysterion/internal/remote.DefaultAPI=https://...".
var DefaultAPI = ""

// Outcome failures callers map to exit codes.
var (
	ErrNoAPI       = errors.New("no Mysterion API configured: set MYSTERION_API (for example http://localhost:8787)")
	ErrUnreachable = errors.New("mysterion API unreachable")
	ErrRateLimited = errors.New("rate limited: too many requests from this address, try again in a minute")
	ErrUnknown     = errors.New("the public site does not know this prompt (it is not published yet)")
	ErrBadRequest  = errors.New("the site refused it")
	ErrForbidden   = errors.New("owner token missing or wrong: set MYSTERION_OWNER_TOKEN")
	ErrNoSuch      = errors.New("no such pending submission")
)

type Client struct {
	Base  string
	Owner string
	http  *http.Client
}

func New() (*Client, error) {
	base := os.Getenv("MYSTERION_API")
	if base == "" {
		base = DefaultAPI
	}
	if base == "" {
		return nil, ErrNoAPI
	}
	return &Client{Base: strings.TrimRight(base, "/"), Owner: os.Getenv("MYSTERION_OWNER_TOKEN"), http: &http.Client{Timeout: 10 * time.Second}}, nil
}

func (c *Client) do(method, path string, body any, owner bool, out any) error {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.Base+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "mysterion-cli")
	if owner {
		if c.Owner == "" {
			return ErrForbidden
		}
		req.Header.Set("Authorization", "Bearer "+c.Owner)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnreachable, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
		return ErrRateLimited
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return ErrForbidden
	case resp.StatusCode >= 500:
		return fmt.Errorf("%w: server said %d", ErrUnreachable, resp.StatusCode)
	case resp.StatusCode >= 400:
		var e struct {
			Error   string `json:"error"`
			Message string `json:"message"`
		}
		json.Unmarshal(data, &e)
		if e.Message != "" {
			return fmt.Errorf("%w: %s", ErrBadRequest, e.Message)
		}
		if e.Error == "unknown_prompt" {
			return ErrUnknown
		}
		if e.Error == "not_found" {
			return ErrNoSuch
		}
		return fmt.Errorf("request refused (%d): %s", resp.StatusCode, e.Error)
	}
	if out != nil && len(data) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("%w: bad response: %v", ErrUnreachable, err)
		}
	}
	return nil
}

func (c *Client) Counts() (library.Counts, error) {
	var r struct {
		Counts library.Counts `json:"counts"`
	}
	err := c.do("GET", "/api/votes", nil, false, &r)
	return r.Counts, err
}

type VoteResult struct {
	Prompt  library.ID `json:"prompt"`
	Count   int64      `json:"count"`
	Counted bool       `json:"counted"` // false when this voter had already voted
}

func (c *Client) Vote(id library.ID) (VoteResult, error) {
	var r VoteResult
	err := c.do("POST", "/api/votes", map[string]string{"prompt": string(id)}, false, &r)
	return r, err
}

// Submit sends an entry to the public review queue (it stays private until the owner approves).
func (c *Client) Submit(s Submission) (string, error) {
	var r struct {
		ID string `json:"id"`
	}
	err := c.do("POST", "/api/submissions", s, false, &r)
	return r.ID, err
}

// Submission is one stranger's pending prompt.
type Submission struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Author    string `json:"author"`
	Summary   string `json:"summary"`
	Kind      string `json:"kind"`
	Category  string `json:"category"`
	Source    string `json:"source"`
	Body      string `json:"body"`
	CreatedAt string `json:"created_at"`
}

func (c *Client) Pending() ([]Submission, error) {
	var r struct {
		Submissions []Submission `json:"submissions"`
	}
	err := c.do("GET", "/api/pending", nil, true, &r)
	return r.Submissions, err
}

// Resolve removes a submission from the queue (on reject).
func (c *Client) Resolve(id string) error {
	return c.do("DELETE", "/api/pending/"+url.PathEscape(id), nil, true, nil)
}

// ApproveSubmission approves a pending submission on the live site and returns its new entry id.
func (c *Client) ApproveSubmission(id string) (library.ID, error) {
	var r struct {
		ID library.ID `json:"id"`
	}
	err := c.do("POST", "/api/pending/"+url.PathEscape(id), nil, true, &r)
	return r.ID, err
}

// LibraryIndex is the live catalog's version and file digests (path -> sha256 hex).
type LibraryIndex struct {
	Version int64             `json:"version"`
	Files   map[string]string `json:"files"`
}

// Library lists every published entry and licence file with its sha256 digest.
func (c *Client) Library() (LibraryIndex, error) {
	var r LibraryIndex
	err := c.do("GET", "/api/library", nil, false, &r)
	return r, err
}

// LibraryFiles fetches the full text of the requested catalog files in batches of 50.
func (c *Client) LibraryFiles(paths []string) (map[string]string, error) {
	out := make(map[string]string, len(paths))
	const batchSize = 50
	for i := 0; i < len(paths); i += batchSize {
		end := i + batchSize
		if end > len(paths) {
			end = len(paths)
		}
		q := url.Values{}
		for _, p := range paths[i:end] {
			q.Add("path", p)
		}
		var r struct {
			Files map[string]string `json:"files"`
		}
		if err := c.do("GET", "/api/library/files?"+q.Encode(), nil, false, &r); err != nil {
			return out, err
		}
		for k, v := range r.Files {
			out[k] = v
		}
	}
	return out, nil
}

// LiveText is the public site's current copy of a followed entry.
type LiveText struct {
	Hash      string    `json:"hash"`
	ReadAt    time.Time `json:"read_at"`
	ChangedAt time.Time `json:"changed_at,omitzero"` // the site saw the text change on this date
	FailedAt  time.Time `json:"failed_at,omitzero"`  // latest read of the source failed; the copy is from ReadAt
	Body      string    `json:"body,omitempty"`      // only from Text
}

// Texts lists the live copy's hash and read times for every followed entry.
func (c *Client) Texts() (map[library.ID]LiveText, error) {
	var r struct {
		Texts map[library.ID]LiveText `json:"texts"`
	}
	err := c.do("GET", "/api/texts", nil, false, &r)
	return r.Texts, err
}

// Text fetches one live copy with its body.
func (c *Client) Text(id library.ID) (LiveText, error) {
	var r LiveText
	err := c.do("GET", "/api/texts/"+url.PathEscape(string(id)), nil, false, &r)
	return r, err
}

// Update is a changed source waiting for the owner (the site's update policy held it).
type Update struct {
	ID       library.ID `json:"id"`
	Hash     string     `json:"hash"`
	ReadAt   time.Time  `json:"read_at"`
	LiveHash string     `json:"live_hash"`
	Votes    int64      `json:"votes"`
	Body     string     `json:"body"`
}

func (c *Client) Updates() ([]Update, error) {
	var r struct {
		Updates []Update `json:"updates"`
	}
	err := c.do("GET", "/api/updates", nil, true, &r)
	return r.Updates, err
}

// ResolveUpdate makes a held text live (accept) or drops it and keeps the current one.
func (c *Client) ResolveUpdate(id library.ID, accept bool) error {
	method := "DELETE"
	if accept {
		method = "POST"
	}
	return c.do(method, "/api/updates/"+url.PathEscape(string(id)), nil, true, nil)
}
