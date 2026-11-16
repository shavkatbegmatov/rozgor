package backup

import (
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
)

// Job defaults.
const (
	// DefaultInterval is how often Run checks whether a backup is due. A check
	// that is not due touches neither the database nor the network.
	DefaultInterval = time.Minute
	// RunTimeout bounds one run (dump, compression, encryption and upload).
	RunTimeout = 10 * time.Minute
	// MaxSize is the largest encrypted file sent: Telegram bots upload at
	// most "50 MB" (read as 50 000 000 bytes); the rest is the margin for
	// the multipart envelope.
	MaxSize int64 = 49_000_000
	// EmptyRecheck is how long the job waits before looking again at a
	// database that has nothing to back up (no users yet).
	EmptyRecheck = time.Hour
	// NotReadyWarnAfter: a due backup waiting this long for the bot is
	// logged (once per boundary); a shorter wait is the bot starting up.
	NotReadyWarnAfter = 5 * time.Minute
	boundaryAt        = 3 * time.Hour // 03:00 Asia/Tashkent
	maxBackoff        = time.Hour
	noticeTime        = 30 * time.Second
	dbTimeout         = 30 * time.Second
)

// ErrTooLarge: the encrypted file passed MaxSize (or Telegram refused it as
// too large). Retrying cannot help: the next attempt is at the next boundary.
var ErrTooLarge = errors.New("backup: the encrypted file exceeds the Telegram upload limit")

// ErrChatRefused: Telegram refused the backup chat (403: the operator never
// started the bot; 400: no such chat). The Sender wraps it. Retrying cannot
// help: the next attempt is at the next boundary.
var ErrChatRefused = errors.New("backup: telegram refused the backup chat")

// Reason is the generic cause given in the operator's failure notice: never
// the error text itself.
type Reason string

// Failure reasons.
const (
	ReasonTooLarge Reason = "too_large"
	ReasonDatabase Reason = "database"
	ReasonOther    Reason = "other"
)

// File is one backup to upload: Write streams it into the upload.
type File struct {
	Name    string
	TakenAt time.Time
	Write   func(ctx context.Context, w io.Writer) error
}

// Sender delivers the backup to the operator (the Telegram bot implements
// it; this package does not import the bot).
type Sender interface {
	// Enabled reports whether sending is possible now (the bot is running).
	Enabled() bool
	// SendBackup uploads f to the private chat chatID. An error returned by
	// f.Write must stay reachable with errors.Is/As; a refused chat wraps
	// ErrChatRefused, a file Telegram finds too large ErrTooLarge.
	SendBackup(ctx context.Context, chatID int64, f File) error
	// SendBackupFailure tells the operator that tonight's backup failed.
	SendBackupFailure(ctx context.Context, chatID int64, reason Reason) error
}

// Entry is one backup_log row.
type Entry struct {
	TakenAt    time.Time
	SentAt     time.Time
	SizeBytes  int64
	TableCount int
	RowCount   int64
}

// History is the database side of the job (an interface for the pure tests).
type History interface {
	// LastSent returns the latest backup_log.sent_at; ok is false when there is none.
	LastSent(ctx context.Context) (t time.Time, ok bool, err error)
	Record(ctx context.Context, e Entry) error
	// HasData reports whether there is anything to back up (a user exists).
	HasData(ctx context.Context) (bool, error)
}

// Job sends a backup once per night: when no backup was sent since the most
// recent 03:00 in Asia/Tashkent (Boundary). A restart does not repeat a
// backup, a missed night is caught up as soon as the application runs, and
// the first run after enabling happens at once. An empty database (no user)
// is not backed up. It keeps its state in memory; run one Job per process.
//
// The passphrase is not a field: it lives only in the encrypt closure made by
// NewJob, so printing a Job (%+v) cannot show it.
type Job struct {
	Store   *store.Store
	Sender  Sender
	ChatID  int64
	Version string
	Log     *slog.Logger
	Now     func() time.Time // nil: time.Now
	MaxSize int64            // 0: MaxSize
	// History and DumpTo replace the database in the pure tests; nil: Store.
	History History
	DumpTo  func(ctx context.Context, w io.Writer, meta Meta) (Stats, error)

	encrypt func(w io.Writer) (io.WriteCloser, error)

	lastSent      time.Time // latest known sent_at (zero: none)
	known         bool      // lastSent has been read from the database
	failures      int
	next          time.Time // no attempt before this (backoff)
	noticed       time.Time // boundary of the last failure notice
	notReadySince time.Time // the due backup has waited for the sender since
	warned        time.Time // boundary of the last "sender not ready" warning
	emptyLogged   time.Time // boundary of the last "nothing to back up" line
}

