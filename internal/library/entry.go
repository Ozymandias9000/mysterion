package library

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// ID is an entry's file name without ".md": lowercase letters, digits and dashes.
type ID string

var (
	idPattern   = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	licenseFile = regexp.MustCompile(`^licenses/[A-Za-z0-9._-]+\.txt$`)
)

func ParseID(s string) (ID, bool) {
	if len(s) == 0 || len(s) > 80 || !idPattern.MatchString(s) {
		return "", false
	}
	return ID(s), true
}

// Slugify makes an ID from a title. It may return "" for titles with no letters or digits.
func Slugify(title string) ID {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(title) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		default:
			if b.Len() > 0 && !dash {
				b.WriteByte('-')
				dash = true
			}
		}
		if b.Len() >= 60 {
			break
		}
	}
	return ID(strings.Trim(b.String(), "-"))
}

type Kind string

const (
	KindPrompt Kind = "prompt"
	KindSkill  Kind = "skill"
)

func ParseKind(s string) (Kind, bool) {
	switch Kind(s) {
	case KindPrompt, KindSkill:
		return Kind(s), true
	}
	return "", false
}

// Engagement is the public number that earned a seed its place.
type Engagement struct {
	Count  int64  // e.g. 41234
	Metric string // e.g. "GitHub stars"
	URL    string // where the number can be checked
	Date   string // YYYY-MM-DD the number was read
}

// Origin is a closed union: Seed or Contributed.
type Origin interface{ isOrigin() }

// Seed came from public research and carries its evidence.
type Seed struct {
	Engagement Engagement
	License    License
}

// Contributed was added by a user or approved from the public queue.
type Contributed struct{}

func (Seed) isOrigin()        {}
func (Contributed) isOrigin() {}

// License is a closed union: Copied (the text may be kept) or LinkOnly (no licence: it may not).
type License interface{ isLicense() }

// Copied: the licence allows copying. File is the licence text shipped beside the library
// (licenses/<owner>__<repo>.txt), required unless the licence is CC0-1.0.
type Copied struct {
	SPDX string
	File string
}
type LinkOnly struct{}

func (Copied) isLicense()   {}
func (LinkOnly) isLicense() {}

// Text is a closed union saying where an entry's body comes from.
type Text interface{ isText() }

// Pasted: the body was typed in. Source, if any, is only a credit link.
type Pasted struct{}

// Followed: the entry points at Source and the body is the last good text read there.
// Hash is TextHash(body). ReadAt is when this text was first read. ChangedAt is set once a
// read found the text changed (then it equals ReadAt); zero means unchanged since ReadAt.
// FailedAt is set when the latest read failed (the body is then the copy from ReadAt).
type Followed struct {
	Hash      string
	ReadAt    time.Time
	ChangedAt time.Time
	FailedAt  time.Time
}

// Withheld: no licence lets us keep the text, so the body is empty; read it at Source.
type Withheld struct{}

func (Pasted) isText()   {}
func (Followed) isText() {}
func (Withheld) isText() {}

// Entry is one prompt or skill.
type Entry struct {
	ID         ID
	Title      string
	Author     string // who made it: the repo owner for a seed, the submitter otherwise
	Summary    string
	Kind       Kind
	Category   Category
	Origin     Origin
	Source     string // https link to where it lives; may be "" only for Pasted text
	Text       Text
	NeedsFiles bool   // a skill whose text uses other files from its folder: install from source
	Body       string // empty exactly when Text is Withheld
	Digest     string // TextHash of the body, set on entries listed without their body
}

// IsLinkOnly reports whether the text is withheld (no licence to keep it).
// BodyHash is TextHash of the body, whether or not the body was loaded.
func (e Entry) BodyHash() string {
	if e.Body == "" && e.Digest != "" {
		return e.Digest
	}
	return TextHash(e.Body)
}

func (e Entry) IsLinkOnly() bool { _, w := e.Text.(Withheld); return w }

