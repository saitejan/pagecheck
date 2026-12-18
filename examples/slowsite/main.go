// Command slowsite serves a small page with typical speed problems, so you can try pagecheck offline:
//
//	go run ./examples/slowsite &
//	go run . http://localhost:8080/
package main

import (
	"bytes"
	"compress/gzip"
	"flag"
	"log"
	"net/http"
	"strings"
	"time"
)

const page = `<!doctype html>
<html><head>
<title>Demo shop</title>
<script src="/js/jquery.js"></script>
<script src="/js/slider.js"></script>
<script src="/js/app.js" defer></script>
<link rel="stylesheet" href="/css/theme.css">
</head><body>
<h1>Summer sale</h1>
<img src="/img/hero.jpg" alt="Hero banner">
<img src="/img/product-1.jpg" alt="Product" width="400" height="400">
<img src="/img/product-2.jpg" alt="Product" width="400" height="400">
<img src="/img/old-banner.jpg" alt="">
` + "<p>" + "Lots of product copy. " + "</p>\n" + `</body></html>`

func main() {
	addr := flag.String("addr", "localhost:8080", "address to listen on")
	flag.Parse()

	text := strings.Repeat("/* demo code */\n", 4000) // about 64 KB
	gz := func(s string) []byte {
		var b bytes.Buffer
		w := gzip.NewWriter(&b)
		w.Write([]byte(s))
		w.Close()
		return b.Bytes()
	}
	img := func(kb int) http.HandlerFunc {
		body := bytes.Repeat([]byte{0xff}, kb<<10)
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "image/jpeg")
			w.Header().Set("Cache-Control", "public, max-age=31536000")
			w.Write(body)
		}
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/{$}", func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(900 * time.Millisecond) // a slow backend
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(page + "<!--" + strings.Repeat(" ", 8<<10) + "-->"))
	})
	for _, name := range []string{"/js/jquery.js", "/js/slider.js"} {
		mux.HandleFunc(name, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/javascript")
			w.Write([]byte(text)) // no compression, no caching
		})
	}
	mux.HandleFunc("/js/app.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/javascript")
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		w.Write(gz(text))
	})
	mux.HandleFunc("/css/theme.css", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/css")
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("Cache-Control", "max-age=300")
		w.Write(gz(text))
	})
	mux.HandleFunc("/img/hero.jpg", img(1400))
	mux.HandleFunc("/img/product-1.jpg", img(310))
	mux.HandleFunc("/img/product-2.jpg", img(90))

	log.Printf("demo site on http://%s/", *addr)
	log.Fatal(http.ListenAndServe(*addr, mux))
}
