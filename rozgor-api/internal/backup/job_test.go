package backup

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"strings"
	"testing"
	"time"
)

// tz returns a time in Asia/Tashkent.
func tz(y int, m time.Month, d, h, min int) time.Time {
	return time.Date(y, m, d, h, min, 0, 0, tashkent())
}

func TestBoundary(t *testing.T) {
	for _, c := range []struct{ now, want time.Time }{
		{tz(2026, 11, 17, 2, 59), tz(2026, 11, 16, 3, 0)},
		{tz(2026, 11, 17, 3, 0), tz(2026, 11, 17, 3, 0)},
		{tz(2026, 11, 17, 23, 0), tz(2026, 11, 17, 3, 0)},
		{tz(2026, 12, 1, 0, 30), tz(2026, 11, 30, 3, 0)},                         // month edge
		{tz(2027, 1, 1, 1, 0), tz(2026, 12, 31, 3, 0)},                           // year edge
		{time.Date(2026, 11, 16, 22, 0, 0, 0, time.UTC), tz(2026, 11, 17, 3, 0)}, // UTC input
	} {
		if got := Boundary(c.now); !got.Equal(c.want) {
			t.Errorf("Boundary(%v) = %v, want %v", c.now, got, c.want)
		}
	}
	if got := FileName(time.Date(2026, 11, 16, 22, 5, 0, 0, time.UTC)); got != "rozgor-20261117-0305.sql.gz.enc" {
		t.Errorf("FileName: %s", got)
	}
	for f, want := range map[int]time.Duration{0: time.Minute, 1: time.Minute, 2: 2 * time.Minute, 3: 4 * time.Minute, 6: 32 * time.Minute, 7: time.Hour, 30: time.Hour} {
		if got := Backoff(f); got != want {
			t.Errorf("Backoff(%d) = %v", f, got)
		}
	}
}

// fakeSender records the uploaded files: each one as uploaded (raw, names,
// parts) and each backup decrypted and gunzipped (files) — a whole file at
// once, a backup in parts when its summary comes, from its parts joined.
type fakeSender struct {
	ready      bool
	err        error // returned after the file was written
	partsErr   error // returned by SendBackupParts
	files      []string
	names      []string
	parts      []int
	raw        [][]byte
	summaries  []string // "name n"
	notices    []Reason
	writeErr   error // the last error of f.Write
	writeCalls int
	failPart   int // this part's upload fails before writing
}

func (s *fakeSender) Enabled() bool { return s.ready }

func (s *fakeSender) SendBackup(ctx context.Context, chatID int64, f File) error {
	if s.failPart != 0 && f.Part == s.failPart {
		return errors.New("connection reset")
	}
	var buf bytes.Buffer
	s.writeCalls++
	if err := f.Write(ctx, &buf); err != nil {
		s.writeErr = err
		return err
	}
	if s.err != nil {
		return s.err
	}
	s.names = append(s.names, f.Name)
	s.parts = append(s.parts, f.Part)
	s.raw = append(s.raw, buf.Bytes())
	if f.Part != 0 {
		return nil
	}
	text, err := open(buf.Bytes())
	if err != nil {
		return err
	}
	s.files = append(s.files, text)
	return nil
}

func (s *fakeSender) SendBackupParts(ctx context.Context, chatID int64, takenAt time.Time, name string, n int) error {
	s.summaries = append(s.summaries, fmt.Sprintf("%s %d", name, n))
	if n > len(s.raw) {
		return fmt.Errorf("summary of %d parts, %d files sent", n, len(s.raw))
	}
	for i, p := range s.parts[len(s.parts)-n:] {
		if p != i+1 || s.names[len(s.names)-n+i] != PartName(name, i+1) {
			return fmt.Errorf("part %d is %d %q", i+1, p, s.names[len(s.names)-n+i])
		}
	}
	text, err := open(bytes.Join(s.raw[len(s.raw)-n:], nil))
	if err != nil {
		return err
	}
	s.files = append(s.files, text)
	return s.partsErr
}