// TextHash identifies a body: sha256 of the text without surrounding blank lines.
func TextHash(body string) string {
	sum := sha256.Sum256([]byte(strings.Trim(body, "\n")))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// EngagementCount is 0 for contributed entries.
func (e Entry) EngagementCount() int64 {
	if s, ok := e.Origin.(Seed); ok {
		return s.Engagement.Count
	}
	return 0
}

// DecodeError names the file and the reason it was refused.
type DecodeError struct {
	File   string
	Reason string
}

func (e *DecodeError) Error() string { return e.File + ": " + e.Reason }

// Decode parses one file. The front matter is a strict flat subset of YAML:
// `key: value` lines where value is bare text or a double-quoted Go/JSON string.
// Anything else is refused, which keeps loading 10,000 files fast and exact.
func Decode(id ID, file string, data []byte) (Entry, error) {
	fail := func(f string, a ...any) (Entry, error) {
		return Entry{}, &DecodeError{File: file, Reason: fmt.Sprintf(f, a...)}
	}
	s := string(data)
	if !strings.HasPrefix(s, "---\n") {
		return fail("missing front matter (file must start with ---)")
	}
	end := strings.Index(s[4:], "\n---\n")
	var head, body string
	if end < 0 {
		if strings.HasSuffix(s, "\n---") || strings.HasSuffix(s, "\n---\n") {
			head, body = strings.TrimSuffix(strings.TrimSuffix(s[4:], "\n"), "\n---"), ""
		} else {
			return fail("front matter is not closed with ---")
		}
	} else {
		head, body = s[4:4+end], s[4+end+5:]
	}
	f := map[string]string{}
	for i, line := range strings.Split(head, "\n") {
		if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok || k != strings.TrimSpace(k) || k == "" {
			return fail("front matter line %d is not `key: value`", i+2)
		}
		v = strings.TrimSpace(v)
		if strings.HasPrefix(v, `"`) {
			u, err := strconv.Unquote(v)
			if err != nil {
				return fail("front matter %q has a bad quoted string", k)
			}
			v = u
		}
		if _, dup := f[k]; dup {
			return fail("front matter key %q appears twice", k)
		}
		f[k] = v
	}
	known := map[string]bool{"title": true, "author": true, "summary": true, "kind": true, "category": true, "source": true,
		"text_hash": true, "read_at": true, "text_changed_at": true, "read_failed_at": true, "needs_files": true,
		"license": true, "license_file": true, "engagement_count": true, "engagement_metric": true, "engagement_url": true, "engagement_date": true}
	for k := range f {
		if !known[k] {
			return fail("unknown front matter key %q", k)
		}
	}
	e := Entry{ID: id, Title: f["title"], Author: f["author"], Summary: f["summary"], Source: f["source"]}
	if e.Title == "" {
		return fail("title is required")
	}
	if e.Author == "" {
		return fail("author is required")
	}
	if utf8.RuneCountInString(e.Author) > 80 {
		return fail("author is longer than 80 characters")
	}
	if e.Summary == "" {
		return fail("summary is required")
	}
	var ok bool
	if e.Kind, ok = ParseKind(f["kind"]); !ok {
		return fail("kind must be prompt or skill, got %q", f["kind"])
	}
	if e.Category, ok = ParseCategory(f["category"]); !ok {
		return fail("category %q is not one of: %s", f["category"], strings.Join(CategoryIDs(), ", "))
	}
	if e.Source != "" && !IsFollowableURL(e.Source) {
		return fail("source must be an https URL")
	}
	switch f["needs_files"] {
	case "":
	case "true":
		e.NeedsFiles = true
	default:
		return fail("needs_files must be true or absent")
	}
	body = strings.TrimLeft(body, "\n")
	e.Body = body

	// Origin.
	_, seed := f["engagement_count"]
	if !seed {
		for _, k := range []string{"engagement_metric", "engagement_url", "engagement_date", "license", "license_file"} {
			if _, has := f[k]; has {
				return fail("%s without engagement_count: a seed needs all engagement fields", k)
			}
		}
		e.Origin = Contributed{}
	} else {
		n, err := strconv.ParseInt(f["engagement_count"], 10, 64)
		if err != nil || n <= 0 {
			return fail("engagement_count must be a positive whole number")
		}
		eng := Engagement{Count: n, Metric: f["engagement_metric"], URL: f["engagement_url"], Date: f["engagement_date"]}
		if eng.Metric == "" {
			return fail("engagement_metric is required for a seed")
		}
		if !isHTTPURL(eng.URL) {
			return fail("engagement_url must be an http(s) URL")
		}
		if _, err := time.Parse("2006-01-02", eng.Date); err != nil {
			return fail("engagement_date must be YYYY-MM-DD")
		}
		if e.Source == "" {
			return fail("source is required for a seed")
		}
		var lic License
		switch l := f["license"]; l {
		case "":
			return fail("license is required for a seed (an SPDX id or link-only)")
		case "link-only":
			if f["license_file"] != "" {
				return fail("a link-only seed has no license_file")
			}
			lic = LinkOnly{}
		default:
			lf := f["license_file"]
			if lf == "" && l != "CC0-1.0" {
				return fail("license_file is required: the licence text must travel with a copied seed")
			}
			if lf != "" && !licenseFile.MatchString(lf) {
				return fail("license_file must look like licenses/<name>.txt")
			}
			lic = Copied{SPDX: l, File: lf}
		}
		e.Origin = Seed{Engagement: eng, License: lic}
	}

	// Text: withheld (link-only seed), followed (has text_hash) or pasted.
	_, hashed := f["text_hash"]
	if s, ok := e.Origin.(Seed); ok {
		if _, link := s.License.(LinkOnly); link {
			if strings.TrimSpace(body) != "" || hashed {
				return fail("a link-only seed keeps no text: empty body, no text_hash")
			}
			e.Body, e.Text = "", Withheld{}
			return e, nil
		}
		if !hashed {
			return fail("a copied seed follows its source: text_hash and read_at are required")
		}
	}
	if strings.TrimSpace(body) == "" {
		return fail("body is empty")
	}
	if !hashed {
		for _, k := range []string{"read_at", "text_changed_at", "read_failed_at"} {
			if _, has := f[k]; has {
				return fail("%s without text_hash", k)
			}
		}
		e.Text = Pasted{}
		return e, nil
	}
	if e.Source == "" {
		return fail("text_hash without source: a followed entry needs the link it follows")
	}
	if !hashPattern.MatchString(f["text_hash"]) {
		return fail("text_hash must be sha256:<64 hex digits>")
	}
	t := Followed{Hash: f["text_hash"]}
	var err error
	if t.ReadAt, err = time.Parse(time.RFC3339, f["read_at"]); err != nil {
		return fail("read_at must be an RFC 3339 time")
	}
	if v := f["read_failed_at"]; v != "" {
		if t.FailedAt, err = time.Parse(time.RFC3339, v); err != nil {
			return fail("read_failed_at must be an RFC 3339 time")
		}
	}
	if v := f["text_changed_at"]; v != "" {
		if t.ChangedAt, err = time.Parse(time.RFC3339, v); err != nil {
			return fail("text_changed_at must be an RFC 3339 time")
		}
	}
	e.Text = t
	return e, nil
}

var hashPattern = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

func isHTTPURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != ""
}

