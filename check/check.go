// Package check fetches a web page and its assets and reports common speed problems.
package check

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/andybalholm/brotli"
)

// Version is the tool version, sent in the User-Agent.
const Version = "0.1.0"

// maxBody caps how many bytes are read from any one response.
const maxBody = 20 << 20

// Options control a check.
type Options struct {
	// Concurrency is how many assets are fetched at the same time.
	Concurrency int
	// Timeout applies to each request.
	Timeout time.Duration
	// SkipAssets checks only the HTML document.
	SkipAssets bool
	// Client is the HTTP client to use. Nil means a new client with Timeout.
	Client *http.Client
}

// Checker runs page checks.
type Checker struct {
	opts   Options
	client *http.Client
}

// New returns a Checker with defaults filled in.
func New(opts Options) *Checker {
	if opts.Concurrency <= 0 {
		opts.Concurrency = 6
	}
	if opts.Timeout <= 0 {
		opts.Timeout = 15 * time.Second
	}
	c := opts.Client
	if c == nil {
		tr := http.DefaultTransport.(*http.Transport).Clone()
		// We set Accept-Encoding ourselves so we can see what the server sends.
		tr.DisableCompression = true
		c = &http.Client{Transport: tr, Timeout: opts.Timeout}
	}
	return &Checker{opts: opts, client: c}
}

// Response is what we learned from one HTTP response.
type Response struct {
	URL          string        `json:"url"`
	Status       int           `json:"status"`
	Proto        string        `json:"protocol"`
	ContentType  string        `json:"content_type"`
	Encoding     string        `json:"content_encoding,omitempty"`
	CacheControl string        `json:"cache_control,omitempty"`
	Expires      string        `json:"expires,omitempty"`
	WireBytes    int64         `json:"wire_bytes"`
	DecodedBytes int64         `json:"decoded_bytes"`
	TTFB         time.Duration `json:"ttfb_ns"`
	Error        string        `json:"error,omitempty"`
}

// Asset is a resource the page loads.
type Asset struct {
	Response
	Kind       string `json:"kind"` // script, stylesheet, image
	ThirdParty bool   `json:"third_party"`
}

// Report is the result of checking one page.
type Report struct {
	Page     Response  `json:"page"`
	Assets   []Asset   `json:"assets"`
	Findings []Finding `json:"findings"`
	Checked  time.Time `json:"checked_at"`
}

// TotalBytes is the page plus all assets, as transferred.
func (r *Report) TotalBytes() int64 {
	n := r.Page.WireBytes
	for _, a := range r.Assets {
		n += a.WireBytes
	}
	return n
}

// Check fetches pageURL, then its scripts, stylesheets and images.
func (c *Checker) Check(ctx context.Context, pageURL string) (*Report, error) {
	u, err := url.Parse(pageURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("%q is not an http or https URL", pageURL)
	}
	page, body, err := c.fetch(ctx, u.String(), true)
	if err != nil {
		return nil, err
	}
	if page.Status >= 400 {
		return nil, fmt.Errorf("%s returned HTTP %d", page.URL, page.Status)
	}
	rep := &Report{Page: page, Checked: time.Now().UTC()}

	base, _ := url.Parse(page.URL)
	doc, err := parseHTML(bytes.NewReader(body), base)
	if err != nil {
		return nil, fmt.Errorf("reading HTML: %w", err)
	}
	if !c.opts.SkipAssets {
		rep.Assets = c.fetchAssets(ctx, base, doc.Resources)
	}
	rep.Findings = analyze(rep, doc)
	return rep, nil
}

func (c *Checker) fetchAssets(ctx context.Context, base *url.URL, res []Resource) []Asset {
	assets := make([]Asset, len(res))
	sem := make(chan struct{}, c.opts.Concurrency)
	var wg sync.WaitGroup
	for i, r := range res {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			resp, _, err := c.fetch(ctx, r.URL, false)
			if err != nil {
				resp = Response{URL: r.URL, Error: err.Error()}
			}
			assets[i] = Asset{Response: resp, Kind: r.Kind, ThirdParty: !sameSite(base, r.URL)}
		}()
	}
	wg.Wait()
	sort.SliceStable(assets, func(i, j int) bool { return assets[i].WireBytes > assets[j].WireBytes })
	return assets
}

