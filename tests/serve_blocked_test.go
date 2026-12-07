//go:build !wasm

package sitec_test

import (
	"testing"

	"webtyp.com/router/backend/mock"
	"webtyp.com/sitec"
	"webtyp.com/sitec/serve"
)

// blockedFS holds a stylesheet but reports it blocked, as the dev server does
// while SSR extraction does not compile.
type blockedFS struct {
	sitec.FS
	url, reason string
}

func (f blockedFS) Blocked(url string) (string, bool) { return f.reason, url == f.url }

func TestServe_BlockedFileIs503WithReason(t *testing.T) {
	fs := sitec.NewMemFS()
	if err := fs.Write("/style.css", []byte(""), "text/css"); err != nil {
		t.Fatal(err)
	}
	if err := fs.Write("/other.css", []byte("a{}"), "text/css"); err != nil {
		t.Fatal(err)
	}
	r := &mock.Router{}
	serve.RegisterRoutes(r, blockedFS{FS: fs, url: "/style.css", reason: "go build output"})

	ctx := &mock.Context{InPath: "/style.css", InMethod: "GET"}
	r.Invoke("GET", "/style.css", ctx)
	if ctx.Status != 503 || string(ctx.ResponseBody()) != "go build output" {
		t.Fatalf("blocked file: status %d body %q, want 503 with the reason", ctx.Status, ctx.ResponseBody())
	}

	other := &mock.Context{InPath: "/other.css", InMethod: "GET"}
	r.Invoke("GET", "/other.css", other)
	if string(other.ResponseBody()) != "a{}" {
		t.Fatalf("a file that is not blocked must be served as is, got status %d body %q", other.Status, other.ResponseBody())
	}
}
