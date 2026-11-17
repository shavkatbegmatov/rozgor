// Package receiptfetch asks the tax system for one fiscal receipt's content
// (its total and lines) when a user asks for it while recording the receipt.
// It is the application's only request to an outside service on a user's
// behalf, so it is deliberately narrow:
//
//   - only the configured https URL (RECEIPT_FETCH_URL) is called; a redirect
//     is followed only to the same host over https, at most twice;
//   - the request carries only the receipt's own parts (terminal, number,
//     time, fiscal sign), never anything about the user or the household;
//   - one request is bounded by DefaultTimeout and DefaultMaxBody, each user
//     by a token bucket, and the whole process by MaxConcurrent requests in
//     flight and a token bucket of its own (so many accounts together cannot
//     drive the tax system from the server's address); a request refused by
//     a process-wide limit spends none of the user's tokens;
//   - nothing of the answer, the receipt or the URL's query is logged or
//     stored: only the parsed fields reach the caller (smartentry), and a
//     failure is logged as a category ("status 403", "timeout").
//
// It never runs in the background: the ledger calls Fetch from the user's
// request and the user still reviews and saves the draft.
package receiptfetch

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/smartentry"
)

// Limits (Options may tighten them in tests).
const (
	DefaultTimeout       = 10 * time.Second
	DefaultMaxBody       = 512 << 10 // a 500-line receipt's answer is about 400 KB
	DefaultPerMinute     = 1         // after the burst, one receipt a minute per user
	DefaultBurst         = 10        // a day's receipts entered in one sitting
	DefaultMaxConcurrent = 4         // requests in flight for the whole process (memory)
	DefaultAllPerMinute  = 60        // the whole process: one request a second on average…
	DefaultAllBurst      = 5         // …with at most five at once
	maxRedirects         = 2
	maxUsers             = 10000 // users tracked by the limiter (a few hundred KB at most)
)

// Errors of Fetch, besides smartentry's ErrPageUnreadable, ErrPageMismatch
// and ErrPageRefund. None of them carries the receipt, the URL or the answer.
var (
	// ErrDisabled: no RECEIPT_FETCH_URL (a nil *Fetcher).
	ErrDisabled = errors.New("receiptfetch: disabled")
	// ErrUnavailable: no usable answer — the network, a timeout, a status
	// other than 2xx, a body over the limit, a refused redirect.
	ErrUnavailable = errors.New("receiptfetch: the tax system gave no usable answer")
)

// LimitError: the user asked too often (or the process has MaxConcurrent
// requests in flight); RetryAfter is when to try again.
type LimitError struct{ RetryAfter time.Duration }

func (e *LimitError) Error() string { return "receiptfetch: rate limited" }

// Options tune a Fetcher; the zero value is the production setting.
type Options struct {
	Client        *http.Client     // nil: a client of its own with Timeout
	Timeout       time.Duration    // 0: DefaultTimeout
	MaxBody       int64            // 0: DefaultMaxBody
	PerMinute     int              // 0: DefaultPerMinute
	Burst         int              // 0: DefaultBurst
	MaxConcurrent int              // 0: DefaultMaxConcurrent
	AllPerMinute  int              // 0: DefaultAllPerMinute (process-wide)
	AllBurst      int              // 0: DefaultAllBurst (process-wide)
	Now           func() time.Time // nil: time.Now
	Log           *slog.Logger     // nil: slog.Default()
}

// Fetcher calls the configured endpoint. A nil *Fetcher is disabled.
type Fetcher struct {
	endpoint *url.URL
	client   *http.Client
	maxBody  int64
	limit    *limiter // per user
	all      *limiter // the whole process (one key)
	inFlight chan struct{}
	log      *slog.Logger
}

// New returns the fetcher for rawURL, or nil (disabled) when it is empty.
// The URL must be absolute https without user info, query or fragment.
func New(rawURL string, o Options) (*Fetcher, error) {
	if rawURL == "" {
		return nil, nil
	}
	u, err := CheckURL(rawURL)
	if err != nil {
		return nil, err
	}
	timeout := o.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	client := o.Client
	if client == nil {
		client = &http.Client{Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			DialContext:           (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
			TLSHandshakeTimeout:   5 * time.Second,
			ResponseHeaderTimeout: timeout,
			MaxIdleConns:          1,
			IdleConnTimeout:       30 * time.Second,
			ForceAttemptHTTP2:     true,
		}}
	}
	c := *client // the caller's client keeps its own settings
	c.Timeout = timeout
	c.CheckRedirect = sameHostRedirect
	c.Jar = nil
	f := &Fetcher{endpoint: u, client: &c, maxBody: o.MaxBody, log: o.Log}
	if f.maxBody <= 0 {
		f.maxBody = DefaultMaxBody
	}
	perMinute, burst, conc := o.PerMinute, o.Burst, o.MaxConcurrent
	if perMinute <= 0 {
		perMinute = DefaultPerMinute
	}
	if burst <= 0 {
		burst = DefaultBurst
	}
	if conc <= 0 {
		conc = DefaultMaxConcurrent
	}
	allPerMinute, allBurst := o.AllPerMinute, o.AllBurst
	if allPerMinute <= 0 {
		allPerMinute = DefaultAllPerMinute
	}
	if allBurst <= 0 {
		allBurst = DefaultAllBurst
	}
	f.limit = newLimiter(perMinute, burst, maxUsers, o.Now)
	f.all = newLimiter(allPerMinute, allBurst, 1, o.Now)
	f.inFlight = make(chan struct{}, conc)
	if f.log == nil {
		f.log = slog.Default()
	}
	return f, nil
}

