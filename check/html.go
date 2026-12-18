package check

import (
	"io"
	"net/url"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Resource is a script, stylesheet or image the page asks for.
type Resource struct {
	URL  string
	Kind string
}

// Image is an <img> tag as written in the HTML.
type Image struct {
	URL       string
	HasWidth  bool
	HasHeight bool
	Lazy      bool
}

// document is what analyze needs from the HTML.
type document struct {
	Resources []Resource
	Images    []Image
	// BlockingScripts are external scripts in <head> without async, defer or type=module.
	BlockingScripts []string
	// HeadStylesheets is how many stylesheets <head> loads.
	HeadStylesheets int
	HasViewport     bool
}

func parseHTML(r io.Reader, base *url.URL) (*document, error) {
	root, err := html.Parse(r)
	if err != nil {
		return nil, err
	}
	d := &document{}
	seen := map[string]bool{}
	add := func(raw, kind string) string {
		u := resolve(base, raw)
		if u == "" || seen[u] {
			return u
		}
		seen[u] = true
		d.Resources = append(d.Resources, Resource{URL: u, Kind: kind})
		return u
	}

	var walk func(n *html.Node, inHead bool)
	walk = func(n *html.Node, inHead bool) {
		if n.Type == html.ElementNode {
			switch n.DataAtom {
			case atom.Head:
				inHead = true
			case atom.Body:
				inHead = false
			case atom.Script:
				if src := attr(n, "src"); src != "" {
					u := add(src, "script")
					async := hasAttr(n, "async") || hasAttr(n, "defer") || strings.EqualFold(attr(n, "type"), "module")
					if inHead && !async && u != "" {
						d.BlockingScripts = append(d.BlockingScripts, u)
					}
				}
			case atom.Link:
				rel := strings.ToLower(attr(n, "rel"))
				if hasToken(rel, "stylesheet") && attr(n, "href") != "" {
					add(attr(n, "href"), "stylesheet")
					if inHead && !strings.EqualFold(attr(n, "media"), "print") {
						d.HeadStylesheets++
					}
				}
			case atom.Img:
				src := attr(n, "src")
				if src == "" || strings.HasPrefix(src, "data:") {
					break
				}
				u := add(src, "image")
				if u != "" {
					d.Images = append(d.Images, Image{
						URL:       u,
						HasWidth:  attr(n, "width") != "",
						HasHeight: attr(n, "height") != "",
						Lazy:      strings.EqualFold(attr(n, "loading"), "lazy"),
					})
				}
			case atom.Meta:
				if strings.EqualFold(attr(n, "name"), "viewport") {
					d.HasViewport = true
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, inHead)
		}
	}
	walk(root, false)
	return d, nil
}

func resolve(base *url.URL, raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.HasPrefix(raw, "data:") || strings.HasPrefix(raw, "javascript:") {
		return ""
	}
	u, err := base.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	u.Fragment = ""
	return u.String()
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, key) {
			return a.Val
		}
	}
	return ""
}

func hasAttr(n *html.Node, key string) bool {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, key) {
			return true
		}
	}
	return false
}

func hasToken(list, tok string) bool {
	for _, f := range strings.Fields(list) {
		if f == tok {
			return true
		}
	}
	return false
}