func (s *fakeSender) SendBackupFailure(ctx context.Context, chatID int64, reason Reason) error {
	s.notices = append(s.notices, reason)
	return errors.New("notice errors are ignored")
}

// open decrypts and gunzips one backup.
func open(data []byte) (string, error) {
	plain, err := decrypt(data, testPassphrase)
	if err != nil {
		return "", err
	}
	zr, err := gzip.NewReader(bytes.NewReader(plain))
	if err != nil {
		return "", err
	}
	text, err := io.ReadAll(zr)
	return string(text), err
}

// fakeHistory is backup_log in memory.
type fakeHistory struct {
	rows       []Entry
	queries    int
	err        error
	recordErr  error
	empty      bool // no users: nothing to back up
	dataChecks int
}

func (h *fakeHistory) Last(context.Context) (Entry, bool, error) {
	h.queries++
	if h.err != nil {
		return Entry{}, false, h.err
	}
	var last Entry
	for _, r := range h.rows {
		if r.SentAt.After(last.SentAt) {
			last = r
		}
	}
	return last, !last.SentAt.IsZero(), nil
}

func (h *fakeHistory) Record(_ context.Context, e Entry) error {
	if h.recordErr != nil {
		return h.recordErr
	}
	h.rows = append(h.rows, e)
	return nil
}

func (h *fakeHistory) HasData(context.Context) (bool, error) {
	h.dataChecks++
	return !h.empty, nil
}

type fakeJob struct {
	*Job
	logs    *bytes.Buffer
	clock   time.Time
	sender  *fakeSender
	history *fakeHistory
	dumpErr error
	dumped  int
	payload string
}

func newFakeJob(start time.Time) *fakeJob {
	f := &fakeJob{clock: start, sender: &fakeSender{ready: true}, history: &fakeHistory{}, payload: "-- script\n"}
	f.logs = &bytes.Buffer{}
	f.Job = NewJob(nil, f.sender, 42, testPassphrase, "test", slog.New(slog.NewTextHandler(f.logs, nil)))
	f.Now = func() time.Time { return f.clock }
	f.History = f.history
	f.DumpTo = func(_ context.Context, w io.Writer, meta Meta) (Stats, error) {
		f.dumped++
		if f.dumpErr != nil {
			return Stats{}, f.dumpErr
		}
		_, err := io.WriteString(w, f.payload)
		return Stats{Tables: 3, Rows: 7}, err
	}
	return f
}

func (f *fakeJob) tick(t *testing.T) (bool, error) {
	t.Helper()
	return f.Tick(context.Background())
}

func TestJobFirstRunAndRestart(t *testing.T) {
	// First run after enabling: at once, whatever the hour.
	f := newFakeJob(tz(2026, 11, 17, 15, 0))
	if sent, err := f.tick(t); err != nil || !sent || len(f.sender.files) != 1 || len(f.history.rows) != 1 {
		t.Fatalf("first run: %v %v %d", sent, err, len(f.history.rows))
	}
	r := f.history.rows[0]
	if !r.TakenAt.Equal(f.clock) || !r.SentAt.Equal(f.clock) || r.TableCount != 3 || r.RowCount != 7 || r.SizeBytes <= 16 {
		t.Fatalf("row: %+v", r)
	}
	if f.sender.files[0] != "-- script\n" || f.sender.names[0] != "rozgor-20261117-1500.sql.gz.enc" {
		t.Fatalf("file: %q %q", f.sender.files[0], f.sender.names[0])
	}
	// Idle ticks until the next 03:00 touch neither the database nor the dump.
	q := f.history.queries
	for f.clock = f.clock.Add(time.Minute); f.clock.Before(tz(2026, 11, 18, 3, 0)); f.clock = f.clock.Add(7 * time.Minute) {
		if sent, err := f.tick(t); sent || err != nil {
			t.Fatalf("%v: %v %v", f.clock, sent, err)
		}
	}
	if f.history.queries != q || f.dumped != 1 {
		t.Fatalf("idle ticks queried %d times, dumped %d", f.history.queries-q, f.dumped)
	}
	// 03:00: due.
	f.clock = tz(2026, 11, 18, 3, 0)
	if sent, err := f.tick(t); !sent || err != nil {
		t.Fatalf("03:00: %v %v", sent, err)
	}

	// A restart (new job, same log) after tonight's backup: nothing is sent,
	// one query only.
	g := newFakeJob(tz(2026, 11, 18, 9, 0))
	g.history = f.history
	g.History = f.history
	q = f.history.queries
	for range 5 {
		if sent, err := g.tick(t); sent || err != nil {
			t.Fatalf("restart: %v %v", sent, err)
		}
		g.clock = g.clock.Add(time.Minute)
	}
	if f.history.queries != q+1 || g.dumped != 0 {
		t.Fatalf("restart: %d queries, %d dumps", f.history.queries-q, g.dumped)
	}
	// Before 03:00 the next day: still nothing.
	g.clock = tz(2026, 11, 19, 2, 59)
	if sent, _ := g.tick(t); sent {
		t.Fatal("sent before 03:00")
	}
	g.clock = tz(2026, 11, 19, 3, 1)
	if sent, err := g.tick(t); !sent || err != nil {
		t.Fatalf("next night: %v %v", sent, err)
	}
}