// NewJob returns the job, or nil when backup is not configured (chatID or
// passphrase empty, or no sender).
func NewJob(st *store.Store, sender Sender, chatID int64, passphrase, version string, log *slog.Logger) *Job {
	if chatID == 0 || passphrase == "" || sender == nil {
		return nil
	}
	return &Job{Store: st, Sender: sender, ChatID: chatID, Version: version, Log: log,
		encrypt: func(w io.Writer) (io.WriteCloser, error) { return NewEncrypter(w, passphrase) }}
}

func (j *Job) now() time.Time {
	if j.Now != nil {
		return j.Now()
	}
	return time.Now()
}

func (j *Job) log() *slog.Logger {
	if j.Log == nil {
		return slog.Default()
	}
	return j.Log
}

func (j *Job) history() History {
	if j.History != nil {
		return j.History
	}
	return dbHistory{j.Store}
}

func (j *Job) dumpTo(ctx context.Context, w io.Writer, meta Meta) (Stats, error) {
	if j.DumpTo != nil {
		return j.DumpTo(ctx, w, meta)
	}
	conn, err := j.Store.Pool.Acquire(ctx)
	if err != nil {
		return Stats{}, fmt.Errorf("backup: acquire connection: %w", err)
	}
	defer conn.Release() // the pool drops a connection left broken or in a transaction
	return Dump(ctx, conn.Conn(), w, meta)
}

func tashkent() *time.Location {
	if loc, err := time.LoadLocation("Asia/Tashkent"); err == nil {
		return loc
	}
	return time.FixedZone("UTC+5", 5*3600)
}

// Boundary is the most recent 03:00 Asia/Tashkent at or before now.
func Boundary(now time.Time) time.Time {
	loc := tashkent()
	l := now.In(loc)
	b := time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, loc).Add(boundaryAt)
	if l.Before(b) {
		b = time.Date(l.Year(), l.Month(), l.Day()-1, 0, 0, 0, 0, loc).Add(boundaryAt)
	}
	return b
}

// nextBoundary is the first 03:00 Asia/Tashkent after now.
func nextBoundary(now time.Time) time.Time {
	b := Boundary(now)
	return time.Date(b.Year(), b.Month(), b.Day()+1, 0, 0, 0, 0, b.Location()).Add(boundaryAt)
}

// FileName is rozgor-YYYYMMDD-HHMM.sql.gz.enc (Asia/Tashkent).
func FileName(t time.Time) string {
	return "rozgor-" + t.In(tashkent()).Format("20060102-1504") + ".sql.gz.enc"
}

// Backoff is the wait after `failures` consecutive failures: 1, 2, 4, …
// minutes, at most an hour.
func Backoff(failures int) time.Duration {
	if failures < 1 {
		failures = 1
	}
	if failures > 7 {
		return maxBackoff
	}
	return min(time.Minute<<(failures-1), maxBackoff)
}

