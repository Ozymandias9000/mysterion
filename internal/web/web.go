// Package web serves the Mysterion page on this machine (`mysterion web`): the same look and
// markup as the public site (worker/static/render.js), plus the switch between My library and
// the Public library. Install and Remove really act here, because this server runs as the
// person on their own machine.
//
// Safety: it listens on 127.0.0.1 only, answers only requests whose Host is that address (so
// another site cannot reach it through DNS rebinding), and every request that changes
// something must carry this run's random token, which only the page it served knows.
package web

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"sync"
	"time"

	"mysterion/internal/app"
	"mysterion/internal/library"
	"mysterion/internal/remote"
	"mysterion/worker/static"
)

// Serve runs the local page until the process is stopped.
func Serve(libFlag string, port int, out io.Writer) error {
	if _, err := app.Open(libFlag, false); err != nil {
		return err
	}
	tok := make([]byte, 16)
	if _, err := rand.Read(tok); err != nil {
		return err
	}
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return app.Fail(app.Conflict, "cannot listen on %s (%v); pick another with --port", addr, err)
	}
	s := &server{lib: libFlag, token: hex.EncodeToString(tok), hosts: map[string]bool{addr: true, fmt.Sprintf("localhost:%d", port): true}}
	go s.sync()
	fmt.Fprintf(out, "Mysterion is on http://%s (Ctrl-C stops it)\n", addr)
	return http.Serve(ln, s.routes())
}

type server struct {
	lib   string
	token string
	hosts map[string]bool

	mu  sync.Mutex
	net string // "" until the first sync ends; then "ok" or why the network part is missing
}

// sync fetches the public vote counts and texts once at start. The page works without it.
func (s *server) sync() {
	status := "ok"
	if a, err := app.Open(s.lib, false); err != nil {
		status = err.Error()
	} else if _, err := a.Sync(); err != nil {
		status = err.Error()
		if errors.Is(err, remote.ErrNoAPI) {
			status = "no-site"
		}
	}
	s.mu.Lock()
	s.net = status
	s.mu.Unlock()
}

func (s *server) netStatus() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.net
}

func (s *server) routes() http.Handler {
	mux := http.NewServeMux()
	assets, _ := fs.Sub(static.FS, ".")
	mux.Handle("GET /assets/", http.StripPrefix("/assets/", http.FileServerFS(assets)))
	mux.HandleFunc("GET /{$}", s.shell)
	mux.HandleFunc("GET /p/{id}/", s.shell)
	mux.HandleFunc("GET /local/{name}/", s.shell)
	mux.HandleFunc("GET /add/", s.shell)
	mux.HandleFunc("GET /api/library", s.library)
	mux.HandleFunc("GET /api/entry/{id}", s.entry)
	mux.HandleFunc("GET /api/local/{name}", s.local)
	mux.HandleFunc("POST /api/install/{id}", s.act(func(a *app.App, r *http.Request) (any, error) {
		_, err := a.Install(r.PathValue("id"), "")
		return map[string]bool{"installed": err == nil}, err
	}))
	mux.HandleFunc("POST /api/remove/{id}", s.act(func(a *app.App, r *http.Request) (any, error) {
		_, err := a.Remove(r.PathValue("id"))
		return map[string]bool{"removed": err == nil}, err
	}))
	mux.HandleFunc("POST /api/vote/{id}", s.act(func(a *app.App, r *http.Request) (any, error) {
		return a.Vote(r.PathValue("id"))
	}))
	mux.HandleFunc("POST /api/next", s.act(func(a *app.App, r *http.Request) (any, error) {
		e, err := a.Next("")
		return map[string]string{"id": string(e.ID)}, err
	}))
	mux.HandleFunc("POST /api/submit/{name}", s.act(func(a *app.App, r *http.Request) (any, error) {
		var b struct{ Category, Author string }
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&b); err != nil {
			return nil, app.Fail(app.Usage, "bad request")
		}
		if b.Author == "" {
			b.Author = app.DefaultAuthor()
		}
		id, err := a.Submit(r.PathValue("name"), b.Category, b.Author)
		return map[string]string{"pending_id": id}, err
	}))
	mux.HandleFunc("POST /api/add", s.act(func(a *app.App, r *http.Request) (any, error) {
		var n app.NewEntry
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&n); err != nil {
			return nil, app.Fail(app.Usage, "bad request")
		}
		if n.Author == "" {
			n.Author = app.DefaultAuthor()
		}
		e, err := a.Add(n)
		return map[string]string{"id": string(e.ID)}, err
	}))
	return s.guard(mux)
}

