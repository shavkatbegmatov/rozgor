package bot

import (
	mrand "math/rand/v2"
	"slices"
	"sync"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/meter"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/utility"
)

// askKind is what the user's next message is for.
type askKind uint8

const (
	askNone          askKind = iota
	askBillAmount            // the amount paid for a utility service (target: service, due: billing date)
	askRuleAmount            // the amount of a recurring rule's due date (target: rule, due)
	askReading               // a meter reading (target: service)
	askReadingReset          // confirm a reading below the previous one (target: service, value)
	askReceiptAmount         // the sum of a receipt's draft (target: the draft's token; 6-bosqich)
	// awaitPhoto is not a question: a reading was just saved. Until
	// photoUntil a photo is attached to it (reading; 0 once one is) and a
	// bare number is explained instead of becoming an expense; for the
	// dialog's whole life the message that gave the reading (answer) is
	// recognised if Telegram delivers it again.
	awaitPhoto
	askSecretDate // the reveal date of a secret expense's draft (target: the draft's token; /sirli)
	// answered is not a question: one was just answered and recorded (a
	// secret expense's date). For tombstoneTTL the message that answered
	// (answer) is recognised if Telegram delivers it again — a typed
	// "15.12" must not become an expense of 15,12 soʻm; any other text
	// ends it.
	answered
	askShoppingAmount // the total paid for a shopping list's purchase (target: the draft's token; shopping.go)
)

// dialog is one open follow-up of a user: small and plain, nothing escaped.
type dialog struct {
	kind       askKind
	hh         int64
	target     int64 // utility service, recurring rule or draft token
	due        time.Time
	value      meter.Quantity
	reading    int64
	answer     int       // the message that answered (askReadingReset, awaitPhoto, answered)
	photoUntil time.Time // awaitPhoto: photos and bare numbers are about the reading until then
}

