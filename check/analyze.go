package check

import (
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"
)

// Severity orders findings. Higher is worse.
type Severity int

const (
	Low Severity = iota + 1
	Medium
	High
)

func (s Severity) String() string {
	switch s {
	case High:
		return "high"
	case Medium:
		return "medium"
	case Low:
		return "low"
	}
	return "unknown"
}

// MarshalText makes severities readable in JSON.
func (s Severity) MarshalText() ([]byte, error) { return []byte(s.String()), nil }

// ParseSeverity reads "high", "medium", "low" or "none" (zero).
func ParseSeverity(s string) (Severity, error) {
	switch strings.ToLower(s) {
	case "high":
		return High, nil
	case "medium":
		return Medium, nil
	case "low":
		return Low, nil
	case "none", "":
		return 0, nil
	}
	return 0, fmt.Errorf("unknown severity %q (use high, medium, low or none)", s)
}

// Finding is one problem and what to do about it.
type Finding struct {
	Code     string   `json:"code"`
	Severity Severity `json:"severity"`
	Message  string   `json:"message"`
	Fix      string   `json:"fix"`
	URLs     []string `json:"urls,omitempty"`
}

// Thresholds. Sources: web.dev guidance on TTFB (good under 0.8 s) and page weight.
const (
	ttfbSlow      = 800 * time.Millisecond
	ttfbVerySlow  = 1800 * time.Millisecond
	imageLarge    = 200 << 10
	imageHuge     = 500 << 10
	pageHeavy     = 2 << 20
	pageVeryHeavy = 4 << 20
	minCompress   = 1 << 10
	shortCache    = 24 * time.Hour
)

