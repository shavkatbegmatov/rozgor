// Package webui serves the embedded single-page application.
package webui

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
)

//go:embed all:dist
var embedded embed.FS

// Embedded returns the built SPA (the dist directory).
func Embedded() fs.FS {
	sub, err := fs.Sub(embedded, "dist")
	if err != nil {
		panic(err)
	}
	return sub
}

// notBuiltPage is served when dist/index.html is missing (backend-only builds).
const notBuiltPage = `<!doctype html>
<html lang="uz"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Roʻzgʻor</title></head>
<body style="font-family:system-ui,sans-serif;max-width:36rem;margin:3rem auto;padding:0 1rem">
<h1>Roʻzgʻor</h1>
<p>Veb-interfeys hali yigʻilmagan. API ishlayapti: <a href="/healthz">/healthz</a>.</p>
<p><code>rozgor-web</code> da <code>npm run build</code> bajaring va binarni qayta yigʻing.</p>
</body></html>
`

var contentTypes = map[string]string{
	".html":        "text/html; charset=utf-8",
	".js":          "text/javascript; charset=utf-8",
	".mjs":         "text/javascript; charset=utf-8",
	".css":         "text/css; charset=utf-8",
	".json":        "application/json",
	".map":         "application/json",
	".webmanifest": "application/manifest+json",
	".svg":         "image/svg+xml",
	".png":         "image/png",
	".jpg":         "image/jpeg",
	".webp":        "image/webp",
	".ico":         "image/x-icon",
	".woff2":       "font/woff2",
	".txt":         "text/plain; charset=utf-8",
}

// precompressed lists the encodings rozgor-web/scripts/precompress.mjs writes
// next to a file, best first. Serving them costs no CPU at request time.
var precompressed = []struct{ encoding, ext string }{
	{"br", ".br"},
	{"gzip", ".gz"},
}

type handler struct {
	fsys fs.FS
	// etags holds every file in fsys, so it doubles as the index of which
	// precompressed variants exist.
	etags map[string]string
}

// acceptsEncoding reports whether the request's Accept-Encoding allows enc.
func acceptsEncoding(r *http.Request, enc string) bool {
	for _, part := range strings.Split(r.Header.Get("Accept-Encoding"), ",") {
		name, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		if !strings.EqualFold(strings.TrimSpace(name), enc) {
			continue
		}
		q, isQ := strings.CutPrefix(strings.TrimSpace(params), "q=")
		// q=0, q=0.0, ... means "not acceptable".
		return !isQ || strings.Trim(q, "0.") != ""
	}
	return false
}

// isVariant reports whether name is a precompressed copy rather than a file of its own.
func isVariant(name string) bool {
	for _, v := range precompressed {
		if strings.HasSuffix(name, v.ext) {
			return true
		}
	}
	return false
}

// New returns the SPA handler for fsys:
//   - existing files are served; /assets/* as immutable, everything else
//     (index.html, /sw.js, /manifest.webmanifest) no-cache;
//   - unknown paths fall back to index.html (client-side routing), or to a
//     built-in page when the UI was not built — except a missing file with
//     an extension (/sw.js, /x.png), which is a real 404;
//   - /api/, /tg/ and /healthz are never answered with HTML: JSON 404.
func New(fsys fs.FS) http.Handler {
	h := &handler{fsys: fsys, etags: map[string]string{}}
	_ = fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if b, err := fs.ReadFile(fsys, p); err == nil {
			sum := sha256.Sum256(b)
			h.etags[p] = `"` + hex.EncodeToString(sum[:8]) + `"`
		}
		return nil
	})
	return h
}