// Run calls Tick every interval until ctx is done. A nil Job returns at once.
func (j *Job) Run(ctx context.Context, interval time.Duration) {
	if j == nil {
		return
	}
	if interval <= 0 {
		interval = DefaultInterval
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		if _, err := j.Tick(ctx); err != nil && ctx.Err() == nil {
			j.log().Error("database backup failed", "error", err, "retry_at", j.next.UTC().Format(time.RFC3339))
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Tick sends a backup if one is due (see Job). sent reports a backup
// delivered by this call; the returned error is a failed attempt and is safe
// to log (no row data).
func (j *Job) Tick(ctx context.Context) (sent bool, err error) {
	now := j.now()
	if now.Before(j.next) {
		return false, nil
	}
	b := Boundary(now)
	if j.known && !j.lastSent.Before(b) {
		return false, nil
	}
	if !j.Sender.Enabled() {
		// The bot is not running (yet): wait, not a failure. A long wait is
		// worth one line per night.
		if j.notReadySince.IsZero() {
			j.notReadySince = now
		}
		if now.Sub(j.notReadySince) >= NotReadyWarnAfter && !j.warned.Equal(b) {
			j.warned = b
			j.log().Warn("database backup is due but the telegram bot is not ready; waiting", "since", j.notReadySince.UTC().Format(time.RFC3339))
		}
		return false, nil
	}
	j.notReadySince = time.Time{}

	// Looks due: the database has the last word (another instance, or the
	// first check after start).
	h := j.history()
	dctx, cancel := context.WithTimeout(ctx, dbTimeout)
	last, ok, err := h.LastSent(dctx)
	cancel()
	if err != nil {
		return false, j.fail(ctx, now, b, &dbError{fmt.Errorf("backup: read backup_log: %w", err)})
	}
	j.known = true
	if ok {
		j.lastSent = last
	}
	if ok && !last.Before(b) {
		j.failures, j.next = 0, time.Time{}
		return false, nil
	}
	dctx, cancel = context.WithTimeout(ctx, dbTimeout)
	has, err := h.HasData(dctx)
	cancel()
	if err != nil {
		return false, j.fail(ctx, now, b, &dbError{fmt.Errorf("backup: check for data: %w", err)})
	}
	if !has {
		// A fresh database (say, the schema created for a restore): a backup
		// of it would become the newest file in the operator's chat.
		if !j.emptyLogged.Equal(b) {
			j.emptyLogged = b
			j.log().Info("database backup skipped: the database has no users yet")
		}
		j.failures, j.next = 0, now.Add(EmptyRecheck)
		return false, nil
	}

	rctx, rcancel := context.WithTimeout(ctx, RunTimeout)
	defer rcancel()
	e, err := j.send(rctx, now)
	switch {
	case errors.Is(err, ErrBusy):
		// Another run holds the lock: look again a minute later, quietly.
		j.next = now.Add(time.Minute)
		return false, nil
	case err != nil:
		return false, j.fail(ctx, now, b, err)
	}
	e.SentAt = j.now()
	j.lastSent, j.failures, j.next = e.SentAt, 0, time.Time{}
	dctx, cancel = context.WithTimeout(ctx, dbTimeout)
	err = h.Record(dctx, e)
	cancel()
	if err != nil {
		// The file was delivered: not a failure. Not repeated in this process
		// (lastSent is set), but a restart before the next boundary sends it
		// once more.
		j.log().Warn("database backup sent but not recorded in backup_log", "error", err,
			"size_bytes", e.SizeBytes, "tables", e.TableCount, "rows", e.RowCount)
		return true, nil
	}
	j.log().Info("database backup sent", "size_bytes", e.SizeBytes, "tables", e.TableCount, "rows", e.RowCount,
		"duration", e.SentAt.Sub(now).Round(time.Millisecond))
	return true, nil
}

// fail records a failed attempt and sends the operator one notice per
// boundary; the notice's own failure is ignored. A failure retrying cannot
// fix (too large, refused chat) waits for the next boundary; others back off.
func (j *Job) fail(ctx context.Context, now, boundary time.Time, err error) error {
	if ctx.Err() != nil {
		return err // shutting down: not a failure of the backup
	}
	j.failures++
	if Permanent(err) {
		j.next = nextBoundary(now)
	} else {
		j.next = now.Add(Backoff(j.failures))
	}
	if !j.noticed.Equal(boundary) {
		j.noticed = boundary
		nctx, cancel := context.WithTimeout(ctx, noticeTime)
		defer cancel()
		if nerr := j.Sender.SendBackupFailure(nctx, j.ChatID, ReasonFor(err)); nerr != nil {
			j.log().Warn("backup failure notice not sent", "error", nerr)
		}
	}
	return err
}

// Permanent reports a failure that retrying the same night cannot fix.
func Permanent(err error) bool {
	return errors.Is(err, ErrTooLarge) || errors.Is(err, ErrChatRefused)
}

// ReasonFor maps an error of a run to the reason shown to the operator.
func ReasonFor(err error) Reason {
	var de *dbError
	switch {
	case errors.Is(err, ErrTooLarge):
		return ReasonTooLarge
	case errors.As(err, &de):
		return ReasonDatabase
	}
	return ReasonOther
}

// dbError marks a failure on the database side.
type dbError struct{ err error }

func (e *dbError) Error() string { return e.err.Error() }
func (e *dbError) Unwrap() error { return e.err }

// send dumps, compresses, encrypts and uploads one backup taken at now.
func (j *Job) send(ctx context.Context, now time.Time) (Entry, error) {
	limit := j.MaxSize
	if limit <= 0 {
		limit = MaxSize
	}
	var e Entry
	f := File{Name: FileName(now), TakenAt: now, Write: func(ctx context.Context, w io.Writer) error {
		cw := &capWriter{w: w, max: limit}
		enc, err := j.encrypt(cw)
		if err != nil {
			if cw.err != nil {
				return cw.err
			}
			return err
		}
		gz, err := gzip.NewWriterLevel(enc, gzip.DefaultCompression)
		if err != nil {
			return err
		}
		st, err := j.dumpTo(ctx, gz, Meta{TakenAt: now, Version: j.Version})
		if cw.err != nil {
			return cw.err // the output side failed first (too large, upload ended)
		}
		if errors.Is(err, ErrBusy) {
			return err
		}
		if err != nil {
			return &dbError{err}
		}
		if err := gz.Close(); err != nil {
			return err
		}
		if err := enc.Close(); err != nil {
			return err
		}
		e = Entry{TakenAt: now, SizeBytes: cw.n, TableCount: st.Tables, RowCount: st.Rows}
		return nil
	}}
	if err := j.Sender.SendBackup(ctx, j.ChatID, f); err != nil {
		return Entry{}, err
	}
	if e.SizeBytes == 0 {
		return Entry{}, errors.New("backup: the sender did not write the file")
	}
	return e, nil
}

// capWriter counts the bytes written and refuses to pass max.
type capWriter struct {
	w   io.Writer
	max int64
	n   int64
	err error
}

func (c *capWriter) Write(p []byte) (int, error) {
	if c.err != nil {
		return 0, c.err
	}
	if c.n+int64(len(p)) > c.max {
		c.err = ErrTooLarge
		return 0, c.err
	}
	n, err := c.w.Write(p)
	c.n += int64(n)
	if err != nil {
		c.err = err
	}
	return n, err
}

// dbHistory is backup_log and users, through the system path (rozgor_app
// has no access to backup_log).
type dbHistory struct{ st *store.Store }

func (h dbHistory) LastSent(ctx context.Context) (time.Time, bool, error) {
	var t *time.Time
	err := h.st.WithSystem(ctx, func(tx *store.Tx) error {
		return tx.Raw.QueryRow(ctx, "SELECT max(sent_at) FROM backup_log").Scan(&t)
	})
	if err != nil || t == nil {
		return time.Time{}, false, err
	}
	return *t, true, nil
}

func (h dbHistory) Record(ctx context.Context, e Entry) error {
	return h.st.WithSystem(ctx, func(tx *store.Tx) error {
		_, err := tx.Raw.Exec(ctx, `INSERT INTO backup_log (taken_at, sent_at, size_bytes, table_count, row_count)
			VALUES ($1, $2, $3, $4, $5)`, e.TakenAt, e.SentAt, e.SizeBytes, e.TableCount, e.RowCount)
		return err
	})
}

func (h dbHistory) HasData(ctx context.Context) (bool, error) {
	var has bool
	err := h.st.WithSystem(ctx, func(tx *store.Tx) error {
		return tx.Raw.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM users)").Scan(&has)
	})
	return has, err
}