func TestJobCatchUp(t *testing.T) {
	// Last sent three nights ago (the app was down): sent at once, at noon.
	f := newFakeJob(tz(2026, 11, 17, 12, 0))
	f.history.rows = []Entry{{SentAt: tz(2026, 11, 14, 3, 5)}}
	if sent, err := f.tick(t); !sent || err != nil {
		t.Fatalf("catch up: %v %v", sent, err)
	}
	// Sent at 02:00 (before the boundary of 03:00): due again at 03:00.
	f = newFakeJob(tz(2026, 11, 17, 2, 30))
	f.history.rows = []Entry{{SentAt: tz(2026, 11, 17, 2, 0)}}
	if sent, _ := f.tick(t); sent {
		t.Fatal("sent twice before 03:00")
	}
	f.clock = tz(2026, 11, 17, 3, 0)
	if sent, err := f.tick(t); !sent || err != nil {
		t.Fatalf("03:00: %v %v", sent, err)
	}
}

func TestJobSenderNotReady(t *testing.T) {
	f := newFakeJob(tz(2026, 11, 17, 4, 0))
	f.sender.ready = false
	for range 3 {
		if sent, err := f.tick(t); sent || err != nil {
			t.Fatalf("not ready: %v %v", sent, err)
		}
		f.clock = f.clock.Add(time.Minute)
	}
	if f.failures != 0 || f.history.queries != 0 || f.dumped != 0 || len(f.sender.notices) != 0 {
		t.Fatalf("waiting counted: failures %d queries %d dumps %d notices %v", f.failures, f.history.queries, f.dumped, f.sender.notices)
	}
	if strings.Contains(f.logs.String(), "not ready") {
		t.Fatal("warned during a short wait (the bot starting up)")
	}
	// A long wait is logged once per night.
	for range 20 {
		f.tick(t) //nolint:errcheck
		f.clock = f.clock.Add(time.Minute)
	}
	if n := strings.Count(f.logs.String(), "not ready"); n != 1 {
		t.Fatalf("warned %d times", n)
	}
	f.sender.ready = true
	if sent, err := f.tick(t); !sent || err != nil {
		t.Fatalf("ready: %v %v", sent, err)
	}
}

