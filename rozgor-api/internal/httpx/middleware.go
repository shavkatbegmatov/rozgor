package httpx

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"runtime/debug"
	"strings"
	"time"
)

type ctxKey int

const (
	keyRequestID ctxKey = iota
	keyClientIP
)

// Middleware wraps a handler.
type Middleware func(http.Handler) http.Handler

// Chain applies mws so that the first one is the outermost.
func Chain(h http.Handler, mws ...Middleware) http.Handler {
	for i := len(mws) - 1; i >= 0; i-- {
		h = mws[i](h)
	}
	return h
}

// RequestID returns the request id stored by the RequestIDs middleware.
func RequestID(ctx context.Context) string {
	s, _ := ctx.Value(keyRequestID).(string)
	return s
}

// ClientIP returns the client address resolved by the ClientIPs middleware.
func ClientIP(r *http.Request) netip.Addr {
	if a, ok := r.Context().Value(keyClientIP).(netip.Addr); ok {
		return a
	}
	return remoteAddr(r)
}

// RequestIDs accepts a sane incoming X-Request-ID or generates one, and echoes it.
func RequestIDs(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-ID")
		if !saneRequestID(id) {
			var b [8]byte
			_, _ = rand.Read(b[:])
			id = hex.EncodeToString(b[:])
		}
		w.Header().Set("X-Request-ID", id)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), keyRequestID, id)))
	})
}

func saneRequestID(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.') {
			return false
		}
	}
	return true
}

// ClientIPs resolves the client address once per request. With trustProxy the
// rightmost X-Forwarded-For entry (the one appended by our own proxy) is used.
func ClientIPs(trustProxy bool) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ip := remoteAddr(r)
			if trustProxy {
				if xff := r.Header.Values("X-Forwarded-For"); len(xff) > 0 {
					last := xff[len(xff)-1]
					if i := strings.LastIndexByte(last, ','); i >= 0 {
						last = last[i+1:]
					}
					if a, err := netip.ParseAddr(strings.TrimSpace(last)); err == nil {
						ip = a.Unmap()
					}
				}
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), keyClientIP, ip)))
		})
	}
}

func remoteAddr(r *http.Request) netip.Addr {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	a, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}
	}
	return a.Unmap()
}

// statusWriter records the status code and bytes written.
type statusWriter struct {
	http.ResponseWriter
	status int
	bytes  int
}

func (w *statusWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	n, err := w.ResponseWriter.Write(b)
	w.bytes += n
	return n, err
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// AccessLog logs one line per request. Health checks are logged at debug level.
func AccessLog(log *slog.Logger) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			sw := &statusWriter{ResponseWriter: w}
			next.ServeHTTP(sw, r)
			if sw.status == 0 {
				sw.status = http.StatusOK
			}
			level := slog.LevelInfo
			switch {
			case r.URL.Path == "/healthz" && sw.status == http.StatusOK:
				level = slog.LevelDebug
			case sw.status >= 500:
				level = slog.LevelError
			}
			log.LogAttrs(r.Context(), level, "http",
				slog.String("method", r.Method),
				slog.String("path", r.URL.Path),
				slog.Int("status", sw.status),
				slog.Int("bytes", sw.bytes),
				slog.Duration("duration", time.Since(start)),
				slog.String("ip", ClientIP(r).String()),
				slog.String("request_id", RequestID(r.Context())),
			)
		})
	}
}

// Recover turns a panic into a logged 500 internal error.
func Recover(log *slog.Logger) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if v := recover(); v != nil {
					if v == http.ErrAbortHandler {
						panic(v)
					}
					log.ErrorContext(r.Context(), "panic", "value", v,
						"request_id", RequestID(r.Context()), "stack", string(debug.Stack()))
					WriteError(w, r, E(http.StatusInternalServerError, CodeInternal))
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}

// BodyLimit caps request bodies at MaxBodyBytes.
func BodyLimit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body != nil {
			r.Body = &limitedBody{ReadCloser: http.MaxBytesReader(w, r.Body, MaxBodyBytes), raw: r.Body}
		}
		next.ServeHTTP(w, r)
	})
}

// limitedBody is a body under BodyLimit's cap. It keeps the uncapped body so
// that LargeBody can give one route a larger cap instead of stacking a second
// reader on top of the first (whose cap would still apply).
type limitedBody struct {
	io.ReadCloser
	raw io.ReadCloser
}

// LargeBody caps the request body of one route at n bytes instead of
// MaxBodyBytes: for a bulk request whose legitimate size exceeds the general
// cap. The cap still applies (n bounds what the route accepts); without
// BodyLimit in front the body is capped at n as well.
func LargeBody(n int64, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Body != nil {
			raw := r.Body
			if lb, ok := raw.(*limitedBody); ok {
				raw = lb.raw
			}
			r.Body = http.MaxBytesReader(w, raw, n)
		}
		h(w, r)
	}
}

// ContentSecurityPolicy is the single CSP of the application.
const ContentSecurityPolicy = "default-src 'self'; " +
	"script-src 'self' https://telegram.org; " +
	"style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data: https://t.me https://*.telegram.org; " +
	"connect-src 'self'; " +
	// 6-bosqich (PWA): the app's own service worker (/sw.js) and manifest.
	"worker-src 'self'; " +
	"manifest-src 'self'; " +
	"frame-ancestors 'self' https://web.telegram.org https://*.telegram.org; " +
	"base-uri 'self'; " +
	"form-action 'self'"

// SecurityHeaders sets the security headers of every response. X-Frame-Options
// is deliberately absent: the Mini App is framed by web.telegram.org, which
// frame-ancestors allows.
func SecurityHeaders(production bool) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Set("Content-Security-Policy", ContentSecurityPolicy)
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
			h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=()")
			h.Set("Cross-Origin-Resource-Policy", "same-origin")
			if production {
				h.Set("Strict-Transport-Security", "max-age=31536000")
			}
			next.ServeHTTP(w, r)
		})
	}
}

// NoStore marks API responses as uncacheable.
func NoStore(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// JSONFallback serves mux, turning its built-in plain-text 404/405 responses
// (unknown path or method) into contract-format JSON errors.
func JSONFallback(mux *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, pattern := mux.Handler(r); pattern == "" {
			mux.ServeHTTP(&jsonErrorWriter{ResponseWriter: w, r: r}, r)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

type jsonErrorWriter struct {
	http.ResponseWriter
	r           *http.Request
	written     bool
	passthrough bool
}

func (w *jsonErrorWriter) WriteHeader(code int) {
	if w.written {
		return
	}
	w.written = true
	switch {
	case code == http.StatusMethodNotAllowed:
		// The contract has no dedicated code; bad_request with status 405.
		WriteError(w.ResponseWriter, w.r, &Error{Status: code, Code: CodeBadRequest, Message: Message("method_not_allowed")})
	case code >= 400:
		WriteError(w.ResponseWriter, w.r, NotFound())
	default:
		// Redirects (e.g. path cleaning) pass through untouched.
		w.passthrough = true
		w.ResponseWriter.WriteHeader(code)
	}
}

func (w *jsonErrorWriter) Write(b []byte) (int, error) {
	if !w.written {
		w.WriteHeader(http.StatusOK)
	}
	if w.passthrough {
		return w.ResponseWriter.Write(b)
	}
	return len(b), nil
}
