// Package source reads the text an entry points at. The text is untrusted: it is only ever
// stored and rendered as escaped markdown, never run or inserted as HTML.
package source

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"mysterion/internal/library"
)

// MaxBytes caps a source. The largest seed today is about 40 KB.
const MaxBytes = 256 << 10

var (
	ErrNotHTTPS = errors.New("only https links can be followed")
	ErrTooBig   = fmt.Errorf("the source is larger than %d KB", MaxBytes>>10)
	ErrNotText  = errors.New("the source is not UTF-8 text")
)

// Read is one successful read: the text minus its own front matter, and that front matter's
// name and description when present.
type Read struct {
	Body        string
	Hash        string
	Name        string
	Description string
	At          time.Time
}

var githubBlob = regexp.MustCompile(`^https://github\.com/([^/]+)/([^/]+)/blob/(.+)$`)

// RawURL maps a GitHub page link to the file's raw text; other links are fetched as they are.
func RawURL(link string) string {
	if m := githubBlob.FindStringSubmatch(link); m != nil {
		return "https://raw.githubusercontent.com/" + m[1] + "/" + m[2] + "/" + m[3]
	}
	return link
}

// Canonical identifies a source regardless of the GitHub ref or commit in its link, so
// blob/HEAD, blob/main and blob/<sha> versions of the same file compare equal.
func Canonical(link string) string {
	link = strings.TrimSpace(link)
	if link == "" {
		return ""
	}
	u, err := url.Parse(link)
	if err != nil {
		return link
	}
	host := strings.ToLower(u.Host)
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	switch host {
	case "github.com":
		if len(parts) >= 5 && (parts[2] == "blob" || parts[2] == "raw") {
			parts = append(parts[:2], parts[4:]...)
		}
		return host + "/" + strings.Join(parts, "/")
	case "raw.githubusercontent.com":
		if len(parts) >= 4 {
			return "github.com/" + strings.Join(append(parts[:2], parts[3:]...), "/")
		}
		return host + "/" + strings.Join(parts, "/")
	}
	return host + "/" + strings.Join(parts, "/")
}

// Fetch reads link with a timeout and size cap. Redirects must stay on https.
func Fetch(ctx context.Context, link string, now time.Time) (Read, error) {
	if !library.IsFollowableURL(link) {
		return Read{}, ErrNotHTTPS
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, RawURL(link), nil)
	if err != nil {
		return Read{}, err
	}
	req.Header.Set("User-Agent", "mysterion")
	client := &http.Client{CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if r.URL.Scheme != "https" || len(via) > 5 {
			return ErrNotHTTPS
		}
		return nil
	}}
	resp, err := client.Do(req)
	if err != nil {
		return Read{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Read{}, fmt.Errorf("%s answered %s", hostOf(link), resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxBytes+1))
	if err != nil {
		return Read{}, err
	}
	if len(data) > MaxBytes {
		return Read{}, ErrTooBig
	}
	return Parse(string(data), now)
}

// Parse turns fetched text into a Read: line endings to LF, front matter split off.
func Parse(text string, now time.Time) (Read, error) {
	if !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
		return Read{}, ErrNotText
	}
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	r := Read{Body: text, At: now.UTC().Truncate(time.Second)}
	if strings.HasPrefix(text, "---\n") {
		if end := strings.Index(text[4:], "\n---"); end >= 0 {
			head := text[4 : 4+end]
			rest := text[4+end+4:]
			if i := strings.IndexByte(rest, '\n'); i >= 0 {
				rest = rest[i+1:]
			} else {
				rest = ""
			}
			r.Body = rest
			r.Name, r.Description = scalar(head, "name"), scalar(head, "description")
		}
	}
	r.Body = strings.Trim(r.Body, "\n")
	if strings.TrimSpace(r.Body) == "" {
		return Read{}, errors.New("the source has no text")
	}
	r.Hash = library.TextHash(r.Body)
	return r, nil
}

// scalar reads a `key: value` from YAML front matter (quotes removed), folding block scalars
// (`>`, `|`, `>-`, `|-`) and indented continuation lines onto a single space-separated line.
func scalar(head, key string) string {
	lines := strings.Split(head, "\n")
	for i, line := range lines {
		if v, ok := strings.CutPrefix(line, key+":"); ok {
			v = strings.TrimSpace(v)
			if v == ">" || v == "|" || v == ">-" || v == "|-" || v == "" {
				var parts []string
				for _, rest := range lines[i+1:] {
					if rest != "" && rest[0] != ' ' && rest[0] != '\t' {
						break
					}
					if t := strings.TrimSpace(rest); t != "" {
						parts = append(parts, t)
					}
				}
				return strings.Join(parts, " ")
			}
			var parts []string
			parts = append(parts, v)
			for _, rest := range lines[i+1:] {
				if rest == "" || (rest[0] != ' ' && rest[0] != '\t') {
					break
				}
				if t := strings.TrimSpace(rest); t != "" {
					parts = append(parts, t)
				}
			}
			out := strings.Join(parts, " ")
			if len(out) >= 2 && (out[0] == '"' || out[0] == '\'') && out[len(out)-1] == out[0] {
				out = out[1 : len(out)-1]
			}
			return out
		}
	}
	return ""
}

func hostOf(link string) string {
	if u, err := url.Parse(link); err == nil {
		return u.Host
	}
	return "the source"
}