func TestJobBackoffAndNotice(t *testing.T) {
	f := newFakeJob(tz(2026, 11, 17, 3, 10))
	f.sender.err = errors.New("network down")
	start := f.clock
	// Failures at +0, +1, +3, +7 minutes (backoff 1, 2, 4).
	var attempts []time.Duration
	for f.clock = start; f.clock.Before(start.Add(10 * time.Minute)); f.clock = f.clock.Add(time.Minute) {
		before := f.dumped
		if _, err := f.tick(t); err != nil != (f.dumped > before) {
			t.Fatalf("%v: err %v, dumped %v", f.clock.Sub(start), err, f.dumped > before)
		}
		if f.dumped > before {
			attempts = append(attempts, f.clock.Sub(start))
		}
	}
	want := []time.Duration{0, time.Minute, 3 * time.Minute, 7 * time.Minute}
	if len(attempts) != len(want) {
		t.Fatalf("attempts at %v, want %v", attempts, want)
	}
	for i := range want {
		if attempts[i] != want[i] {
			t.Fatalf("attempts at %v, want %v", attempts, want)
		}
	}
	// One notice for tonight, whatever the number of failures.
	if len(f.sender.notices) != 1 || f.sender.notices[0] != ReasonOther {
		t.Fatalf("notices: %v", f.sender.notices)
	}
	// Recovery resets the backoff.
	f.sender.err = nil
	f.clock = start.Add(time.Hour)
	if sent, err := f.tick(t); !sent || err != nil || f.failures != 0 {
		t.Fatalf("recovery: %v %v %d", sent, err, f.failures)
	}
	// The next night fails again: a new notice, and a database reason.
	f.clock = tz(2026, 11, 18, 3, 0)
	f.dumpErr = errors.New("connection refused")
	if _, err := f.tick(t); err == nil {
		t.Fatal("dump error not returned")
	}
	if len(f.sender.notices) != 2 || f.sender.notices[1] != ReasonDatabase {
		t.Fatalf("notices: %v", f.sender.notices)
	}
	// A failing backup_log read is a database failure too (no new notice tonight).
	f.dumpErr = nil
	f.history.err = errors.New("timeout")
	f.clock = f.clock.Add(time.Hour)
	if _, err := f.tick(t); err == nil || ReasonFor(err) != ReasonDatabase {
		t.Fatalf("history error: %v", err)
	}
	if len(f.sender.notices) != 2 {
		t.Fatalf("notices: %v", f.sender.notices)
	}
}

// incompressible is n pseudo-random bytes (a fixed seed): gzip cannot
// shrink them.
func incompressible(n int) string {
	r := rand.New(rand.NewPCG(1, 2))
	buf := make([]byte, n)
	for i := range buf {
		buf[i] = byte(r.Uint32())
	}
	return string(buf)
}

// A backup larger than the limit goes out in parts. The first time, the
// one-file upload stops at the limit (nothing delivered) and the backup is
// taken again in parts; the next night starts in parts at once.
func TestJobSplit(t *testing.T) {
	f := newFakeJob(tz(2026, 11, 17, 3, 10))
	f.MaxSize = 1000
	f.payload = incompressible(4000)
	if sent, err := f.tick(t); !sent || err != nil {
		t.Fatalf("split: %v %v", sent, err)
	}
	if !errors.Is(f.sender.writeErr, errSplit) || f.dumped != 2 {
		t.Fatalf("first attempt: %v, %d dumps", f.sender.writeErr, f.dumped)
	}
	n := len(f.sender.names)
	if n != 5 || len(f.sender.summaries) != 1 || f.sender.summaries[0] != "rozgor-20261117-0310.sql.gz.enc 5" {
		t.Fatalf("parts %v, summaries %v", f.sender.names, f.sender.summaries)
	}
	var total int64
	for i, raw := range f.sender.raw {
		if f.sender.parts[i] != i+1 || f.sender.names[i] != fmt.Sprintf("rozgor-20261117-0310.sql.gz.enc.part%02d", i+1) ||
			(i < n-1 && len(raw) != 1000) || len(raw) == 0 || len(raw) > 1000 {
			t.Fatalf("part %d: %d %q, %d bytes", i+1, f.sender.parts[i], f.sender.names[i], len(raw))
		}
		total += int64(len(raw))
	}
	if len(f.sender.files) != 1 || f.sender.files[0] != f.payload {
		t.Fatal("the joined parts do not open into the dump")
	}
	if r := f.history.rows; len(r) != 1 || r[0].SizeBytes != total || r[0].Parts != 5 || r[0].RowCount != 7 {
		t.Fatalf("row: %+v (total %d)", r, total)
	}
	if !strings.Contains(f.logs.String(), "parts=5") {
		t.Fatalf("log: %s", f.logs)
	}

	// The next night (and after a restart: the size is in backup_log) starts
	// in parts: one dump.
	g := newFakeJob(tz(2026, 11, 18, 3, 0))
	g.history, g.History = f.history, f.history
	g.MaxSize, g.payload = 1000, f.payload
	if sent, err := g.tick(t); !sent || err != nil || g.dumped != 1 || g.sender.writeErr != nil || len(g.sender.summaries) != 1 {
		t.Fatalf("next night: %v %v, %d dumps, %v", sent, err, g.dumped, g.sender.writeErr)
	}
	// Smaller again: one file the night after.
	g.clock, g.payload = tz(2026, 11, 19, 3, 0), "-- small\n"
	g.sender.names = nil
	if sent, err := g.tick(t); !sent || err != nil || len(g.sender.names) != 1 || g.sender.names[0] != "rozgor-20261119-0300.sql.gz.enc.part01" {
		t.Fatalf("smaller: %v %v %v", sent, err, g.sender.names)
	}
	g.clock = tz(2026, 11, 20, 3, 0)
	g.sender.names = nil
	if sent, err := g.tick(t); !sent || err != nil || len(g.sender.names) != 1 || g.sender.names[0] != "rozgor-20261120-0300.sql.gz.enc" {
		t.Fatalf("one file again: %v %v %v", sent, err, g.sender.names)
	}
}

