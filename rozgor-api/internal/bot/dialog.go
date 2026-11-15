package bot

import (
	"sync"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/meter"
)

// askKind is what the user's next message is for.
type askKind uint8

const (
	askNone         askKind = iota
	askBillAmount           // the amount paid for a utility service (target: service, due: billing date)
	askRuleAmount           // the amount of a recurring rule's due date (target: rule, due)
	askReading              // a meter reading (target: service)
	askReadingReset         // confirm a reading below the previous one (target: service, value)
	// awaitPhoto is not a question: a reading was just saved. Until
	// photoUntil a photo is attached to it (reading; 0 once one is) and a
	// bare number is explained instead of becoming an expense; for the
	// dialog's whole life the message that gave the reading (answer) is
	// recognised if Telegram delivers it again.
	awaitPhoto
)

// dialog is one open follow-up of a user: small and plain, nothing escaped.
type dialog struct {
	kind       askKind
	hh         int64
	target     int64 // utility service or recurring rule
	due        time.Time
	value      meter.Quantity
	reading    int64
	answer     int       // the message that answered (askReadingReset, awaitPhoto)
	photoUntil time.Time // awaitPhoto: photos and bare numbers are about the reading until then
}

// question reports whether the next text message answers this dialog.
func (d dialog) question() bool { return d.kind != askNone && d.kind != awaitPhoto }

// Dialog limits. A question lives questionTTL (time enough to pay in a bank
// app or walk to the meter), a photo is awaited photoTTL (the awaitPhoto
// entry itself stays tombstoneTTL, to recognise a redelivered reading). An
// expired question leaves a tombstone for tombstoneTTL, so a bare number
// typed late is not silently recorded as an expense. At most maxDialogs
// users are tracked (about a hundred bytes each); when full, no new question
// is opened.
const (
	questionTTL  = 15 * time.Minute
	photoTTL     = 10 * time.Minute
	tombstoneTTL = time.Hour
	maxDialogs   = 2000
)

// dialogState is the outcome of a lookup.
type dialogState uint8

const (
	dialogNone    dialogState = iota // nothing open
	dialogOpen                       // an open dialog (returned)
	dialogExpired                    // a question expired recently (tombstone)
)

type dialogEntry struct {
	d     dialog
	until time.Time // the dialog expires
	tomb  bool      // expired question kept as a tombstone until `until`
}

// Dialogs remembers, per Telegram user, what their next message is for. It is
// in memory only: a restart forgets everything (Started then tells the core
// to treat bare numbers with care for one questionTTL).
type Dialogs struct {
	now     func() time.Time
	started time.Time
	max     int

	mu        sync.Mutex
	m         map[int64]*dialogEntry
	lastSweep time.Time
}

// NewDialogs returns an empty store; now nil is time.Now.
func NewDialogs(now func() time.Time) *Dialogs {
	if now == nil {
		now = time.Now
	}
	return &Dialogs{now: now, started: now(), max: maxDialogs, m: map[int64]*dialogEntry{}}
}

// RecentStart reports whether the process started less than questionTTL ago:
// a question asked before the restart may still be answered.
func (s *Dialogs) RecentStart() bool {
	return s != nil && s.now().Before(s.started.Add(questionTTL))
}

// Open replaces the user's dialog; false when the store is full.
func (s *Dialogs) Open(user int64, d dialog) bool {
	if s == nil {
		return false
	}
	now := s.now()
	ttl := questionTTL
	if d.kind == awaitPhoto {
		ttl = tombstoneTTL
		if d.photoUntil.IsZero() {
			d.photoUntil = now.Add(photoTTL)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.m[user]; !ok && len(s.m) >= s.max {
		s.sweepLocked(now, true)
		if len(s.m) >= s.max {
			return false
		}
	}
	s.m[user] = &dialogEntry{d: d, until: now.Add(ttl)}
	return true
}

// Get returns the user's open dialog, or reports a recently expired question.
func (s *Dialogs) Get(user int64) (dialog, dialogState) {
	if s == nil {
		return dialog{}, dialogNone
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if now.Sub(s.lastSweep) >= time.Minute {
		s.sweepLocked(now, false)
	}
	e, ok := s.m[user]
	switch {
	case !ok:
		return dialog{}, dialogNone
	case e.tomb && now.Before(e.until):
		return dialog{}, dialogExpired
	case e.tomb:
		delete(s.m, user)
		return dialog{}, dialogNone
	case now.Before(e.until):
		return e.d, dialogOpen
	case e.d.question():
		e.tomb, e.until = true, e.until.Add(tombstoneTTL)
		return dialog{}, dialogExpired
	}
	delete(s.m, user) // an expired photo wait leaves nothing
	return dialog{}, dialogNone
}

// photoOpen reports whether d still takes a photo or explains a bare number
// (an awaitPhoto dialog before its photoUntil).
func (s *Dialogs) photoOpen(d dialog) bool {
	return s != nil && d.kind == awaitPhoto && s.now().Before(d.photoUntil)
}

// Clear forgets the user's dialog or tombstone; it reports whether an open
// question was cleared.
func (s *Dialogs) Clear(user int64) bool {
	if s == nil {
		return false
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.m[user]
	if !ok {
		return false
	}
	delete(s.m, user)
	return !e.tomb && e.d.question() && now.Before(e.until)
}

// Len is the number of tracked users (open dialogs and tombstones).
func (s *Dialogs) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.m)
}

// sweepLocked turns expired questions into tombstones and drops what is past
// its time; hard also drops tombstones (room for new questions comes first).
func (s *Dialogs) sweepLocked(now time.Time, hard bool) {
	s.lastSweep = now
	for k, e := range s.m {
		switch {
		case now.Before(e.until) && !(hard && e.tomb):
		case !e.tomb && e.d.question() && !hard:
			e.tomb, e.until = true, e.until.Add(tombstoneTTL)
		default:
			delete(s.m, k)
		}
	}
}