// CheckURL validates RECEIPT_FETCH_URL (config uses it too).
func CheckURL(rawURL string) (*url.URL, error) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery ||
		u.Fragment != "" || u.Opaque != "" || strings.ContainsAny(rawURL, " \t\r\n") {
		return nil, errors.New("RECEIPT_FETCH_URL must be an absolute https URL without user info, query or fragment")
	}
	return u, nil
}

// Enabled reports whether receipts can be fetched (nil-safe).
func (f *Fetcher) Enabled() bool { return f != nil }

// Host is the only host the fetcher talks to ("" when disabled).
func (f *Fetcher) Host() string {
	if f == nil {
		return ""
	}
	return f.endpoint.Host
}

// request is the body the tax system's web client sends for a receipt link
// (paymentType CHECK for /check, CHECK_EPI for /epi).
type request struct {
	TerminalID  string `json:"terminalId"`
	PaymentNo   string `json:"paymentNo"`
	PaymentDate string `json:"paymentDate"`
	FiscalSign  string `json:"fiscalSign"`
	PaymentType string `json:"paymentType"`
}

// Fetch asks for receipt r on userID's behalf and parses the answer.
func (f *Fetcher) Fetch(ctx context.Context, userID int64, r smartentry.Receipt) (smartentry.ReceiptPage, error) {
	if f == nil {
		return smartentry.ReceiptPage{}, ErrDisabled
	}
	// The process-wide slot first: a request refused for being busy costs
	// the user nothing.
	select {
	case f.inFlight <- struct{}{}:
		defer func() { <-f.inFlight }()
	default:
		return smartentry.ReceiptPage{}, &LimitError{RetryAfter: 5 * time.Second}
	}
	if ok, wait := f.limit.allow(userID); !ok {
		return smartentry.ReceiptPage{}, &LimitError{RetryAfter: wait}
	}
	if ok, wait := f.all.allow(0); !ok {
		f.limit.refund(userID) // refused for everybody's requests, not this user's
		return smartentry.ReceiptPage{}, &LimitError{RetryAfter: wait}
	}
	body, err := f.post(ctx, r)
	if err != nil {
		return smartentry.ReceiptPage{}, err
	}
	page, err := smartentry.ParseReceiptPayment(body, r)
	if err != nil {
		f.log.WarnContext(ctx, "receipt fetch: answer not read", "host", f.endpoint.Host, "reason", reasonOf(err))
	}
	return page, err
}

func (f *Fetcher) post(ctx context.Context, r smartentry.Receipt) ([]byte, error) {
	typ := "CHECK"
	if r.EPI {
		typ = "CHECK_EPI"
	}
	payload, _ := json.Marshal(request{TerminalID: r.Terminal, PaymentNo: r.Number, PaymentDate: r.Stamp, FiscalSign: r.Sign, PaymentType: typ})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, f.endpoint.String(), bytes.NewReader(payload))
	if err != nil {
		return nil, f.unavailable(ctx, "request")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "rozgor-receipt/1")
	res, err := f.client.Do(req)
	if err != nil {
		// The error's text names the URL; only its kind is logged.
		return nil, f.unavailable(ctx, transportReason(err))
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode > 299 {
		_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
		return nil, f.unavailable(ctx, "status "+strconv.Itoa(res.StatusCode))
	}
	if res.ContentLength > f.maxBody {
		return nil, f.unavailable(ctx, "too large")
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, f.maxBody+1))
	if err != nil {
		return nil, f.unavailable(ctx, transportReason(err))
	}
	if int64(len(body)) > f.maxBody {
		return nil, f.unavailable(ctx, "too large")
	}
	return body, nil
}

func (f *Fetcher) unavailable(ctx context.Context, reason string) error {
	f.log.WarnContext(ctx, "receipt fetch failed", "host", f.endpoint.Host, "reason", reason)
	return ErrUnavailable
}

// errRedirect marks a refused redirect (see sameHostRedirect).
var errRedirect = errors.New("receiptfetch: redirect refused")

// sameHostRedirect follows a redirect only to the configured host over
// https, at most maxRedirects times.
func sameHostRedirect(req *http.Request, via []*http.Request) error {
	if len(via) > maxRedirects {
		return errRedirect
	}
	if req.URL.Scheme != "https" || !strings.EqualFold(req.URL.Host, via[0].URL.Host) {
		return errRedirect
	}
	return nil
}

// transportReason classifies a client error without its text.
func transportReason(err error) string {
	var ne net.Error
	switch {
	case errors.Is(err, errRedirect):
		return "redirect refused"
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &ne) && ne.Timeout():
		return "timeout"
	}
	return "network"
}

func reasonOf(err error) string {
	switch {
	case errors.Is(err, smartentry.ErrPageMismatch):
		return "another receipt"
	case errors.Is(err, smartentry.ErrPageRefund):
		return "refund"
	case errors.Is(err, smartentry.ErrPageNotSale):
		return "not a sale"
	}
	return "unreadable"
}

// String keeps a printed Fetcher to its host.
func (f *Fetcher) String() string { return fmt.Sprintf("receiptfetch(%s)", f.Host()) }