// A backup of exactly the limit is one file; of exactly two limits, two
// parts (no empty third).
func TestJobSplitAtTheLimit(t *testing.T) {
	size := func(maxSize int64) *fakeJob {
		f := newFakeJob(tz(2026, 11, 17, 10, 0))
		f.MaxSize, f.payload = maxSize, incompressible(3000)
		if sent, err := f.tick(t); !sent || err != nil {
			t.Fatalf("limit %d: %v %v", maxSize, sent, err)
		}
		return f
	}
	whole := size(0).history.rows[0].SizeBytes // the encryption pads to 16 bytes: even
	f := size(whole)
	if len(f.sender.names) != 1 || f.sender.parts[0] != 0 || f.dumped != 1 || int64(len(f.sender.raw[0])) != whole {
		t.Fatalf("exactly the limit: %v %v, %d dumps", f.sender.names, f.sender.parts, f.dumped)
	}
	f = size(whole / 2)
	if len(f.sender.names) != 2 || f.sender.summaries[0] != "rozgor-20261117-1000.sql.gz.enc 2" || f.sender.files[0] != f.payload {
		t.Fatalf("exactly two limits: %v %v", f.sender.names, f.sender.summaries)
	}
}

// More than MaxParts parts: too large. The parts sent stay (no summary);
// the operator gets the too-large notice; the next attempt is the next night.
func TestJobTooLarge(t *testing.T) {
	f := newFakeJob(tz(2026, 11, 17, 3, 10))
	f.MaxSize, f.MaxParts = 1000, 3
	f.payload = incompressible(4000) // 5 parts
	_, err := f.tick(t)
	if !errors.Is(err, ErrTooLarge) || ReasonFor(err) != ReasonTooLarge {
		t.Fatalf("too large: %v", err)
	}
	if len(f.history.rows) != 0 || len(f.sender.notices) != 1 || f.sender.notices[0] != ReasonTooLarge ||
		len(f.sender.names) != 3 || len(f.sender.summaries) != 0 {
		t.Fatalf("rows %d notices %v parts %v summaries %v", len(f.history.rows), f.sender.notices, f.sender.names, f.sender.summaries)
	}
	// Retrying the same night cannot help: the next attempt is at 03:00.
	f.MaxSize, f.MaxParts = 0, 0
	dumped := f.dumped
	for f.clock = f.clock.Add(time.Minute); f.clock.Before(tz(2026, 11, 18, 3, 0)); f.clock = f.clock.Add(13 * time.Minute) {
		if _, err := f.tick(t); err != nil {
			t.Fatal(err)
		}
	}
	if f.dumped != dumped {
		t.Fatalf("retried %d times before the next boundary", f.dumped-dumped)
	}
	f.clock = tz(2026, 11, 18, 3, 0)
	if sent, err := f.tick(t); !sent || err != nil {
		t.Fatalf("next night: %v %v", sent, err)
	}
}

