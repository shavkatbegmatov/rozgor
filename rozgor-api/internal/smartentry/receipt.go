package smartentry

import (
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

// MaxReceiptText bounds the QR text ParseReceipt reads (the contract's maxLength).
const MaxReceiptText = 600

// ReceiptHost is the only host a receipt link may have.
const ReceiptHost = "ofd.soliq.uz"

// Receipt link paths: /check (the usual one) and /epi (the vendor
// documentation's second form, kept in the reference as a ":epi" suffix).
const (
	pathCheck = "/check"
	pathEPI   = "/epi"
	epiSuffix = ":epi"
)

// tashkent is the zone of a receipt's time (UTC+5, no daylight saving time
// since 1992). A fixed zone keeps parsing independent of the tz database.
var tashkent = time.FixedZone("Asia/Tashkent", 5*3600)

// Receipt is what ParseReceipt reads from a fiscal receipt's QR code. The
// QR code carries no amount (s is the fiscal sign): the user enters the sum.
type Receipt struct {
	Terminal   string    // t: the fiscal terminal (letters and digits, 1–40)
	Number     string    // r: the receipt's sequence number (digits, 1–20)
	Stamp      string    // c: YYYYMMDDHHMMSS, Tashkent time
	Sign       string    // s: the fiscal sign (digits, 1–20)
	EPI        bool      // the link was /epi (else /check)
	OccurredAt time.Time // c as an instant (UTC)
	Currency   string    // always UZS
	// URL is rebuilt from the parsed parts (never the input text): it opens
	// the receipt on the tax site. It equals ReceiptURL(Ref()).
	URL string
}

// Ref is the receipt's identifier in the ledger:
// <terminal>:<number>:<stamp>:<sign>, with ":epi" for an /epi link.
func (r Receipt) Ref() string {
	ref := r.Terminal + ":" + r.Number + ":" + r.Stamp + ":" + r.Sign
	if r.EPI {
		ref += epiSuffix
	}
	return ref
}

// ParseRef splits a receipt reference (the form of transactions.receipt_ref);
// ok is false for anything else.
func ParseRef(ref string) (Receipt, bool) {
	epi := strings.HasSuffix(ref, epiSuffix)
	parts := strings.Split(strings.TrimSuffix(ref, epiSuffix), ":")
	if len(parts) != 4 || !allASCII(parts[0], 1, 40, isAlnumByte) || !allASCII(parts[1], 1, 20, isDigitByte) ||
		!allASCII(parts[2], 14, 14, isDigitByte) || !allASCII(parts[3], 1, 20, isDigitByte) {
		return Receipt{}, false
	}
	at, ok := stamp(parts[2])
	if !ok {
		return Receipt{}, false
	}
	r := Receipt{Terminal: parts[0], Number: parts[1], Stamp: parts[2], Sign: parts[3], EPI: epi, OccurredAt: at, Currency: "UZS"}
	r.URL = r.link()
	return r, true
}

// ReceiptURL rebuilds the tax site's link of a stored reference on the fixed
// host; ok is false when ref is not a valid reference.
func ReceiptURL(ref string) (string, bool) {
	r, ok := ParseRef(ref)
	return r.URL, ok
}

func (r Receipt) link() string {
	path := pathCheck
	if r.EPI {
		path = pathEPI
	}
	u := url.URL{Scheme: "https", Host: ReceiptHost, Path: path,
		RawQuery: "t=" + r.Terminal + "&r=" + r.Number + "&c=" + r.Stamp + "&s=" + r.Sign}
	return u.String()
}

// ParseReceipt reads the QR code of a fiscal receipt: an https link to
// exactly ofd.soliq.uz (no user info, no port, no fragment) with the path
// /check or /epi and the parameters t, r, c and s, each exactly once (other
// parameters are ignored). ok is false for anything else. No amount is read:
// the QR code has none.
func ParseReceipt(text string) (Receipt, bool) {
	text = strings.TrimSpace(text)
	if text == "" || !utf8.ValidString(text) || utf8.RuneCountInString(text) > MaxReceiptText {
		return Receipt{}, false
	}
	for _, r := range text {
		if r <= ' ' || r == 0x7f || r > 0x7e {
			return Receipt{}, false // a URL in a QR code is printable ASCII
		}
	}
	u, err := url.Parse(text)
	if err != nil || u.Scheme != "https" || u.Opaque != "" || u.User != nil || u.Host != ReceiptHost ||
		u.Port() != "" || u.Fragment != "" || u.RawFragment != "" || strings.Contains(text, "#") ||
		u.RawPath != "" || (u.Path != pathCheck && u.Path != pathEPI) {
		return Receipt{}, false
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return Receipt{}, false
	}
	one := func(k string) string {
		if v := q[k]; len(v) == 1 {
			return v[0]
		}
		return ""
	}
	t, r, c, s := one("t"), one("r"), one("c"), one("s")
	ref := t + ":" + r + ":" + c + ":" + s
	if u.Path == pathEPI {
		ref += epiSuffix
	}
	return ParseRef(ref)
}

func isDigitByte(c byte) bool { return c >= '0' && c <= '9' }
func isAlnumByte(c byte) bool {
	return isDigitByte(c) || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func allASCII(s string, minLen, maxLen int, ok func(byte) bool) bool {
	if len(s) < minLen || len(s) > maxLen {
		return false
	}
	for i := 0; i < len(s); i++ {
		if !ok(s[i]) {
			return false
		}
	}
	return true
}

// stamp reads YYYYMMDDHHMMSS in Tashkent time; the date must exist.
func stamp(c string) (time.Time, bool) {
	y, mo, d := digits(c[0:4]), digits(c[4:6]), digits(c[6:8])
	h, mi, s := digits(c[8:10]), digits(c[10:12]), digits(c[12:14])
	if !validDate(y, mo, d) || h > 23 || mi > 59 || s > 59 {
		return time.Time{}, false
	}
	return time.Date(y, time.Month(mo), d, h, mi, s, 0, tashkent).UTC(), true
}
