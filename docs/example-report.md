# Page speed check

## http://localhost:8080/

Checked 18 Dec 2026 07:26 UTC with pagecheck 0.1.0.

| | |
|---|---|
| Status | HTTP 200 over HTTP/1.1 |
| Time to first byte | 900 ms |
| HTML | 9 KB on the wire, compression: none |
| Total | 9 files, 1.9 MB |
| Scripts | 3, 125 KB |
| Stylesheets | 1, 174 B |
| Images | 4, 1.8 MB |

### What to fix

1. **High:** The HTML (9 KB) is sent without compression. Turn on Brotli or gzip on the server or CDN.
2. **High:** 1 image is over 500 KB. Resize each one to the size it is shown at and serve WebP or AVIF (srcset for different screens).
   - `http://localhost:8080/img/hero.jpg` (1.4 MB)
3. **Medium:** The server took 900 ms to start sending the page (aim for under 800 ms). Cache the HTML at a CDN or in the app, and look for slow database calls or plugins on this route.
4. **Medium:** The page has no &lt;meta name="viewport"&gt;, so phones render it at desktop width. Add &lt;meta name="viewport" content="width=device-width, initial-scale=1"&gt; to &lt;head&gt;.
5. **Medium:** 2 scripts in &lt;head&gt; block the page from showing until they download and run. Add defer (or async for independent scripts like analytics), or move them to the end of &lt;body&gt;.
   - `http://localhost:8080/js/jquery.js`
   - `http://localhost:8080/js/slider.js`
6. **Medium:** 1 image is over 200 KB. Compress each one and serve WebP or AVIF.
   - `http://localhost:8080/img/product-1.jpg` (310 KB)
7. **Medium:** 2 text files (scripts, stylesheets or SVGs) are sent without compression. Turn on Brotli or gzip for text files (JS, CSS, SVG, JSON).
   - `http://localhost:8080/js/jquery.js` (62 KB)
   - `http://localhost:8080/js/slider.js` (62 KB)
8. **Medium:** 1 file the page asks for fails to load. Fix or remove the references; failed requests still cost a round trip.
   - `http://localhost:8080/img/old-banner.jpg`
9. **Low:** The page is served over HTTP/1.1, so the browser can only fetch a few files at once per host. Serve the site over HTTP/2 or HTTP/3, which most CDNs and hosts support.
10. **Low:** 2 images have no width and height, so the page jumps as they load. Set width and height attributes (or CSS aspect-ratio) on each &lt;img&gt;.
   - `http://localhost:8080/img/hero.jpg`
   - `http://localhost:8080/img/old-banner.jpg`
11. **Low:** 3 files from this site have no cache lifetime or one under a day, so repeat visits download them again. Give versioned static files Cache-Control: public, max-age=31536000, immutable.
   - `http://localhost:8080/js/jquery.js`
   - `http://localhost:8080/js/slider.js`
   - `http://localhost:8080/css/theme.css`