// A part's upload that fails stops the dump and is an ordinary failure
// (backoff); a lost summary is not a failure.
func TestJobSplitFailures(t *testing.T) {
	f := newFakeJob(tz(2026, 11, 17, 3, 10))
	f.MaxSize, f.payload = 1000, incompressible(4000)
	f.history.rows = []Entry{{SentAt: tz(2026, 11, 16, 3, 0), SizeBytes: 5000}} // starts in parts
	f.sender.failPart = 2
	if sent, err := f.tick(t); sent || err == nil || f.failures != 1 || len(f.sender.notices) != 1 || f.sender.notices[0] != ReasonOther {
		t.Fatalf("part 2 failed: %v %v %d %v", sent, err, f.failures, f.sender.notices)
	}
	if f.sender.writeCalls != 1 || len(f.sender.summaries) != 0 || len(f.history.rows) != 1 {
		t.Fatalf("writes %d summaries %v rows %d", f.sender.writeCalls, f.sender.summaries, len(f.history.rows))
	}
	f.sender.failPart = 0
	f.sender.partsErr = errors.New("summary lost")
	f.clock = f.clock.Add(Backoff(1))
	if sent, err := f.tick(t); !sent || err != nil || f.failures != 0 || len(f.history.rows) != 2 {
		t.Fatalf("summary lost: %v %v %d rows %d", sent, err, f.failures, len(f.history.rows))
	}
	if !strings.Contains(f.logs.String(), "their summary message was not") {
		t.Fatalf("log: %s", f.logs)
	}
}

// A chat Telegram refuses waits for the next boundary too; one notice.
func TestJobChatRefused(t *testing.T) {
	f := newFakeJob(tz(2026, 11, 17, 3, 10))
	f.sender.err = fmt.Errorf("%w BACKUP_CHAT_ID=42: Forbidden", ErrChatRefused)
	if _, err := f.tick(t); !errors.Is(err, ErrChatRefused) || ReasonFor(err) != ReasonOther {
		t.Fatalf("refused: %v", err)
	}
	if !f.next.Equal(tz(2026, 11, 18, 3, 0)) {
		t.Fatalf("next attempt %v", f.next)
	}
	f.clock = tz(2026, 11, 18, 2, 59)
	if _, err := f.tick(t); err != nil || f.dumped != 1 {
		t.Fatalf("retried before 03:00: %v %d", err, f.dumped)
	}
	f.clock = tz(2026, 11, 18, 3, 0)
	if _, err := f.tick(t); err == nil || f.dumped != 2 || len(f.sender.notices) != 2 {
		t.Fatalf("next night: %v dumps %d notices %v", err, f.dumped, f.sender.notices)
	}
}

// An empty database (no users) is not backed up: no upload, no row, no
// failure, no notice; one log line per night; looked at again an hour later.
func TestJobEmptyDatabase(t *testing.T) {
	f := newFakeJob(tz(2026, 11, 17, 10, 0))
	f.history.empty = true
	for range 3 {
		if sent, err := f.tick(t); sent || err != nil {
			t.Fatalf("empty: %v %v", sent, err)
		}
		f.clock = f.clock.Add(time.Minute)
	}
	if f.dumped != 0 || len(f.history.rows) != 0 || f.failures != 0 || len(f.sender.notices) != 0 || f.history.dataChecks != 1 {
		t.Fatalf("empty: dumps %d rows %d failures %d notices %v checks %d", f.dumped, len(f.history.rows), f.failures, f.sender.notices, f.history.dataChecks)
	}
	f.clock = tz(2026, 11, 17, 11, 0)
	if sent, _ := f.tick(t); sent || f.history.dataChecks != 2 {
		t.Fatalf("recheck: %v %d", sent, f.history.dataChecks)
	}
	if n := strings.Count(f.logs.String(), "database backup skipped"); n != 1 {
		t.Fatalf("logged %d times: %s", n, f.logs)
	}
	f.history.empty = false
	f.clock = tz(2026, 11, 17, 12, 0)
	if sent, err := f.tick(t); !sent || err != nil {
		t.Fatalf("first user: %v %v", sent, err)
	}
}

