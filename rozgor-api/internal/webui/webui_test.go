package webui

import (
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func serve(fs fstest.MapFS, method, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	New(fs).ServeHTTP(w, httptest.NewRequest(method, path, nil))
	return w
}

func TestSPA(t *testing.T) {
	fs := fstest.MapFS{
		"index.html":           {Data: []byte("<!doctype html><title>app</title>")},
		"assets/app-abc.js":    {Data: []byte("console.log(1)")},
		"manifest.webmanifest": {Data: []byte("{}")},
	}

	w := serve(fs, "GET", "/assets/app-abc.js")
	if w.Code != 200 || w.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" ||
		!strings.HasPrefix(w.Header().Get("Content-Type"), "text/javascript") {
		t.Fatalf("asset: %d %v", w.Code, w.Header())
	}

	for _, p := range []string{"/", "/households/5", "/index.html"} {
		w = serve(fs, "GET", p)
		if w.Code != 200 || !strings.Contains(w.Body.String(), "<title>app</title>") || w.Header().Get("Cache-Control") != "no-cache" {
			t.Fatalf("%s: %d %v %q", p, w.Code, w.Header(), w.Body.String())
		}
	}

	if w = serve(fs, "GET", "/manifest.webmanifest"); w.Header().Get("Cache-Control") != "no-cache" || w.Header().Get("Content-Type") != "application/manifest+json" {
		t.Fatalf("manifest: %v", w.Header())
	}

	// ETag revalidation.
	et := serve(fs, "GET", "/").Header().Get("ETag")
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("If-None-Match", et)
	w = httptest.NewRecorder()
	New(fs).ServeHTTP(w, r)
	if et == "" || w.Code != 304 {
		t.Fatalf("etag %q revalidation: %d", et, w.Code)
	}

	if w = serve(fs, "GET", "/assets/missing.js"); w.Code != 404 {
		t.Fatalf("missing asset must 404, got %d", w.Code)
	}

	for _, p := range []string{"/api/v1/x", "/api", "/tg/x", "/healthz/x"} {
		w = serve(fs, "GET", p)
		if w.Code != 404 || !strings.Contains(w.Body.String(), `"not_found"`) || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
			t.Fatalf("%s: %d %q", p, w.Code, w.Body.String())
		}
	}

	if w = serve(fs, "POST", "/"); w.Code != 405 {
		t.Fatalf("POST: %d", w.Code)
	}
}

func TestPrecompressed(t *testing.T) {
	fs := fstest.MapFS{
		"index.html":           {Data: []byte("<!doctype html><title>app</title>")},
		"index.html.gz":        {Data: []byte("GZ-INDEX")},
		"assets/app-abc.js":    {Data: []byte("console.log(1)")},
		"assets/app-abc.js.br": {Data: []byte("BR-JS")},
		"assets/app-abc.js.gz": {Data: []byte("GZ-JS")},
		"assets/plain.css":     {Data: []byte("a{}")},
	}
	get := func(path, acceptEncoding string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		if acceptEncoding != "" {
			r.Header.Set("Accept-Encoding", acceptEncoding)
		}
		w := httptest.NewRecorder()
		New(fs).ServeHTTP(w, r)
		return w
	}

	cases := []struct {
		name, path, accept, wantEncoding, wantBody string
	}{
		{"brotli preferred", "/assets/app-abc.js", "gzip, deflate, br", "br", "BR-JS"},
		{"gzip when no brotli", "/assets/app-abc.js", "gzip, deflate", "gzip", "GZ-JS"},
		{"identity without header", "/assets/app-abc.js", "", "", "console.log(1)"},
		{"q=0 refuses an encoding", "/assets/app-abc.js", "br;q=0, gzip;q=0.0", "", "console.log(1)"},
		{"q value is honoured", "/assets/app-abc.js", "br;q=0, gzip;q=0.5", "gzip", "GZ-JS"},
		{"index falls back to gzip", "/", "br, gzip", "gzip", "GZ-INDEX"},
		{"spa route is negotiated too", "/households/5", "gzip", "gzip", "GZ-INDEX"},
		{"no variant, no encoding", "/assets/plain.css", "br, gzip", "", "a{}"},
	}
	for _, c := range cases {
		w := get(c.path, c.accept)
		if w.Code != 200 || w.Header().Get("Content-Encoding") != c.wantEncoding || w.Body.String() != c.wantBody {
			t.Errorf("%s: %d encoding=%q body=%q", c.name, w.Code, w.Header().Get("Content-Encoding"), w.Body.String())
		}
	}

	// The type and caching describe the original file, whatever the encoding.
	w := get("/assets/app-abc.js", "br")
	if !strings.HasPrefix(w.Header().Get("Content-Type"), "text/javascript") ||
		w.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" ||
		w.Header().Get("Vary") != "Accept-Encoding" {
		t.Fatalf("compressed asset headers: %v", w.Header())
	}
	// A cache must not hand the identity response to a client that asked for brotli.
	if get("/assets/app-abc.js", "").Header().Get("Vary") != "Accept-Encoding" {
		t.Fatal("identity response for a file with variants must still vary")
	}
	if get("/assets/plain.css", "br").Header().Get("Vary") != "" {
		t.Fatal("a file without variants must not vary")
	}
	if a, b := get("/assets/app-abc.js", "br").Header().Get("ETag"), get("/assets/app-abc.js", "").Header().Get("ETag"); a == "" || a == b {
		t.Fatalf("encodings must have distinct ETags: %q %q", a, b)
	}

	// Variants are not addressable on their own.
	if w = get("/assets/app-abc.js.gz", ""); w.Code != 404 {
		t.Fatalf("direct .gz request: %d", w.Code)
	}
	// 6-bosqich: a missing file with an extension is a real 404, never the app.
	if w = get("/index.html.gz", ""); w.Code != 404 || w.Header().Get("Content-Encoding") != "" || strings.Contains(w.Body.String(), "<title>app</title>") {
		t.Fatalf("direct root .gz must be 404: %d %v %q", w.Code, w.Header(), w.Body.String())
	}
}