// guard turns away requests not addressed to this server by name, and changes without the token.
func (s *server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.hosts[r.Host] {
			http.Error(w, "wrong host", http.StatusMisdirectedRequest)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead &&
			subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Mysterion")), []byte(s.token)) != 1 {
			http.Error(w, "missing token", http.StatusForbidden)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

func (s *server) open(w http.ResponseWriter) (*app.App, bool) {
	a, err := app.Open(s.lib, false)
	if err != nil {
		writeErr(w, err)
		return nil, false
	}
	return a, true
}

func (s *server) act(f func(*app.App, *http.Request) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		a, ok := s.open(w)
		if !ok {
			return
		}
		v, err := f(a, r)
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, v)
	}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

var httpCode = map[app.Code]int{app.Usage: 400, app.NotFound: 404, app.Conflict: 409, app.Network: 503, app.Refused: 403, app.NothingLeft: 404}

func writeErr(w http.ResponseWriter, err error) {
	f := app.AsFailure(err)
	code := httpCode[f.Code]
	if code == 0 {
		code = 500
	}
	writeJSON(w, code, map[string]any{"error": map[string]string{"code": f.Code.Name(), "message": f.Msg}})
}

// ---------- the page ----------

const importMap = `{"imports":{"marked":"/assets/vendor/marked.esm.js"}}`

// importMapHash lets the page's Content-Security-Policy allow that one inline script.
var importMapHash = func() string {
	h := sha256.Sum256([]byte(importMap))
	return base64.StdEncoding.EncodeToString(h[:])
}()

const shellHTML = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Mysterion</title>
<meta name="color-scheme" content="dark light">
<meta name="mysterion-token" content="%s">
<link rel="preload" href="/assets/fonts/cinzel-latin.woff2" as="font" type="font/woff2" crossorigin>
<link rel="preload" href="/assets/fonts/eb-garamond-latin.woff2" as="font" type="font/woff2" crossorigin>
<link rel="stylesheet" href="/assets/base.css">
<link rel="stylesheet" href="/assets/theme.css">
<script type="importmap">` + importMap + `</script>
<script type="module" src="/assets/local.js"></script>
</head>
<body class="page-prompt page-local">
<span class="grain" aria-hidden="true"></span>
<div id="app"></div>
</body>
</html>
`

func (s *server) shell(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'sha256-"+importMapHash+"'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'")
	fmt.Fprintf(w, shellHTML, s.token)
}

// pageEntry is an entry in the shape render.js draws.
type pageEntry struct {
	ID         string          `json:"id"`
	Title      string          `json:"title"`
	Author     string          `json:"author"`
	Summary    string          `json:"summary"`
	Kind       string          `json:"kind"`
	Category   string          `json:"category"`
	Source     string          `json:"source"`
	License    string          `json:"license"`
	LinkOnly   bool            `json:"linkOnly"`
	NeedsFiles bool            `json:"needsFiles"`
	Followed   bool            `json:"followed"`
	ReadAt     string          `json:"readAt,omitempty"`
	ChangedAt  string          `json:"changedAt,omitempty"`
	FailedAt   string          `json:"failedAt,omitempty"`
	Seed       bool            `json:"seed"`
	Engagement *pageEngagement `json:"engagement"`
	Body       string          `json:"body,omitempty"`
	Local      bool            `json:"local,omitempty"`
}

type pageEngagement struct {
	Count  int64  `json:"count"`
	Metric string `json:"metric"`
	URL    string `json:"url"`
	Date   string `json:"date"`
}

func toPage(e library.Entry, body bool) pageEntry {
	p := pageEntry{ID: string(e.ID), Title: e.Title, Author: e.Author, Summary: e.Summary, Kind: string(e.Kind), Category: string(e.Category),
		Source: e.Source, LinkOnly: e.IsLinkOnly(), NeedsFiles: e.NeedsFiles}
	if t, ok := e.Text.(library.Followed); ok {
		p.Followed, p.ReadAt = true, t.ReadAt.UTC().Format(time.RFC3339)
		if !t.ChangedAt.IsZero() {
			p.ChangedAt = t.ChangedAt.UTC().Format(time.RFC3339)
		}
		if !t.FailedAt.IsZero() {
			p.FailedAt = t.FailedAt.UTC().Format(time.RFC3339)
		}
	}
	if o, ok := e.Origin.(library.Seed); ok {
		p.Seed = true
		p.Engagement = &pageEngagement{o.Engagement.Count, o.Engagement.Metric, o.Engagement.URL, o.Engagement.Date}
		switch l := o.License.(type) {
		case library.Copied:
			p.License = l.SPDX
		case library.LinkOnly:
			p.License = "link-only"
		}
	}
	if body {
		p.Body = e.Body
	}
	return p
}

type pageRow struct {
	E         pageEntry `json:"e"`
	Rank      int       `json:"rank,omitempty"`
	Votes     int64     `json:"votes"`
	Installed bool      `json:"installed"`
}

// library is both lists, without bodies: the public library ranked, and this machine's.
func (s *server) library(w http.ResponseWriter, r *http.Request) {
	a, ok := s.open(w)
	if !ok {
		return
	}
	ranked := a.Ranked()
	rank := make(map[library.ID]int, len(ranked))
	pub := make([]pageRow, len(ranked))
	for i, e := range ranked {
		rank[e.ID] = i + 1
		_, in := a.State.Installed[e.ID]
		pub[i] = pageRow{toPage(e, false), i + 1, a.State.Counts[e.ID], in}
	}
	m, err := a.Mine(false)
	if err != nil {
		writeErr(w, err)
		return
	}
	mine := make([]pageRow, 0, m.Len())
	for _, e := range m.Installed {
		mine = append(mine, pageRow{toPage(e, false), rank[e.ID], a.State.Counts[e.ID], true})
	}
	for _, l := range m.Local {
		mine = append(mine, pageRow{E: pageEntry{ID: l.Name, Title: l.Title, Summary: l.Summary, Local: true}, Installed: true})
	}
	voted := map[library.ID]bool{}
	for id := range a.State.Voted {
		voted[id] = true
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"categories": library.Categories(), "public": pub, "mine": mine, "voted": voted,
		"note": s.note(a),
	})
}

// note is the one line the public list shows when its votes are not live.
func (s *server) note(a *app.App) string {
	switch st := s.netStatus(); {
	case st == "ok" || st == "":
		return ""
	case st == "no-site":
		return "No public site is set (MYSTERION_API), so votes are not shown."
	default:
		if a.State.CountsAt.IsZero() {
			return "Offline: votes need the network."
		}
		return "Offline: votes as of " + a.State.CountsAt.UTC().Format("2006-01-02 15:04") + " UTC."
	}
}

func (s *server) entry(w http.ResponseWriter, r *http.Request) {
	a, ok := s.open(w)
	if !ok {
		return
	}
	e, err := a.Get(r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	_, in := a.State.Installed[e.ID]
	_, voted := a.State.Voted[e.ID]
	writeJSON(w, http.StatusOK, map[string]any{"e": toPage(e, true), "votes": a.State.Counts[e.ID], "installed": in, "stale": a.Stale(e), "voted": voted})
}

func (s *server) local(w http.ResponseWriter, r *http.Request) {
	a, ok := s.open(w)
	if !ok {
		return
	}
	l, err := a.Local(r.PathValue("name"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"e": pageEntry{ID: l.Name, Title: l.Title, Summary: l.Summary, Body: l.Body, Local: true}})
}
