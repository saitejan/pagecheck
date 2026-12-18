# pagecheck

[![ci](https://github.com/saitejan/pagecheck/actions/workflows/ci.yml/badge.svg)](https://github.com/saitejan/pagecheck/actions/workflows/ci.yml)

A small Go tool that loads a web page and its files and tells you, in plain words, what makes it slow and how to fix it. It also runs as an MCP server, so an AI assistant such as Claude can check pages for you.

![pagecheck output for a slow demo page](docs/screenshot.png)

## What it checks

pagecheck fetches the HTML, then every script, stylesheet and image the page asks for (6 at a time), and reports:

| Check | Severity |
|---|---|
| Server takes over 800 ms to send the first byte (over 1.8 s is high) | medium / high |
| HTML sent without Brotli or gzip | high |
| Images over 500 KB / over 200 KB | high / medium |
| Scripts in `<head>` without `defer`, `async` or `type="module"` | medium |
| Scripts, stylesheets or SVGs sent without compression | medium |
| Files that fail to load | medium |
| No `<meta name="viewport">` | medium |
| Page plus files over 2 MB (over 4 MB is high) | medium / high |
| Images without `width` and `height` (the page jumps as they load) | low |
| Files from your own site cached for less than a day | low |
| HTTP/1.1 instead of HTTP/2 or HTTP/3 | low |
| More than 4 stylesheets in `<head>`, or files from 5+ other domains | low |

Every finding comes with a fix. Thresholds follow web.dev's guidance where it gives one (for example, a good time to first byte is under 0.8 s).

It is a quick first pass, not a replacement for Lighthouse or PageSpeed Insights: it doesn't run JavaScript, so it can't measure LCP or CLS, and it only sees files named in the HTML.

## Install

Needs Go 1.26 or newer.

```sh
go install github.com/saitejan/pagecheck@latest
```

## Use

```sh
pagecheck https://example.com/
pagecheck https://example.com/ https://example.com/pricing     # several pages
pagecheck -format markdown https://example.com/ > report.md     # a report you can share
pagecheck -format json https://example.com/ | jq '.[0].findings'
```

| Flag | Default | |
|---|---|---|
| `-format` | `text` | `text`, `markdown` or `json` |
| `-fail-on` | `none` | exit with code 1 if any finding is at least `high`, `medium` or `low` |
| `-concurrency` | `6` | files fetched at the same time |
| `-timeout` | `15s` | timeout for each request |
| `-html-only` | off | check only the HTML, not its files |

[docs/example-report.md](docs/example-report.md) shows the Markdown report for the demo page.

### Try it offline

The repo includes a small demo site with typical problems:

```sh
go run ./examples/slowsite &
go run . http://localhost:8080/
```

### In CI

Fail a build when a page gets a high-severity problem, for example after a deploy to staging:

```yaml
- run: go install github.com/saitejan/pagecheck@latest
- run: pagecheck -fail-on high https://staging.example.com/
```

## Use it from an AI assistant (MCP)

`pagecheck mcp` runs a [Model Context Protocol](https://modelcontextprotocol.io) server on stdio with one read-only tool, `check_page(url)`, which returns the Markdown report. It's built on [mcp-go](https://github.com/mark3labs/mcp-go).

Claude Code:

```sh
claude mcp add pagecheck -- pagecheck mcp
```

Claude Desktop, Cursor or any client that reads an `mcpServers` config:

```json
{
  "mcpServers": {
    "pagecheck": { "command": "pagecheck", "args": ["mcp"] }
  }
}
```

Then ask something like "check https://example.com/ and tell me the three fixes that matter most".

## How it works

```
main.go              flags, output, exit codes
check/check.go       fetches the page and files, measures time to first byte with httptrace,
                     asks for "br, gzip" and decodes the body itself so it can see the encoding
check/html.go        finds scripts, stylesheets and images with golang.org/x/net/html
check/analyze.go     turns what it saw into findings
check/render.go      text, Markdown and JSON output
mcpserver/           the MCP tool
examples/slowsite/   demo site for trying it offline
```

Tests run against local `httptest` servers, so they need no network:

```sh
go test -race ./...
```

## Be polite

Only check sites you own or have permission to test. Each run downloads the page and all of its files once, with a `pagecheck/<version>` User-Agent.

## License

MIT
