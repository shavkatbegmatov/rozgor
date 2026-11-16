package backup

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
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

// fakeSender records the uploaded files (decrypted and gunzipped).
type fakeSender struct {
	ready    bool
	err      error // returned after the file was written
	files    []string
	names    []string
	notices  []Reason
	writeErr error // the last error of f.Write
}

func (s *fakeSender) Enabled() bool { return s.ready }

func (s *fakeSender) SendBackup(ctx context.Context, chatID int64, f File) error {
	var buf bytes.Buffer
	if err := f.Write(ctx, &buf); err != nil {
		s.writeErr = err
		return err
	}
	if s.err != nil {
		return s.err
	}
	plain, err := decrypt(buf.Bytes(), testPassphrase)
	if err != nil {
		return err
	}
	zr, err := gzip.NewReader(bytes.NewReader(plain))
	if err != nil {
		return err
	}
	text, err := io.ReadAll(zr)
	if err != nil {
		return err
	}
	s.files = append(s.files, string(text))
	s.names = append(s.names, f.Name)
	return nil
}

func (s *fakeSender) SendBackupFailure(ctx context.Context, chatID int64, reason Reason) error {
	s.notices = append(s.notices, reason)
	return errors.New("notice errors are ignored")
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

func (h *fakeHistory) LastSent(context.Context) (time.Time, bool, error) {
	h.queries++
	if h.err != nil {
		return time.Time{}, false, h.err
	}
	var last time.Time
	for _, r := range h.rows {
		if r.SentAt.After(last) {
			last = r.SentAt
		}
	}
	return last, !last.IsZero(), nil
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

func TestJobTooLarge(t *testing.T) {
	f := newFakeJob(tz(2026, 11, 17, 3, 10))
	f.MaxSize = 1000
	// Incompressible payload: gzip cannot bring it under the cap.
	buf := make([]byte, 4000)
	for i := range buf {
		buf[i] = byte(i*7919 + i*i*31 + i>>3)
	}
	f.payload = string(buf)
	_, err := f.tick(t)
	if !errors.Is(err, ErrTooLarge) || ReasonFor(err) != ReasonTooLarge {
		t.Fatalf("too large: %v", err)
	}
	if len(f.history.rows) != 0 || len(f.sender.notices) != 1 || f.sender.notices[0] != ReasonTooLarge {
		t.Fatalf("rows %d notices %v", len(f.history.rows), f.sender.notices)
	}
	// Retrying the same night cannot help: the next attempt is at 03:00.
	f.MaxSize = 0
	for f.clock = f.clock.Add(time.Minute); f.clock.Before(tz(2026, 11, 18, 3, 0)); f.clock = f.clock.Add(13 * time.Minute) {
		if _, err := f.tick(t); err != nil {
			t.Fatal(err)
		}
	}
	if f.dumped != 1 {
		t.Fatalf("retried %d times before the next boundary", f.dumped-1)
	}
	f.clock = tz(2026, 11, 18, 3, 0)
	if sent, err := f.tick(t); !sent || err != nil {
		t.Fatalf("next night: %v %v", sent, err)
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