// IsFollowableURL: only https links are followed or shown as sources.
func IsFollowableURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil && len(s) <= 2048
}

// Encode writes an entry in the format Decode reads.
func Encode(e Entry) []byte {
	var b strings.Builder
	b.WriteString("---\n")
	kv := func(k, v string) {
		if v == "" {
			return
		}
		b.WriteString(k)
		b.WriteString(": ")
		b.WriteString(quoteIfNeeded(v))
		b.WriteByte('\n')
	}
	kv("title", e.Title)
	kv("author", e.Author)
	kv("summary", e.Summary)
	kv("kind", string(e.Kind))
	kv("category", string(e.Category))
	kv("source", e.Source)
	if t, ok := e.Text.(Followed); ok {
		kv("text_hash", t.Hash)
		kv("read_at", t.ReadAt.UTC().Format(time.RFC3339))
		if !t.ChangedAt.IsZero() {
			kv("text_changed_at", t.ChangedAt.UTC().Format(time.RFC3339))
		}
		if !t.FailedAt.IsZero() {
			kv("read_failed_at", t.FailedAt.UTC().Format(time.RFC3339))
		}
	}
	if e.NeedsFiles {
		kv("needs_files", "true")
	}
	if o, ok := e.Origin.(Seed); ok {
		switch l := o.License.(type) {
		case Copied:
			kv("license", l.SPDX)
			kv("license_file", l.File)
		case LinkOnly:
			kv("license", "link-only")
		}
		kv("engagement_count", strconv.FormatInt(o.Engagement.Count, 10))
		kv("engagement_metric", o.Engagement.Metric)
		kv("engagement_url", o.Engagement.URL)
		kv("engagement_date", o.Engagement.Date)
	}
	b.WriteString("---\n")
	if e.Body != "" {
		b.WriteString("\n")
		b.WriteString(strings.TrimRight(e.Body, "\n"))
		b.WriteString("\n")
	}
	return []byte(b.String())
}

func quoteIfNeeded(v string) string {
	plain := v != "" && strings.TrimSpace(v) == v && !strings.Contains(v, ": ") && !strings.Contains(v, " #") &&
		!strings.HasSuffix(v, ":") && !strings.ContainsAny(v, "\"\n\t\\") && !strings.ContainsAny(v[:1], "'#:{}[]&*!|>%@`-?,")
	if plain {
		return v
	}
	return strconv.Quote(v)
}

// ReadingBody is the body as the reading views show it: the file's own first heading is
// dropped when it only repeats the title (front matter is already gone).
func (e Entry) ReadingBody() string {
	b := strings.TrimLeft(e.Body, "\n")
	first, rest, _ := strings.Cut(b, "\n")
	if h, ok := strings.CutPrefix(first, "# "); ok && sameWords(h, e.Title) {
		return strings.TrimLeft(rest, "\n")
	}
	return b
}

// sameWords compares two titles by their letters and digits, ignoring case and punctuation.
func sameWords(a, b string) bool {
	norm := func(s string) string {
		var out strings.Builder
		for _, r := range strings.ToLower(s) {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				out.WriteRune(r)
			}
		}
		return out.String()
	}
	return norm(a) != "" && norm(a) == norm(b)
}
