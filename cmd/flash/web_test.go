package main

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/paulchambaz/flash"
)

// newTestWebServer serves a one-card deck "d", graded by a fake Ollama that
// fails while *down is true.
func newTestWebServer(t *testing.T) (srv *httptest.Server, s *flashServer, down *bool) {
	t.Helper()
	down = new(bool)
	ollama := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if *down {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		fmt.Fprint(w, `{"answers":{"same":{"type":"noul","noul":1}}}`)
	}))
	t.Cleanup(ollama.Close)

	dir := t.TempDir()
	decks, err := flash.OpenCollection(dir, flash.DefaultParams())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = decks.Close() })
	s = &flashServer{
		dataDir: dir,
		token:   "secret",
		decks:   decks,
		web:     true,
		evalCfg: flash.EvalConfig{OllamaURL: ollama.URL, Threshold: 0.7},
	}
	if _, err := s.decks.Push("d", []byte("Question\nThe **answer** is here.\n"), true); err != nil {
		t.Fatal(err)
	}
	srv = httptest.NewServer(s.routes())
	t.Cleanup(srv.Close)
	return srv, s, down
}

func get(t *testing.T, url string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest("GET", url, nil)
	resp := do(t, req)
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body)
}

func postForm(t *testing.T, url string, form url.Values, headers ...string) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest("POST", url, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	resp := do(t, req)
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp, string(body)
}

func reviewCount(t *testing.T, s *flashServer) int {
	t.Helper()
	db, err := s.decks.DB("d")
	if err != nil {
		t.Fatal(err)
	}
	reviews, err := db.Reviews()
	if err != nil {
		t.Fatal(err)
	}
	return len(reviews)
}

func answerForm(t *testing.T, s *flashServer) url.Values {
	t.Helper()
	db, err := s.decks.DB("d")
	if err != nil {
		t.Fatal(err)
	}
	n, err := db.Next("d")
	if err != nil {
		t.Fatal(err)
	}
	return url.Values{"card_id": {fmt.Sprint(n.Card.ID)}, "reps": {fmt.Sprint(n.Card.Reps)}, "answer": {"answer"}}
}

func TestWebDisabledByDefault(t *testing.T) {
	_, s, _ := newTestWebServer(t)
	s.web = false
	srv := httptest.NewServer(s.routes())
	defer srv.Close()
	if status, _ := get(t, srv.URL+"/"); status != http.StatusNotFound {
		t.Errorf("status = %d, want 404", status)
	}
}

func TestWebPages(t *testing.T) {
	srv, _, _ := newTestWebServer(t)
	for _, path := range []string{"/", "/study/d", "/stats", "/settings", "/assets/inter.ttf",
		"/assets/app.css", "/assets/app.js", "/assets/htmx.min.js", "/assets/temml/temml.css"} {
		if status, _ := get(t, srv.URL+path); status != http.StatusOK {
			t.Errorf("%s: status = %d, want 200", path, status)
		}
	}
}

func TestWebUnknownDeckCreatesNothing(t *testing.T) {
	srv, s, _ := newTestWebServer(t)
	for _, path := range []string{"/study/nope", "/study/..%2Fescape", "/study/.hidden"} {
		if status, _ := get(t, srv.URL+path); status != http.StatusNotFound {
			t.Errorf("%s: status = %d, want 404", path, status)
		}
	}
	if s.decks.Exists("nope") {
		t.Error("a database was created for an unknown deck")
	}
}

func TestAPIRejectsTraversal(t *testing.T) {
	srv, s, _ := newTestWebServer(t)
	resp := do(t, authRequest(t, "POST", srv.URL+"/decks/..%2Fescape/push", []byte("a\nb\n"), "text/plain"))
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", resp.StatusCode)
	}
	if _, err := os.Stat(filepath.Join(s.dataDir, "..", "escape.md")); err == nil {
		t.Error("file written outside the data directory")
	}
}

func TestPushKeepsPreviousDeckOnError(t *testing.T) {
	_, s, _ := newTestWebServer(t)
	for _, bad := range []string{"---\nnot a setting\n---\n", ""} {
		if _, err := s.decks.Push("d", []byte(bad), true); err == nil {
			t.Errorf("push %q: want an error", bad)
		}
	}
	body, err := os.ReadFile(filepath.Join(s.dataDir, "d.md"))
	if err != nil || !strings.Contains(string(body), "Question") {
		t.Errorf("deck file = %q, %v", body, err)
	}
}

func TestWebAnswerIsRecordedOnce(t *testing.T) {
	srv, s, _ := newTestWebServer(t)
	form := answerForm(t, s)

	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp, err := http.PostForm(srv.URL+"/study/d/answer", form)
			if err != nil {
				t.Error(err)
				return
			}
			resp.Body.Close()
		}()
	}
	wg.Wait()
	if n := reviewCount(t, s); n != 1 {
		t.Errorf("reviews = %d, want 1", n)
	}
}

func TestWebEvalErrorRecordsNothing(t *testing.T) {
	srv, s, down := newTestWebServer(t)
	*down = true
	resp, body := postForm(t, srv.URL+"/study/d/answer", answerForm(t, s))
	if resp.Header.Get("HX-Retarget") != "#answer-error" || !strings.Contains(body, "Could not grade") {
		t.Errorf("retarget = %q, body = %q", resp.Header.Get("HX-Retarget"), body)
	}
	if n := reviewCount(t, s); n != 0 {
		t.Errorf("reviews = %d, want 0", n)
	}
}