func reserved(p string) bool {
	return p == "/api" || strings.HasPrefix(p, "/api/") ||
		p == "/tg" || strings.HasPrefix(p, "/tg/") ||
		p == "/healthz" || strings.HasPrefix(p, "/healthz/")
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if reserved(r.URL.Path) {
		httpx.WriteError(w, r, httpx.NotFound())
		return
	}
	if r.Method == http.MethodPost && r.URL.Path == ShareTargetPath {
		shareTarget(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		httpx.WriteError(w, r, &httpx.Error{Status: http.StatusMethodNotAllowed, Code: httpx.CodeBadRequest, Message: httpx.Message("method_not_allowed")})
		return
	}

	name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if name != "" && h.serveFile(w, r, name) {
		return
	}
	if strings.HasPrefix(name, "assets/") || hasExtension(name) {
		// A missing file (a hashed asset, /sw.js, /manifest.webmanifest, ...)
		// must not be answered with HTML: a browser would register the SPA's
		// index.html as the service worker or parse it as a script.
		http.NotFound(w, r)
		return
	}
	if h.serveFile(w, r, "index.html") {
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeContent(w, r, "index.html", time.Time{}, strings.NewReader(notBuiltPage))
}

// ShareTargetPath is the PWA's share target (the manifest's share_target,
// 6-bosqich). The service worker answers its POST; when no worker controls
// the page yet, the POST reaches the server with the shared bank text in its
// body. ShareLandingPath is the screen the user lands on.
const (
	ShareTargetPath  = "/share-target"
	ShareLandingPath = "/tx/bank"
)

// maxShareBody caps what is drained of a share-target body.
const maxShareBody = 64 << 10

// shareTarget answers a share-target POST that no service worker took with
// 303 See Other to the bank-message screen (GET), so the app opens and the user pastes
// the text again. The body is never parsed, kept or logged: at most
// maxShareBody bytes are drained (so the connection can be reused) and
// thrown away.
func shareTarget(w http.ResponseWriter, r *http.Request) {
	if r.Body != nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(r.Body, maxShareBody))
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Location", ShareLandingPath)
	w.WriteHeader(http.StatusSeeOther)
}

// hasExtension reports whether the last path segment names a file
// ("sw.js", "app.css.map"), not a client-side route ("households/5"). A
// leading dot alone (".gitkeep") is not an extension.
func hasExtension(name string) bool {
	base := path.Base(name)
	i := strings.LastIndexByte(base, '.')
	return i > 0 && i < len(base)-1
}

// serveFile serves name if it is a regular file and reports whether it did.
func (h *handler) serveFile(w http.ResponseWriter, r *http.Request, name string) bool {
	if strings.HasPrefix(path.Base(name), ".") { // e.g. dist/.gitkeep
		return false
	}
	if isVariant(name) { // only ever served through content negotiation
		return false
	}
	if st, err := fs.Stat(h.fsys, name); err != nil || st.IsDir() {
		return false
	}

	hdr := w.Header()
	ct, knownType := contentTypes[strings.ToLower(path.Ext(name))]
	serveName := name
	if knownType { // without a known type ServeContent would sniff compressed bytes
		for _, v := range precompressed {
			if _, ok := h.etags[name+v.ext]; !ok {
				continue
			}
			if hdr.Get("Vary") == "" {
				hdr.Set("Vary", "Accept-Encoding")
			}
			if acceptsEncoding(r, v.encoding) {
				serveName = name + v.ext
				hdr.Set("Content-Encoding", v.encoding)
				break
			}
		}
	}

	f, err := h.fsys.Open(serveName)
	if err != nil {
		hdr.Del("Vary")
		hdr.Del("Content-Encoding")
		return false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		hdr.Del("Vary")
		hdr.Del("Content-Encoding")
		return false
	}
	var rs io.ReadSeeker
	if s, ok := f.(io.ReadSeeker); ok {
		rs = s
	} else {
		b, err := io.ReadAll(f)
		if err != nil {
			return false
		}
		rs = bytes.NewReader(b)
	}
	if strings.HasPrefix(name, "assets/") {
		hdr.Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		hdr.Set("Cache-Control", "no-cache")
	}
	if knownType {
		hdr.Set("Content-Type", ct)
	}
	// Each encoding is a different representation, so it gets its own ETag.
	if et, ok := h.etags[serveName]; ok {
		hdr.Set("ETag", et)
	}
	http.ServeContent(w, r, name, st.ModTime(), rs)
	return true
}
