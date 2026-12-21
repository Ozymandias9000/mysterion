package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func testServer(t *testing.T) (*server, http.Handler) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "state"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))
	t.Setenv("BB_DATA_DIR", "")
	t.Setenv("MYSTERION_BB_SKILLS", "")
	t.Setenv("MYSTERION_LIBRARY", "")
	t.Setenv("MYSTERION_API", "http://127.0.0.1:1") // nothing listens: offline
	s := &server{token: "t0ken", hosts: map[string]bool{"127.0.0.1:7979": true}, net: "offline"}
	return s, s.routes()
}

func do(h http.Handler, method, path, host, token string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader("{}"))
	r.Host = host
	if token != "" {
		r.Header.Set("X-Mysterion", token)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// Another site cannot drive the local server: a foreign Host is refused, and a change
// without this run's token is refused.
func TestGuard(t *testing.T) {
	_, h := testServer(t)
	if c := do(h, "GET", "/api/library", "evil.example:7979", "").Code; c != http.StatusMisdirectedRequest {
		t.Fatalf("foreign host: %d", c)
	}
	if c := do(h, "POST", "/api/install/matt-grilling", "127.0.0.1:7979", "").Code; c != http.StatusForbidden {
		t.Fatalf("no token: %d", c)
	}
	if c := do(h, "POST", "/api/install/matt-grilling", "127.0.0.1:7979", "wrong").Code; c != http.StatusForbidden {
		t.Fatalf("wrong token: %d", c)
	}
	if c := do(h, "POST", "/api/install/matt-grilling", "127.0.0.1:7979", "t0ken").Code; c != http.StatusOK {
		t.Fatalf("install: %d", c)
	}
}

// My library works offline; the public list says plainly that votes are not live.
func TestLibraryOffline(t *testing.T) {
	_, h := testServer(t)
	do(h, "POST", "/api/install/matt-grilling", "127.0.0.1:7979", "t0ken")
	w := do(h, "GET", "/api/library", "127.0.0.1:7979", "")
	var got struct {
		Public []pageRow `json:"public"`
		Mine   []pageRow `json:"mine"`
		Note   string    `json:"note"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Public) < 100 || len(got.Mine) != 1 || got.Mine[0].E.ID != "matt-grilling" || got.Mine[0].Rank == 0 {
		t.Fatalf("public %d mine %+v", len(got.Public), got.Mine)
	}
	if !strings.HasPrefix(got.Note, "Offline") {
		t.Fatalf("note %q", got.Note)
	}
	vote := do(h, "POST", "/api/vote/matt-grilling", "127.0.0.1:7979", "t0ken")
	if vote.Code != http.StatusServiceUnavailable || !strings.Contains(vote.Body.String(), `"network"`) {
		t.Fatalf("offline vote: %d %s", vote.Code, vote.Body)
	}
	page := do(h, "GET", "/p/matt-grilling/", "127.0.0.1:7979", "")
	if page.Code != 200 || !strings.Contains(page.Body.String(), `content="t0ken"`) || !strings.Contains(page.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") {
		t.Fatalf("shell: %d", page.Code)
	}
	if c := do(h, "GET", "/assets/local.js", "127.0.0.1:7979", "").Code; c != 200 {
		t.Fatalf("asset: %d", c)
	}
}
