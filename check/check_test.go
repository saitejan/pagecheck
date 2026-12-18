package check

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const slowPage = `<!doctype html>
<html><head>
<title>Shop</title>
<script src="/js/vendor.js"></script>
<script src="/js/app.js" defer></script>
<script type="module" src="/js/mod.js"></script>
<link rel="stylesheet" href="/css/site.css">
</head><body>
<img src="/img/hero.png">
<img src="/img/logo.svg" width="120" height="40">
<img src="/img/missing.jpg" width="10" height="10">
<img src="data:image/gif;base64,R0lGODlhAQABAAAAACw=">
<script src="THIRDPARTY/widget.js" async></script>
</body></html>`

const fastPage = `<!doctype html>
<html><head>
<meta name="viewport" content="width=device-width, initial-scale=1">
<script src="/js/app.js" defer></script>
</head><body><p>` + "fast page with enough text to be worth compressing. " + `</p></body></html>`

func gz(b []byte) []byte {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	zw.Write(b)
	zw.Close()
	return buf.Bytes()
}

func newSite(t *testing.T) *httptest.Server {
	t.Helper()
	// A second server stands in for a third-party host such as a chat widget's CDN.
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/javascript")
		w.Write([]byte("console.log('widget')"))
	}))
	t.Cleanup(other.Close)
	otherURL := strings.Replace(other.URL, "127.0.0.1", "localhost", 1)

	mux := http.NewServeMux()
	big := strings.Repeat("x", 4<<10) // 4 KB of text
	mux.HandleFunc("/{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		page := strings.Replace(slowPage, "THIRDPARTY", otherURL, 1)
		w.Write([]byte(page + "<!--" + big + "-->"))
	})
	mux.HandleFunc("/fast", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("Content-Encoding", "gzip")
		w.Write(gz([]byte(fastPage + strings.Repeat(" ", 2<<10))))
	})
	mux.HandleFunc("/slow", func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(850 * time.Millisecond)
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(fastPage))
	})
	mux.HandleFunc("/js/vendor.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/javascript")
		w.Write([]byte(big)) // no compression, no cache
	})
	mux.HandleFunc("/js/app.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/javascript")
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		w.Write(gz([]byte(big)))
	})
	mux.HandleFunc("/js/mod.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/javascript")
		w.Header().Set("Cache-Control", "max-age=31536000")
		w.Write([]byte("export {}"))
	})
	mux.HandleFunc("/css/site.css", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/css")
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("Cache-Control", "max-age=60")
		w.Write(gz([]byte(big)))
	})
	mux.HandleFunc("/img/hero.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "max-age=31536000")
		w.Write(bytes.Repeat([]byte{0x89}, 600<<10))
	})
	mux.HandleFunc("/img/logo.svg", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Header().Set("Cache-Control", "max-age=31536000")
		w.Write([]byte("<svg/>"))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func codes(fs []Finding) map[string]Finding {
	m := map[string]Finding{}
	for _, f := range fs {
		m[f.Code] = f
	}
	return m
}

func TestSlowPageFindings(t *testing.T) {
	srv := newSite(t)
	rep, err := New(Options{}).Check(context.Background(), srv.URL+"/")
	if err != nil {
		t.Fatal(err)
	}
	got := codes(rep.Findings)

	want := map[string]Severity{
		"html-uncompressed":      High,
		"huge-image":             High,
		"render-blocking-script": Medium,
		"asset-uncompressed":     Medium,
		"broken-asset":           Medium,
		"no-viewport":            Medium,
		"image-no-dimensions":    Low,
		"short-cache":            Low,
		"http1":                  Low,
	}
	for code, sev := range want {
		f, ok := got[code]
		if !ok {
			t.Errorf("missing finding %s; got %v", code, rep.Findings)
			continue
		}
		if f.Severity != sev {
			t.Errorf("%s: severity %s, want %s", code, f.Severity, sev)
		}
	}
	for _, code := range []string{"slow-ttfb", "heavy-page", "large-image"} {
		if _, ok := got[code]; ok {
			t.Errorf("unexpected finding %s", code)
		}
	}

	// Only the plain script in <head> blocks; defer and type=module do not, and body scripts don't count.
	if rb := got["render-blocking-script"]; len(rb.URLs) != 1 || !strings.HasSuffix(rb.URLs[0], "/js/vendor.js") {
		t.Errorf("render-blocking URLs = %v", rb.URLs)
	}
	// vendor.js has no cache header and site.css only 60 s; the third-party widget is not ours to fix.
	sc := got["short-cache"].URLs
	if len(sc) != 2 {
		t.Errorf("short-cache URLs = %v", sc)
	}
	// Findings are sorted worst first.
	for i := 1; i < len(rep.Findings); i++ {
		if rep.Findings[i].Severity > rep.Findings[i-1].Severity {
			t.Fatalf("findings not sorted: %v", rep.Findings)
		}
	}
	// The data: image is skipped. The widget counts as a script from another site.
	kinds := map[string]int{}
	for _, a := range rep.Assets {
		kinds[a.Kind]++
	}
	third := 0
	for _, a := range rep.Assets {
		if a.ThirdParty {
			third++
		}
	}
	if third != 1 {
		t.Errorf("third-party assets = %d, want 1", third)
	}
	if kinds["script"] != 4 || kinds["stylesheet"] != 1 || kinds["image"] != 3 {
		t.Errorf("asset kinds = %v", kinds)
	}
}

func TestCompressedPageIsClean(t *testing.T) {
	srv := newSite(t)
	rep, err := New(Options{}).Check(context.Background(), srv.URL+"/fast")
	if err != nil {
		t.Fatal(err)
	}
	got := codes(rep.Findings)
	for code := range got {
		if code != "http1" { // httptest serves HTTP/1.1
			t.Errorf("unexpected finding %s: %s", code, got[code].Message)
		}
	}
	if rep.Page.Encoding != "gzip" || rep.Page.DecodedBytes <= rep.Page.WireBytes {
		t.Errorf("page = %+v, want gzip with decoded > wire", rep.Page)
	}
}

func TestSlowServer(t *testing.T) {
	srv := newSite(t)
	rep, err := New(Options{SkipAssets: true}).Check(context.Background(), srv.URL+"/slow")
	if err != nil {
		t.Fatal(err)
	}
	f, ok := codes(rep.Findings)["slow-ttfb"]
	if !ok || f.Severity != Medium {
		t.Fatalf("slow-ttfb = %+v (ok=%v), TTFB %s", f, ok, rep.Page.TTFB)
	}
	if len(rep.Assets) != 0 {
		t.Errorf("SkipAssets fetched %d assets", len(rep.Assets))
	}
}

func TestBadInput(t *testing.T) {
	srv := newSite(t)
	c := New(Options{})
	for _, u := range []string{"ftp://example.com", "not a url", srv.URL + "/nope"} {
		if _, err := c.Check(context.Background(), u); err == nil {
			t.Errorf("Check(%q) succeeded, want error", u)
		}
	}
}

func TestRenderers(t *testing.T) {
	srv := newSite(t)
	rep, err := New(Options{}).Check(context.Background(), srv.URL+"/")
	if err != nil {
		t.Fatal(err)
	}
	reps := []*Report{rep}

	var text, md, js bytes.Buffer
	WriteText(&text, reps)
	WriteMarkdown(&md, reps)
	if err := WriteJSON(&js, reps); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text.String(), "HIGH") || !strings.Contains(text.String(), "Fix:") {
		t.Errorf("text report:\n%s", text.String())
	}
	if !strings.Contains(md.String(), "### What to fix") || !strings.Contains(md.String(), "1. **High:**") {
		t.Errorf("markdown report:\n%s", md.String())
	}
	var decoded []map[string]any
	if err := json.Unmarshal(js.Bytes(), &decoded); err != nil {
		t.Fatalf("json: %v", err)
	}
	if sev := decoded[0]["findings"].([]any)[0].(map[string]any)["severity"]; sev != "high" {
		t.Errorf("first severity in JSON = %v", sev)
	}
	if Worst(reps) != High {
		t.Errorf("Worst = %s", Worst(reps))
	}
}

func TestCacheLifetime(t *testing.T) {
	cases := []struct {
		cc, expires string
		life        time.Duration
		set         bool
	}{
		{"public, max-age=3600", "", time.Hour, true},
		{"max-age=60, s-maxage=86400", "", 60 * time.Second, true},
		{"no-store", "", 0, true},
		{"", "", 0, false},
		{"", "not a date", 0, true},
	}
	for _, c := range cases {
		life, set := cacheLifetime(Response{CacheControl: c.cc, Expires: c.expires})
		if life != c.life || set != c.set {
			t.Errorf("cacheLifetime(%q, %q) = %s, %v; want %s, %v", c.cc, c.expires, life, set, c.life, c.set)
		}
	}
}

func TestParseSeverity(t *testing.T) {
	for in, want := range map[string]Severity{"high": High, "Medium": Medium, "low": Low, "none": 0} {
		if got, err := ParseSeverity(in); err != nil || got != want {
			t.Errorf("ParseSeverity(%q) = %v, %v", in, got, err)
		}
	}
	if _, err := ParseSeverity("urgent"); err == nil {
		t.Error("ParseSeverity(urgent) succeeded")
	}
}
