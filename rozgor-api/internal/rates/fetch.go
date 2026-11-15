package rates

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// HTTPFetcher limits.
const (
	DefaultMaxBody = 1 << 20 // the bank's full list is about 40 KB
	DefaultTimeout = 15 * time.Second
	MaxEntries     = 500
	// A response dated more than MaxAge before or MaxAhead after today is
	// not believed.
	MaxAge   = 31 * 24 * time.Hour
	MaxAhead = 7 * 24 * time.Hour
)

// HTTPFetcher reads the Central Bank's JSON: an array of objects with (among
// fields it ignores) "Ccy" (ISO code), "Rate" (soʻm for Nominal units, a
// decimal string like "12734.56"), "Nominal" (a positive integer, as a
// string or a number) and "Date" (DD.MM.YYYY).
type HTTPFetcher struct {
	URL     string
	Client  *http.Client     // nil: a client with DefaultTimeout
	MaxBody int64            // 0: DefaultMaxBody
	Now     func() time.Time // nil: time.Now
}

// Fetch implements Fetcher.
func (f *HTTPFetcher) Fetch(ctx context.Context, want map[string]bool) (Snapshot, error) {
	client := f.Client
	if client == nil {
		client = &http.Client{Timeout: DefaultTimeout}
	}
	if client.CheckRedirect == nil {
		c := *client // the caller's client keeps its own policy
		c.CheckRedirect = sameHostRedirect
		client = &c
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.URL, nil)
	if err != nil {
		return Snapshot{}, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "rozgor-rates/1")
	res, err := client.Do(req)
	if err != nil {
		return Snapshot{}, fmt.Errorf("rates: fetch: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
		return Snapshot{}, fmt.Errorf("rates: fetch: status %d", res.StatusCode)
	}
	max := f.MaxBody
	if max <= 0 {
		max = DefaultMaxBody
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, max+1))
	if err != nil {
		return Snapshot{}, fmt.Errorf("rates: read: %w", err)
	}
	if int64(len(body)) > max {
		return Snapshot{}, invalid("body larger than %d bytes", max)
	}
	now := time.Now
	if f.Now != nil {
		now = f.Now
	}
	return Parse(body, want, now())
}

// sameHostRedirect follows a redirect only to the same host over https
// (the bank moving a path), at most twice: never to another host, another
// port or a plain-http URL — the response is believed, so it must come from
// the configured source.
func sameHostRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 3 {
		return errors.New("rates: too many redirects")
	}
	first := via[0].URL
	if req.URL.Scheme != "https" || !strings.EqualFold(req.URL.Host, first.Host) {
		return fmt.Errorf("rates: redirect to %s://%s refused", req.URL.Scheme, req.URL.Host)
	}
	return nil
}

type entry struct {
	Ccy     *string         `json:"Ccy"`
	Rate    *string         `json:"Rate"`
	Nominal json.RawMessage `json:"Nominal"`
	Date    *string         `json:"Date"`
}

func nominal(raw json.RawMessage) (int64, bool) {
	var s string
	if len(raw) > 0 && raw[0] == '"' {
		if json.Unmarshal(raw, &s) != nil {
			return 0, false
		}
	} else {
		s = string(raw)
	}
	if !nominalRe.MatchString(s) {
		return 0, false
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n > MaxNominal {
		return 0, false
	}
	return n, true
}

// Parse validates a response body and returns the rates of the wanted
// currencies (now: the time of the fetch, for the date's plausibility, read
// in Asia/Tashkent). Every entry must have a well-formed Ccy and the right
// JSON types; a wanted currency must also have a valid rate, nominal and
// date, all wanted entries must share one date, and USD must be among them.
// Any violation rejects the whole response (ErrInvalid).
func Parse(body []byte, want map[string]bool, now time.Time) (Snapshot, error) {
	dec := json.NewDecoder(bytes.NewReader(body))
	var entries []entry
	if err := dec.Decode(&entries); err != nil {
		return Snapshot{}, invalid("not an array of rate objects: %v", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return Snapshot{}, invalid("trailing data")
	}
	if len(entries) == 0 || len(entries) > MaxEntries {
		return Snapshot{}, invalid("%d entries", len(entries))
	}
	out := Snapshot{Rates: map[string]Decimal{}}
	seen := map[string]bool{}
	var date string
	today := civil(now.In(tashkent()))
	for i, e := range entries {
		if e.Ccy == nil || !ccyRe.MatchString(*e.Ccy) {
			return Snapshot{}, invalid("entry %d: bad Ccy", i)
		}
		ccy := *e.Ccy
		if seen[ccy] {
			return Snapshot{}, invalid("entry %d: duplicate %s", i, ccy)
		}
		seen[ccy] = true
		if !want[ccy] || ccy == "UZS" {
			continue
		}
		if e.Rate == nil || !rateRe.MatchString(*e.Rate) {
			return Snapshot{}, invalid("%s: bad Rate", ccy)
		}
		n, ok := nominal(e.Nominal)
		if !ok {
			return Snapshot{}, invalid("%s: bad Nominal", ccy)
		}
		v, ok := perUnit(*e.Rate, n)
		if !ok {
			return Snapshot{}, invalid("%s: implausible rate %s per %d", ccy, *e.Rate, n)
		}
		if e.Date == nil {
			return Snapshot{}, invalid("%s: no Date", ccy)
		}
		if date == "" {
			d, err := time.Parse("02.01.2006", *e.Date)
			if err != nil {
				return Snapshot{}, invalid("%s: bad Date", ccy)
			}
			if d.Before(today.Add(-MaxAge)) || d.After(today.Add(MaxAhead)) {
				return Snapshot{}, invalid("%s: implausible Date %s", ccy, *e.Date)
			}
			date, out.Date = *e.Date, d
		} else if *e.Date != date {
			return Snapshot{}, invalid("%s: Date %s differs from %s", ccy, *e.Date, date)
		}
		out.Rates[ccy] = v
	}
	if _, ok := out.Rates["USD"]; !ok {
		return Snapshot{}, invalid("no USD rate")
	}
	return out, nil
}

func civil(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func tashkent() *time.Location {
	if loc, err := time.LoadLocation("Asia/Tashkent"); err == nil {
		return loc
	}
	return time.FixedZone("UTC+5", 5*3600)
}
