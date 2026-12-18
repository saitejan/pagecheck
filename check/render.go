package check

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// Summary counts assets by kind.
type Summary struct {
	Kind  string
	Count int
	Bytes int64
}

// Summarize groups the report's assets by kind, in a fixed order.
func (r *Report) Summarize() []Summary {
	order := []string{"script", "stylesheet", "image"}
	m := map[string]*Summary{}
	for _, k := range order {
		m[k] = &Summary{Kind: k}
	}
	for _, a := range r.Assets {
		if s, ok := m[a.Kind]; ok {
			s.Count++
			s.Bytes += a.WireBytes
		}
	}
	out := make([]Summary, 0, len(order))
	for _, k := range order {
		out = append(out, *m[k])
	}
	return out
}

func plural(kind string, n int) string {
	if n == 1 {
		return kind
	}
	return kind + "s"
}

// WriteText writes a terminal-friendly report.
func WriteText(w io.Writer, reps []*Report) {
	for i, r := range reps {
		if i > 0 {
			fmt.Fprintln(w)
		}
		p := r.Page
		enc := p.Encoding
		if enc == "" {
			enc = "no compression"
		}
		fmt.Fprintf(w, "%s\n", p.URL)
		fmt.Fprintf(w, "  HTTP %d, %s, first byte after %s\n", p.Status, p.Proto, ms(p.TTFB))
		fmt.Fprintf(w, "  HTML %s on the wire (%s unpacked, %s)\n", size(p.WireBytes), size(p.DecodedBytes), enc)
		if len(r.Assets) > 0 {
			var parts []string
			for _, s := range r.Summarize() {
				if s.Count > 0 {
					parts = append(parts, fmt.Sprintf("%d %s %s", s.Count, plural(s.Kind, s.Count), size(s.Bytes)))
				}
			}
			fmt.Fprintf(w, "  %d files, %s in total: %s\n", len(r.Assets)+1, size(r.TotalBytes()), strings.Join(parts, ", "))
		}
		fmt.Fprintln(w)
		if len(r.Findings) == 0 {
			fmt.Fprintln(w, "  No problems found.")
			continue
		}
		for _, f := range r.Findings {
			fmt.Fprintf(w, "  %-6s  %s\n", strings.ToUpper(f.Severity.String()), f.Message)
			fmt.Fprintf(w, "          Fix: %s\n", f.Fix)
			for j, u := range f.URLs {
				if j == 3 {
					fmt.Fprintf(w, "          ... and %d more\n", len(f.URLs)-3)
					break
				}
				fmt.Fprintf(w, "          - %s\n", u)
			}
		}
	}
}

// WriteMarkdown writes a report you can paste into an issue or send to a client.
func WriteMarkdown(w io.Writer, reps []*Report) {
	fmt.Fprintln(w, "# Page speed check")
	for _, r := range reps {
		p := r.Page
		enc := p.Encoding
		if enc == "" {
			enc = "none"
		}
		fmt.Fprintf(w, "\n## %s\n\n", p.URL)
		fmt.Fprintf(w, "Checked %s with pagecheck %s.\n\n", r.Checked.Format("2 Jan 2006 15:04 MST"), Version)
		fmt.Fprintln(w, "| | |")
		fmt.Fprintln(w, "|---|---|")
		fmt.Fprintf(w, "| Status | HTTP %d over %s |\n", p.Status, p.Proto)
		fmt.Fprintf(w, "| Time to first byte | %s |\n", ms(p.TTFB))
		fmt.Fprintf(w, "| HTML | %s on the wire, compression: %s |\n", size(p.WireBytes), enc)
		if len(r.Assets) > 0 {
			fmt.Fprintf(w, "| Total | %d files, %s |\n", len(r.Assets)+1, size(r.TotalBytes()))
			for _, s := range r.Summarize() {
				if s.Count > 0 {
					fmt.Fprintf(w, "| %s | %d, %s |\n", strings.ToUpper(s.Kind[:1])+s.Kind[1:]+"s", s.Count, size(s.Bytes))
				}
			}
		}
		fmt.Fprintln(w)
		if len(r.Findings) == 0 {
			fmt.Fprintln(w, "No problems found.")
			continue
		}
		fmt.Fprintln(w, "### What to fix")
		fmt.Fprintln(w)
		for i, f := range r.Findings {
			sev := f.Severity.String()
			fmt.Fprintf(w, "%d. **%s:** %s %s\n", i+1, strings.ToUpper(sev[:1])+sev[1:], mdEscape(f.Message), mdEscape(f.Fix))
			for j, u := range f.URLs {
				if j == 5 {
					fmt.Fprintf(w, "   - ... and %d more\n", len(f.URLs)-5)
					break
				}
				if link, note, ok := strings.Cut(u, " ("); ok {
					fmt.Fprintf(w, "   - `%s` (%s\n", link, note)
				} else {
					fmt.Fprintf(w, "   - `%s`\n", u)
				}
			}
		}
	}
}

// mdEscape keeps tag names such as <head> visible when Markdown is rendered.
func mdEscape(s string) string {
	return strings.NewReplacer("<", "&lt;", ">", "&gt;").Replace(s)
}

// WriteJSON writes the reports as JSON.
func WriteJSON(w io.Writer, reps []*Report) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(reps)
}

// Worst returns the highest severity across the reports, or 0 if there are no findings.
func Worst(reps []*Report) Severity {
	var worst Severity
	for _, r := range reps {
		for _, f := range r.Findings {
			if f.Severity > worst {
				worst = f.Severity
			}
		}
	}
	return worst
}
