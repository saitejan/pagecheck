package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func site() *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<html><head><meta name="viewport" content="width=device-width"></head><body>` + strings.Repeat("hi ", 600) + `</body></html>`))
	}))
}

func TestRunFormatsAndExitCodes(t *testing.T) {
	srv := site()
	defer srv.Close()

	cases := []struct {
		args []string
		code int
		want string
	}{
		{[]string{srv.URL}, 0, "without compression"},
		{[]string{"-format", "markdown", srv.URL}, 0, "# Page speed check"},
		{[]string{"-format", "json", srv.URL}, 0, `"code": "html-uncompressed"`},
		{[]string{"-fail-on", "high", srv.URL}, 1, "HIGH"},
		{[]string{"-fail-on", "none", srv.URL}, 0, "HIGH"},
		{[]string{"-version"}, 0, "pagecheck 0.1.0"},
	}
	for _, c := range cases {
		var out, errOut bytes.Buffer
		code := run(context.Background(), c.args, &out, &errOut)
		if code != c.code {
			t.Errorf("%v: exit %d, want %d (stderr %q)", c.args, code, c.code, errOut.String())
		}
		if !strings.Contains(out.String(), c.want) {
			t.Errorf("%v: output missing %q:\n%s", c.args, c.want, out.String())
		}
	}
}

func TestRunUsageErrors(t *testing.T) {
	for _, args := range [][]string{{}, {"-format", "xml", "http://x"}, {"-fail-on", "urgent", "http://x"}} {
		var out, errOut bytes.Buffer
		if code := run(context.Background(), args, &out, &errOut); code != 2 {
			t.Errorf("%v: exit %d, want 2", args, code)
		}
	}
}