// fetch GETs a URL. When keepBody is true it returns the decoded body.
func (c *Checker) fetch(ctx context.Context, rawURL string, keepBody bool) (Response, []byte, error) {
	r := Response{URL: rawURL}
	var start, first time.Time
	trace := &httptrace.ClientTrace{
		WroteRequest:         func(httptrace.WroteRequestInfo) { start = time.Now() },
		GotFirstResponseByte: func() { first = time.Now() },
	}
	req, err := http.NewRequestWithContext(httptrace.WithClientTrace(ctx, trace), http.MethodGet, rawURL, nil)
	if err != nil {
		return r, nil, err
	}
	req.Header.Set("User-Agent", "pagecheck/"+Version+" (+https://github.com/saitejan/pagecheck)")
	req.Header.Set("Accept-Encoding", "br, gzip")
	req.Header.Set("Accept", "*/*")

	resp, err := c.client.Do(req)
	if err != nil {
		return r, nil, err
	}
	defer resp.Body.Close()

	r.URL = resp.Request.URL.String() // after redirects
	r.Status = resp.StatusCode
	r.Proto = resp.Proto
	r.ContentType = resp.Header.Get("Content-Type")
	r.Encoding = strings.ToLower(resp.Header.Get("Content-Encoding"))
	r.CacheControl = resp.Header.Get("Cache-Control")
	r.Expires = resp.Header.Get("Expires")
	if !start.IsZero() && !first.IsZero() {
		r.TTFB = first.Sub(start)
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return r, nil, err
	}
	r.WireBytes = int64(len(raw))
	decoded, err := decode(raw, r.Encoding)
	if err != nil {
		r.Error = "could not decode " + r.Encoding + " body: " + err.Error()
		decoded = raw
	}
	r.DecodedBytes = int64(len(decoded))
	if !keepBody {
		decoded = nil
	}
	return r, decoded, nil
}

func decode(b []byte, enc string) ([]byte, error) {
	switch enc {
	case "", "identity":
		return b, nil
	case "gzip", "x-gzip":
		zr, err := gzip.NewReader(bytes.NewReader(b))
		if err != nil {
			return nil, err
		}
		return io.ReadAll(io.LimitReader(zr, maxBody))
	case "br":
		return io.ReadAll(io.LimitReader(brotli.NewReader(bytes.NewReader(b)), maxBody))
	default:
		return nil, errors.New("unsupported encoding")
	}
}

// sameSite reports whether target is on the page's host or one of its subdomains or parents.
func sameSite(base *url.URL, target string) bool {
	t, err := url.Parse(target)
	if err != nil {
		return false
	}
	a := strings.TrimPrefix(base.Hostname(), "www.")
	b := strings.TrimPrefix(t.Hostname(), "www.")
	return a == b || strings.HasSuffix(b, "."+a) || strings.HasSuffix(a, "."+b)
}

// cacheLifetime returns the cache lifetime a response allows, and whether it is set at all.
func cacheLifetime(r Response) (time.Duration, bool) {
	cc := strings.ToLower(r.CacheControl)
	if strings.Contains(cc, "no-store") || strings.Contains(cc, "no-cache") {
		return 0, true
	}
	for _, part := range strings.Split(cc, ",") {
		part = strings.TrimSpace(part)
		for _, key := range []string{"s-maxage=", "max-age="} {
			if v, ok := strings.CutPrefix(part, key); ok {
				if n, err := strconv.Atoi(strings.Trim(v, `"`)); err == nil {
					return time.Duration(n) * time.Second, true
				}
			}
		}
	}
	if r.Expires != "" {
		if t, err := http.ParseTime(r.Expires); err == nil {
			return time.Until(t), true
		}
		return 0, true
	}
	return 0, false
}