// TestServiceWorker (6-bosqich, PWA): /sw.js and /manifest.webmanifest come
// from the build with their types and no-cache; a missing worker is a 404.
func TestServiceWorker(t *testing.T) {
	fs := fstest.MapFS{
		"index.html":           {Data: []byte("<!doctype html><title>app</title>")},
		"sw.js":                {Data: []byte("self.addEventListener('fetch', () => {})")},
		"sw.js.br":             {Data: []byte("BR-SW")},
		"manifest.webmanifest": {Data: []byte(`{"name":"Roʻzgʻor"}`)},
	}
	w := serve(fs, "GET", "/sw.js")
	if w.Code != 200 || w.Header().Get("Content-Type") != "text/javascript; charset=utf-8" ||
		w.Header().Get("Cache-Control") != "no-cache" || !strings.Contains(w.Body.String(), "addEventListener") {
		t.Fatalf("sw.js: %d %v %q", w.Code, w.Header(), w.Body.String())
	}
	r := httptest.NewRequest("GET", "/sw.js", nil)
	r.Header.Set("Accept-Encoding", "br")
	w = httptest.NewRecorder()
	New(fs).ServeHTTP(w, r)
	if w.Body.String() != "BR-SW" || w.Header().Get("Content-Encoding") != "br" || w.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("sw.js br: %v %q", w.Header(), w.Body.String())
	}
	w = serve(fs, "GET", "/manifest.webmanifest")
	if w.Code != 200 || w.Header().Get("Content-Type") != "application/manifest+json" || w.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("manifest: %d %v", w.Code, w.Header())
	}
	if w = serve(fs, "HEAD", "/sw.js"); w.Code != 200 {
		t.Fatalf("HEAD sw.js: %d", w.Code)
	}

	missing := fstest.MapFS{"index.html": {Data: []byte("<!doctype html><title>app</title>")}}
	for _, p := range []string{"/sw.js", "/manifest.webmanifest", "/icon-512.png", "/workbox-abc.js", "/a/b/c.css"} {
		w = serve(missing, "GET", p)
		if w.Code != 404 || strings.Contains(w.Body.String(), "<title>app</title>") || strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
			t.Fatalf("missing %s: %d %v %q", p, w.Code, w.Header(), w.Body.String())
		}
	}
	// Client-side routes still fall back to the app (no extension).
	for _, p := range []string{"/households/5", "/settings", "/tx/12/edit", "/.well-known"} {
		if w = serve(missing, "GET", p); w.Code != 200 || !strings.Contains(w.Body.String(), "<title>app</title>") {
			t.Fatalf("route %s: %d %q", p, w.Code, w.Body.String())
		}
	}
	// Without a build, the not-built page stays for routes, a worker is 404.
	if w = serve(fstest.MapFS{".gitkeep": {}}, "GET", "/sw.js"); w.Code != 404 {
		t.Fatalf("not built sw.js: %d", w.Code)
	}
}

func TestHasExtension(t *testing.T) {
	for name, want := range map[string]bool{
		"sw.js": true, "a/b.css": true, "x.tar.gz": true, "households/5": false, ".gitkeep": false, "a.": false, "": false, "a/.b": false,
	} {
		if hasExtension(name) != want {
			t.Errorf("hasExtension(%q) = %v", name, !want)
		}
	}
}

func TestNotBuilt(t *testing.T) {
	w := serve(fstest.MapFS{".gitkeep": {}}, "GET", "/anything")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "yigʻilmagan") || w.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("not-built page: %d %q", w.Code, w.Body.String())
	}
	if w = serve(fstest.MapFS{".gitkeep": {}}, "GET", "/.gitkeep"); !strings.Contains(w.Body.String(), "yigʻilmagan") {
		t.Fatal("dotfiles must not be served")
	}
}

func TestEmbeddedFSOpens(t *testing.T) {
	if Embedded() == nil {
		t.Fatal("embedded fs is nil")
	}
}

// TestShareTargetPost (6-bosqich): a share-target POST no service worker took
// is sent back to the page with 303; other non-GETs are refused as before.
func TestShareTargetPost(t *testing.T) {
	fs := fstest.MapFS{"index.html": {Data: []byte("<!doctype html><title>app</title>")}}
	r := httptest.NewRequest("POST", "/share-target", strings.NewReader("text=Oplata+MAXFIY+50000+UZS"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	New(fs).ServeHTTP(w, r)
	if w.Code != 303 || w.Header().Get("Location") != "/tx/bank" || w.Header().Get("Cache-Control") != "no-store" ||
		strings.Contains(w.Body.String(), "MAXFIY") {
		t.Fatalf("share target: %d %v %q", w.Code, w.Header(), w.Body.String())
	}
	for _, c := range []struct{ method, path string }{{"POST", "/share-target/"}, {"POST", "/tx/bank"}, {"PUT", "/share-target"}, {"POST", "/"}} {
		if w := serve(fs, c.method, c.path); w.Code != 405 {
			t.Fatalf("%s %s: %d", c.method, c.path, w.Code)
		}
	}
}