// A delivered file whose backup_log row fails is not a failure.
func TestJobRecordFails(t *testing.T) {
	f := newFakeJob(tz(2026, 11, 17, 10, 0))
	f.history.recordErr = errors.New("disk full")
	if sent, err := f.tick(t); !sent || err != nil || f.failures != 0 || len(f.sender.notices) != 0 {
		t.Fatalf("record: %v %v %d %v", sent, err, f.failures, f.sender.notices)
	}
	if !strings.Contains(f.logs.String(), "database backup sent but not recorded") {
		t.Fatalf("log: %s", f.logs)
	}
	// Not repeated in this process.
	f.clock = f.clock.Add(time.Hour)
	if sent, _ := f.tick(t); sent {
		t.Fatal("sent again")
	}
}

// The passphrase is in no printed form of the job.
func TestJobDoesNotPrintPassphrase(t *testing.T) {
	f := newFakeJob(tz(2026, 11, 17, 10, 0))
	j := f.Job
	for _, s := range []string{fmt.Sprintf("%v", j), fmt.Sprintf("%+v", j), fmt.Sprintf("%#v", j),
		fmt.Sprintf("%v", *j), fmt.Sprintf("%+v", *j), fmt.Sprintf("%#v", *j)} {
		if strings.Contains(s, testPassphrase) {
			t.Fatalf("passphrase printed: %s", s)
		}
	}
}

func TestJobBusy(t *testing.T) {
	f := newFakeJob(tz(2026, 11, 17, 3, 10))
	f.dumpErr = ErrBusy
	if sent, err := f.tick(t); sent || err != nil {
		t.Fatalf("busy: %v %v", sent, err)
	}
	if f.failures != 0 || len(f.sender.notices) != 0 {
		t.Fatalf("busy counted as failure: %d %v", f.failures, f.sender.notices)
	}
	// Looked at again a minute later.
	f.dumpErr = nil
	f.clock = f.clock.Add(30 * time.Second)
	if sent, _ := f.tick(t); sent {
		t.Fatal("retried before a minute")
	}
	f.clock = f.clock.Add(30 * time.Second)
	if sent, err := f.tick(t); !sent || err != nil {
		t.Fatalf("after busy: %v %v", sent, err)
	}
}

func TestJobShutdownIsNotAFailure(t *testing.T) {
	f := newFakeJob(tz(2026, 11, 17, 3, 10))
	ctx, cancel := context.WithCancel(context.Background())
	f.DumpTo = func(context.Context, io.Writer, Meta) (Stats, error) {
		cancel()
		return Stats{}, context.Canceled
	}
	if _, err := f.Tick(ctx); err == nil {
		t.Fatal("no error")
	}
	if f.failures != 0 || len(f.sender.notices) != 0 {
		t.Fatalf("shutdown counted: %d %v", f.failures, f.sender.notices)
	}
}

func TestNewJobDisabled(t *testing.T) {
	s := &fakeSender{}
	if NewJob(nil, s, 0, testPassphrase, "", nil) != nil || NewJob(nil, s, 1, "", "", nil) != nil || NewJob(nil, nil, 1, testPassphrase, "", nil) != nil {
		t.Fatal("NewJob must be nil when not configured")
	}
	var j *Job
	j.Run(context.Background(), time.Minute) // a nil job returns at once
}