// question reports whether the next text message answers this dialog.
func (d dialog) question() bool {
	return d.kind != askNone && d.kind != awaitPhoto && d.kind != answered
}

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
	switch d.kind {
	case awaitPhoto:
		ttl = tombstoneTTL
		if d.photoUntil.IsZero() {
			d.photoUntil = now.Add(photoTTL)
		}
	case answered:
		ttl = tombstoneTTL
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

// ── Smart-entry drafts (6-bosqich) ──────────────────────────────────────────

// draftKind is where a draft was read from.
type draftKind uint8

const (
	draftBank     draftKind = iota + 1 // a bank notification
	draftReceipt                       // a fiscal receipt's QR link
	draftSecret                        // a secret expense typed after /sirli (secret.go)
	draftBatch                         // several forwarded bank messages at once (bank_lists.go)
	draftBalances                      // a bank's balance list (bank_lists.go)
	draftLines                         // several entries typed in one message, one per line (entry_lists.go)
	draftTyped                         // one line of a draftLines list, opened on its own (entry_lists.go)
	draftShopping                      // the bought items of the shopping list, recorded as one expense (shopping.go)
)

// isList reports whether a draft of kind k stands for a list (in memory: one
// per user and kind, dropped last when the user's drafts are too many).
func isList(k draftKind) bool { return k == draftBatch || k == draftBalances || k == draftLines }

// smartDraft is a transaction the user has not saved yet, read from a bank
// message or a receipt, typed after /sirli or typed as one line of several.
// It holds only what was parsed (never the message's text): nothing is
// written to the ledger before "Saqlash" (a secret expense: before its date
// is chosen). A bank message's draft and a list of them are stored for
// storedDraftTTL (draft_store.go: a new field of those goes there too); the
// other kinds live in memory for draftTTL.
type smartDraft struct {
	token             int64 // random id in the buttons' callback data
	kind              draftKind
	hh                int64
	typ               string // ledger.TypeExpense or TypeIncome
	amount            int64
	currency          string
	occurredAt        *time.Time
	arrived           *time.Time // bank: when the message came, if it does not say when the money moved (when)
	card              string     // last four digits ("" none)
	merchant          string
	accountID         int64  // 0: the user still has to choose
	categoryID        int64  // 0: the catch-all of the kind when saved
	learned           bool   // the category came from the merchant's learned phrase
	catFrom           string // bank: it came from a note rule or the entries of this merchant (ledger.CategorySource…, "" otherwise)
	ruleTransfer      int64  // bank: a note rule says it is a transfer with this account (0: none)
	picked            bool   // the user chose the category: the merchant is remembered
	balanceAfter      *int64
	suggestedTransfer bool
	assumed           bool // bank: the message does not say the direction, typ is what it usually means
	cashback          int64
	cashbackAccountID int64 // 0: skip cashback income on save
	possibleDupID     int64
	clientID          string // bank: the content-derived idempotency key
	// Bank: a transfer (bank_moves.go) to the account other (an expense) or
	// from it (an income); 0: an ordinary entry. moveBy: who said so.
	other        int64
	otherBalance *int64 // what the other half's message says of that account
	moveBy       string
	asks         string // the member who will be asked to confirm; not stored: looked up for each view
	receiptRef   string // receipt: transactions.receipt_ref
	url          string // receipt: the link rebuilt from its parts
	// Receipt fetched from the tax system on the user's request: the shop
	// (the note when saved; never a remembered phrase) and its lines.
	fetched bool
	shop    string
	items   []ledger.ReceiptItemInput
	// Secret expense (draftSecret): the note and the names shown to the
	// author (their own private chat), and once saved the transaction and
	// its reveal date (a civil date) — a draft stays until it expires, so a
	// second press shows the saved expense instead of writing again.
	// A typed line (draftTyped) keeps its cleaned note and small too.
	note     string
	catName  string
	accName  string
	fallback bool // the category is the catch-all
	small    bool // a whole soʻm amount under 1000, typed plain: probably a slip
	savedTx  int64
	until    time.Time
	// A typed line (draftTyped): the utility service its words name (only
	// what the link rule reads: id, kind, name, category), linked only while
	// the category written allows it (linkFor; nil: none).
	link *utility.UtilityService
	// A list of bank messages (draftBatch: each one's draft, never its text;
	// dropped: how many did not fit), a list of typed lines (draftLines: each
	// readable one's draft, the unreadable ones clipped to unreadRunes for
	// display — the user's own words — and dropped: how many lines were not
	// read) or a bank's balance list (draftBalances: occurredAt is when the
	// bank sent it, nil unknown).
	batch    []batchItem
	unread   []string
	dropped  int
	balances []cardBalance
	// A shopping list's purchase (draftShopping): the bought items it
	// records and their titles as shown; the note is the list service's.
	// Once saved, savedTx: a second press shows it instead of writing.
	listItems  []int64
	listTitles []string
}

// when is the draft's time as far as it is known: the message's own, else
// when the message came — a draft may be saved days later, and its money did
// not move then. nil: unknown (the moment of saving).
func (d smartDraft) when() *time.Time {
	if d.occurredAt != nil {
		return d.occurredAt
	}
	return d.arrived
}

// writtenAt is the time the draft is recorded with at now: when, unless it is
// in the future (nil: now).
func (d smartDraft) writtenAt(now time.Time) *time.Time {
	t := d.when()
	if t == nil || t.After(now.Add(time.Hour)) {
		return nil
	}
	at := *t
	return &at
}

// shownAt is the time a draft names to the user: the message's own; the day
// it came only once that is no longer today (loc: now's location).
func (d smartDraft) shownAt(now time.Time) *time.Time {
	if d.occurredAt == nil && d.arrived != nil {
		if today, _ := dayBounds(now); !d.arrived.Before(today) {
			return nil
		}
	}
	return d.when()
}

// Limits of the drafts in memory: one is kept draftTTL (time enough to check
// it), each user has at most draftsPerUser open at once (older ones are
// dropped first) and at most maxDraftUsers users are tracked. The stored
// drafts have their own (draft_store.go).
const (
	draftTTL      = 30 * time.Minute
	draftsPerUser = 20
	maxDraftUsers = 2000
	maxDraftToken = 1_000_000_000 // tokens are 1..999 999 999 (nine digits)
)

type draftEntry struct {
	d     smartDraft
	until time.Time
}

// Drafts keeps open drafts per Telegram user in memory (a restart forgets
// them; their buttons then say the draft is gone): every kind that is not
// stored, and all of them when there is no DraftStore. Its tokens are below
// storedTokenMin.
type Drafts struct {
	now   func() time.Time
	token func() int64

	mu sync.Mutex
	m  map[int64][]draftEntry
}

// NewDrafts returns an empty store; now nil is time.Now.
func NewDrafts(now func() time.Time) *Drafts {
	if now == nil {
		now = time.Now
	}
	return &Drafts{now: now, token: func() int64 { return mrand.Int64N(storedTokenMin-1) + 1 }, m: map[int64][]draftEntry{}}
}

// Open stores d for user under a new token and returns the stored draft;
// false when the store is full.
func (s *Drafts) Open(user int64, d smartDraft) (smartDraft, bool) {
	if s == nil {
		return d, false
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.liveLocked(user, now)
	if len(list) == 0 && len(s.m) >= maxDraftUsers {
		for k := range s.m {
			s.liveLocked(k, now)
		}
		if len(s.m) >= maxDraftUsers {
			return d, false
		}
	}
	for {
		d.token = s.token()
		dup := false
		for _, e := range list {
			dup = dup || e.d.token == d.token
		}
		if !dup {
			break
		}
	}
	if isList(d.kind) {
		// One list of each kind: the newer replaces the older.
		list = slices.DeleteFunc(list, func(e draftEntry) bool { return e.d.kind == d.kind })
	}
	for len(list) >= draftsPerUser {
		// The oldest goes first; a list (it stands for many messages) last.
		i := max(slices.IndexFunc(list, func(e draftEntry) bool { return !isList(e.d.kind) }), 0)
		list = slices.Delete(list, i, i+1)
	}
	s.m[user] = append(list, draftEntry{d: d, until: now.Add(draftTTL)})
	return d, true
}

// Get returns the user's open draft with this token in household hh.
func (s *Drafts) Get(user, hh, token int64) (smartDraft, bool) {
	if s == nil {
		return smartDraft{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, e := range s.liveLocked(user, s.now()) {
		if e.d.token == token && e.d.hh == hh {
			return e.d, true
		}
	}
	return smartDraft{}, false
}

// Put replaces the user's open draft with d's token (a correction); false
// when it is gone.
func (s *Drafts) Put(user int64, d smartDraft) bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.liveLocked(user, s.now())
	for i := range list {
		if list[i].d.token == d.token && list[i].d.hh == d.hh {
			list[i].d = d
			return true
		}
	}
	return false
}

// Close forgets the user's draft with this token; it reports whether it was open.
func (s *Drafts) Close(user, token int64) bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.liveLocked(user, s.now())
	for i := range list {
		if list[i].d.token == token {
			list = append(list[:i:i], list[i+1:]...)
			if len(list) == 0 {
				delete(s.m, user)
			} else {
				s.m[user] = list
			}
			return true
		}
	}
	return false
}

// liveLocked drops the user's expired drafts and returns the rest.
func (s *Drafts) liveLocked(user int64, now time.Time) []draftEntry {
	list := s.m[user]
	out := list[:0]
	for _, e := range list {
		if now.Before(e.until) {
			out = append(out, e)
		}
	}
	if len(out) == 0 {
		delete(s.m, user)
		return nil
	}
	s.m[user] = out
	return out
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