func TestWebRefusesCrossOriginPost(t *testing.T) {
	srv, s, _ := newTestWebServer(t)
	resp, _ := postForm(t, srv.URL+"/manage/d/delete", url.Values{}, "Sec-Fetch-Site", "cross-site")
	if resp.StatusCode != http.StatusForbidden || !s.decks.Exists("d") {
		t.Errorf("status = %d, deck exists = %v", resp.StatusCode, s.decks.Exists("d"))
	}
}

func TestRenderReference(t *testing.T) {
	out, err := flash.RenderReference(
		"**alpha** and **beta** with $x_i$\n<font color=\"#f00\">red</font> List<T> <script>alert(1)</script>\n\n<div onclick=\"x()\">\n[l](javascript:alert(1))",
		"alpha", 0.7)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`<strong class="kw-ok">alpha`, `<strong class="kw-miss">beta`, "<math", "<br>",
		`color:#f00">red</span>`, "List&lt;T&gt;", "&lt;script&gt;", "&lt;div"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %s", want, out)
		}
	}
	for _, bad := range []string{"<script", "<div", "href=\"javascript"} {
		if strings.Contains(out, bad) {
			t.Errorf("found %q in %s", bad, out)
		}
	}
}

func TestWebSettings(t *testing.T) {
	srv, s, _ := newTestWebServer(t)
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.PostForm(srv.URL+"/settings", url.Values{"theme": {"light"}, "accent": {"2"}, "threshold": {"0.5"}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	req, _ := http.NewRequest("GET", srv.URL+"/", nil)
	for _, c := range resp.Cookies() {
		req.AddCookie(c)
	}
	if got := s.prefs(req); got.Theme != "light" || got.Accent != 2 || got.Threshold != 0.5 {
		t.Errorf("prefs = %+v", got)
	}
	page := do(t, req)
	defer page.Body.Close()
	body, _ := io.ReadAll(page.Body)
	if !strings.Contains(string(body), `data-theme="light" data-accent="2"`) {
		t.Error("preferences not applied to the page")
	}

	bad := s.parsePrefs(func(string) string { return "99" })
	if bad.Theme != "black" || bad.Accent != 6 || bad.Threshold != s.evalCfg.Threshold {
		t.Errorf("bad values accepted: %+v", bad)
	}
}

// Existing CLI and Android clients must see the same API with the UI enabled.
func TestWebLeavesAPIUnchanged(t *testing.T) {
	_, s, _ := newTestWebServer(t)
	with := httptest.NewServer(s.routes())
	t.Cleanup(with.Close)
	s.web = false
	without := httptest.NewServer(s.routes())
	t.Cleanup(without.Close)

	for _, c := range []struct{ method, path, auth string }{
		{"GET", "/decks", "Bearer secret"},
		{"GET", "/decks", ""},
		{"GET", "/decks/d", "Bearer secret"},
		{"GET", "/decks/d/stats", "Bearer secret"},
		{"GET", "/decks/d/content", "Bearer secret"},
		{"GET", "/decks/d/next", "Bearer secret"},
		{"GET", "/decks/d/total", "Bearer secret"},
		{"GET", "/activity", "Bearer secret"},
		{"POST", "/decks/d/reset", "Bearer secret"},
		{"POST", "/decks/d/reset", ""},
		{"GET", "/unknown", ""},
		{"PUT", "/decks", "Bearer secret"},
	} {
		call := func(base string) string {
			req, _ := http.NewRequest(c.method, base+c.path, nil)
			req.Header.Set("Authorization", c.auth)
			// API clients are not browsers, but must not depend on it.
			req.Header.Set("Sec-Fetch-Site", "cross-site")
			resp := do(t, req)
			defer resp.Body.Close()
			body, _ := io.ReadAll(resp.Body)
			return fmt.Sprintf("%d %s", resp.StatusCode, body)
		}
		if a, b := call(with.URL), call(without.URL); a != b {
			t.Errorf("%s %s: with UI %q, without %q", c.method, c.path, a, b)
		}
	}
}

// The proxy leaves /decks open: an encoded slash must not smuggle a web action
// under that prefix.
func TestWebRejectsEncodedSlashActions(t *testing.T) {
	srv, s, _ := newTestWebServer(t)
	for _, path := range []string{"/manage/..%2Fdecks/delete", "/manage/d%2F..%2F..%2Fdecks/delete"} {
		resp, _ := postForm(t, srv.URL+path, url.Values{})
		if resp.StatusCode != http.StatusNotFound || !s.decks.Exists("d") {
			t.Errorf("%s: status = %d, deck exists = %v", path, resp.StatusCode, s.decks.Exists("d"))
		}
	}
}

func authRequest(t *testing.T, method, url string, body []byte, contentType string) *http.Request {
	t.Helper()
	var req *http.Request
	var err error
	if body != nil {
		req, err = http.NewRequest(method, url, bytes.NewReader(body))
	} else {
		req, err = http.NewRequest(method, url, nil)
	}
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer secret")
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	return req
}

func do(t *testing.T, req *http.Request) *http.Response {
	t.Helper()
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}