func analyze(r *Report, d *document) []Finding {
	var out []Finding
	add := func(f Finding) { out = append(out, f) }

	// Server response time.
	if r.Page.TTFB >= ttfbSlow {
		sev := Medium
		if r.Page.TTFB >= ttfbVerySlow {
			sev = High
		}
		add(Finding{Code: "slow-ttfb", Severity: sev,
			Message: fmt.Sprintf("The server took %s to start sending the page (aim for under 800 ms).", ms(r.Page.TTFB)),
			Fix:     "Cache the HTML at a CDN or in the app, and look for slow database calls or plugins on this route."})
	}

	// HTML compression.
	if r.Page.Encoding == "" && r.Page.DecodedBytes >= minCompress {
		add(Finding{Code: "html-uncompressed", Severity: High,
			Message: fmt.Sprintf("The HTML (%s) is sent without compression.", size(r.Page.DecodedBytes)),
			Fix:     "Turn on Brotli or gzip on the server or CDN."})
	}

	if strings.HasPrefix(r.Page.Proto, "HTTP/1") {
		add(Finding{Code: "http1", Severity: Low,
			Message: "The page is served over " + r.Page.Proto + ", so the browser can only fetch a few files at once per host.",
			Fix:     "Serve the site over HTTP/2 or HTTP/3, which most CDNs and hosts support."})
	}

	if !d.HasViewport {
		add(Finding{Code: "no-viewport", Severity: Medium,
			Message: "The page has no <meta name=\"viewport\">, so phones render it at desktop width.",
			Fix:     `Add <meta name="viewport" content="width=device-width, initial-scale=1"> to <head>.`})
	}

	if len(d.BlockingScripts) > 0 {
		add(Finding{Code: "render-blocking-script", Severity: Medium,
			Message: fmt.Sprintf("%s in <head> %s the page from showing until they download and run.", count(len(d.BlockingScripts), "script"), verb(len(d.BlockingScripts), "blocks", "block")),
			Fix:     "Add defer (or async for independent scripts like analytics), or move them to the end of <body>.",
			URLs:    d.BlockingScripts})
	}

	if d.HeadStylesheets > 4 {
		add(Finding{Code: "many-stylesheets", Severity: Low,
			Message: fmt.Sprintf("<head> loads %d stylesheets, and each one delays the first paint.", d.HeadStylesheets),
			Fix:     "Combine them, and inline the small amount of CSS the top of the page needs."})
	}

	// Images without dimensions cause layout shift.
	var noDims []string
	for _, img := range d.Images {
		if !img.HasWidth || !img.HasHeight {
			noDims = append(noDims, img.URL)
		}
	}
	if len(noDims) > 0 {
		add(Finding{Code: "image-no-dimensions", Severity: Low,
			Message: fmt.Sprintf("%s %s no width and height, so the page jumps as they load.", count(len(noDims), "image"), verb(len(noDims), "has", "have")),
			Fix:     "Set width and height attributes (or CSS aspect-ratio) on each <img>.",
			URLs:    noDims})
	}

	var huge, large, uncompressed, noCache, broken []string
	for _, a := range r.Assets {
		if a.Error != "" || a.Status >= 400 {
			broken = append(broken, a.URL)
			continue
		}
		switch {
		case a.Kind == "image" && a.WireBytes >= imageHuge:
			huge = append(huge, fmt.Sprintf("%s (%s)", a.URL, size(a.WireBytes)))
		case a.Kind == "image" && a.WireBytes >= imageLarge:
			large = append(large, fmt.Sprintf("%s (%s)", a.URL, size(a.WireBytes)))
		}
		if isText(a) && a.Encoding == "" && a.DecodedBytes >= minCompress {
			uncompressed = append(uncompressed, fmt.Sprintf("%s (%s)", a.URL, size(a.DecodedBytes)))
		}
		if !a.ThirdParty {
			if life, set := cacheLifetime(a.Response); !set || life < shortCache {
				noCache = append(noCache, a.URL)
			}
		}
	}
	if len(huge) > 0 {
		add(Finding{Code: "huge-image", Severity: High,
			Message: fmt.Sprintf("%s %s over 500 KB.", count(len(huge), "image"), verb(len(huge), "is", "are")),
			Fix:     "Resize each one to the size it is shown at and serve WebP or AVIF (srcset for different screens).",
			URLs:    huge})
	}
	if len(large) > 0 {
		add(Finding{Code: "large-image", Severity: Medium,
			Message: fmt.Sprintf("%s %s over 200 KB.", count(len(large), "image"), verb(len(large), "is", "are")),
			Fix:     "Compress each one and serve WebP or AVIF.",
			URLs:    large})
	}
	if len(uncompressed) > 0 {
		add(Finding{Code: "asset-uncompressed", Severity: Medium,
			Message: fmt.Sprintf("%s (scripts, stylesheets or SVGs) %s sent without compression.", count(len(uncompressed), "text file"), verb(len(uncompressed), "is", "are")),
			Fix:     "Turn on Brotli or gzip for text files (JS, CSS, SVG, JSON).",
			URLs:    uncompressed})
	}
	if len(noCache) > 0 {
		add(Finding{Code: "short-cache", Severity: Low,
			Message: fmt.Sprintf("%s from this site %s no cache lifetime or one under a day, so repeat visits download them again.", count(len(noCache), "file"), verb(len(noCache), "has", "have")),
			Fix:     "Give versioned static files Cache-Control: public, max-age=31536000, immutable.",
			URLs:    noCache})
	}
	if len(broken) > 0 {
		add(Finding{Code: "broken-asset", Severity: Medium,
			Message: fmt.Sprintf("%s the page asks for %s to load.", count(len(broken), "file"), verb(len(broken), "fails", "fail")),
			Fix:     "Fix or remove the references; failed requests still cost a round trip.",
			URLs:    broken})
	}

	if total := r.TotalBytes(); total >= pageHeavy && len(r.Assets) > 0 {
		sev := Medium
		if total >= pageVeryHeavy {
			sev = High
		}
		add(Finding{Code: "heavy-page", Severity: sev,
			Message: fmt.Sprintf("The page and its files add up to %s on the wire.", size(total)),
			Fix:     "Start with the largest files listed above."})
	}

	if hosts := thirdPartyHosts(r.Assets); len(hosts) >= 5 {
		add(Finding{Code: "many-third-parties", Severity: Low,
			Message: fmt.Sprintf("The page loads files from %d other domains, and each new domain costs a connection.", len(hosts)),
			Fix:     "Remove tags you no longer use, and self-host fonts and small libraries.",
			URLs:    hosts})
	}

	sort.SliceStable(out, func(i, j int) bool { return out[i].Severity > out[j].Severity })
	return out
}

func isText(a Asset) bool {
	if a.Kind == "script" || a.Kind == "stylesheet" {
		return true
	}
	ct := strings.ToLower(a.ContentType)
	return strings.Contains(ct, "svg") || strings.Contains(ct, "json") || strings.HasPrefix(ct, "text/")
}

func thirdPartyHosts(assets []Asset) []string {
	set := map[string]bool{}
	for _, a := range assets {
		if !a.ThirdParty {
			continue
		}
		if u, err := url.Parse(a.URL); err == nil {
			set[u.Hostname()] = true
		}
	}
	hosts := make([]string, 0, len(set))
	for h := range set {
		hosts = append(hosts, h)
	}
	sort.Strings(hosts)
	return hosts
}

func count(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

func verb(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func ms(d time.Duration) string { return fmt.Sprintf("%d ms", d.Milliseconds()) }

func size(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}
