package notify

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// Scheduler defaults.
const (
	DefaultBatch = 20
	// DefaultDocumentBatch: documents are claimed one at a time (their own
	// lane), so a crashed upload leases a single row.
	DefaultDocumentBatch = 1
	// maxDocumentsPerTick bounds one tick's drain of the document lane.
	maxDocumentsPerTick = 30
	DefaultMaxAttempts  = 8
	DefaultRetention    = 72 * time.Hour // rows older than this are dropped, sent or not
	DefaultLookback     = 24 * time.Hour // a reminder missed for longer (downtime) is skipped
	ReminderHour        = 9              // local time of every reminder
	OverdueWeeks        = 4              // weekly reminders after the due date, at most
	sendTimeout         = 10 * time.Second
	// documentTimeout bounds a send that uploads a file (the monthly backup,
	// a CSV export): the file is rendered while it is uploaded.
	documentTimeout  = 60 * time.Second
	recordTimeout    = 5 * time.Second
	fallbackTimezone = "Asia/Tashkent"
)

// Scheduler enqueues reminders and delivers the outbox. Everything runs on
// the system path (store.WithSystem): it reads across households.
type Scheduler struct {
	Store       *store.Store
	Notifier    Notifier // nil: Disabled
	Log         *slog.Logger
	Now         func() time.Time // nil: time.Now
	Batch       int              // messages per claim; 0: DefaultBatch
	MaxAttempts int              // 0: DefaultMaxAttempts
	Retention   time.Duration    // 0: DefaultRetention
	Lookback    time.Duration    // 0: DefaultLookback
	// Lease overrides both lanes' lease (0: the lane's batch × its send
	// timeout + a minute).
	Lease time.Duration
	// DocumentBatch is the document lane's claim size; 0: DefaultDocumentBatch.
	DocumentBatch int
	// PlanningEvery is how often Run evaluates budget alerts, digests,
	// reports and backups (EnqueuePlanning); 0: DefaultPlanningEvery.
	PlanningEvery time.Duration
}

func (s *Scheduler) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Scheduler) notifier() Notifier {
	if s.Notifier == nil {
		return Disabled{}
	}
	return s.Notifier
}

func orDefault[T int | time.Duration](v, d T) T {
	if v <= 0 {
		return d
	}
	return v
}

func (s *Scheduler) log() *slog.Logger {
	if s.Log == nil {
		return slog.Default()
	}
	return s.Log
}

// Run enqueues reminders and delivers due rows every interval, and drops
// expired rows hourly, until ctx is done. Documents (backups, CSV exports)
// are delivered by a second goroutine on the same interval (their own lane):
// an upload that takes a minute never holds back ordinary messages.
func (s *Scheduler) Run(ctx context.Context, interval time.Duration) {
	var wg sync.WaitGroup
	defer wg.Wait()
	wg.Go(func() { s.runDocuments(ctx, interval) })
	t := time.NewTicker(interval)
	defer t.Stop()
	var lastCleanup, lastPlanning time.Time
	for {
		if n, err := s.EnqueueReminders(ctx); err != nil && ctx.Err() == nil {
			s.log().Error("reminders failed", "error", err)
		} else if n > 0 {
			s.log().Info("reminders enqueued", "count", n)
		}
		if now := s.now(); now.Sub(lastPlanning) >= orDefault(s.PlanningEvery, DefaultPlanningEvery) {
			if n, err := s.EnqueuePlanning(ctx); err != nil && ctx.Err() == nil {
				s.log().Error("planning notifications failed", "error", err)
			} else if n > 0 {
				s.log().Info("planning notifications enqueued", "count", n)
			}
			lastPlanning = now
		}
		// Drain: several batches while they come back full.
		for range 10 {
			sent, failed, err := s.DeliverLane(ctx, LaneMessages)
			if err != nil && ctx.Err() == nil {
				s.log().Error("notification delivery failed", "error", err)
			}
			if failed > 0 {
				s.log().Warn("notifications not delivered", "failed", failed)
			}
			if err != nil || sent+failed < orDefault(s.Batch, DefaultBatch) {
				break
			}
		}
		if now := s.now(); now.Sub(lastCleanup) >= time.Hour {
			if n, err := s.Cleanup(ctx); err != nil && ctx.Err() == nil {
				s.log().Error("notification cleanup failed", "error", err)
			} else if n > 0 {
				s.log().Info("notifications expired", "count", n)
			}
			lastCleanup = now
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// runDocuments is the document lane of Run: every interval it delivers due
// documents one claim at a time until none is left (at most
// maxDocumentsPerTick).
func (s *Scheduler) runDocuments(ctx context.Context, interval time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		for range maxDocumentsPerTick {
			sent, failed, err := s.DeliverLane(ctx, LaneDocuments)
			if err != nil && ctx.Err() == nil {
				s.log().Error("document delivery failed", "error", err)
			}
			if failed > 0 {
				s.log().Warn("documents not delivered", "failed", failed)
			}
			if err != nil || sent+failed < orDefault(s.DocumentBatch, DefaultDocumentBatch) {
				break
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Cleanup deletes rows older than Retention, sent or not; budget alerts
// only after AlertRetention (they remember which levels were sent). It also
// frees the pending keys of rows that will never be tried again.
func (s *Scheduler) Cleanup(ctx context.Context) (int64, error) {
	var n int64
	now := s.now()
	err := s.Store.WithSystem(ctx, func(tx *store.Tx) error {
		var err error
		n, err = tx.DeleteOldNotifications(ctx, db.DeleteOldNotificationsParams{
			Before: now.Add(-orDefault(s.Retention, DefaultRetention)), AlertsBefore: now.Add(-AlertRetention),
		})
		if err != nil {
			return err
		}
		_, err = tx.ReleaseExhaustedPendingKeys(ctx, db.ReleaseExhaustedPendingKeysParams{
			MaxAttempts: int32(orDefault(s.MaxAttempts, DefaultMaxAttempts)), Now: now,
		})
		return err
	})
	return n, err
}

// Lane is one of the outbox's two delivery lanes.
type Lane int

const (
	// LaneMessages: every kind but the documents (Batch rows per claim,
	// the short send timeout).
	LaneMessages Lane = iota
	// LaneDocuments: DocumentKinds (DocumentBatch rows per claim, the long
	// document timeout).
	LaneDocuments
)

// DocumentKinds are the kinds delivered as an uploaded file.
var DocumentKinds = []string{KindHouseholdBackup, KindExportCSV}

// PendingSuffix ends a dedupe key that is taken only while its row waits
// (see the queries): a repeated request is a no-op until the first is done.
const PendingSuffix = ":pending"

func (s *Scheduler) batch(l Lane) int {
	if l == LaneDocuments {
		return orDefault(s.DocumentBatch, DefaultDocumentBatch)
	}
	return orDefault(s.Batch, DefaultBatch)
}

// Backoff is the wait before the next attempt after `attempts` failed ones:
// 1, 2, 4, … minutes, at most an hour.
func Backoff(attempts int) time.Duration {
	if attempts < 1 {
		attempts = 1
	}
	if attempts > 7 {
		return time.Hour
	}
	return min(time.Minute<<(attempts-1), time.Hour)
}

// Deliver sends one bounded batch of due rows without holding a database
// transaction (or a pool connection) while Telegram answers:
//
//  1. claim: one short transaction leases the batch (FOR UPDATE SKIP LOCKED,
//     then send_after = end of the lease and attempts + 1), so concurrent
//     runners — another instance during a deploy — never take the same row;
//     rows that are no longer worth sending are dropped in the same step;
//  2. send each row outside any transaction;
//  3. record each outcome in its own small transaction.
//
// A crash or cancellation between a send and its mark leaves only that row
// leased: it may be sent once more after the lease expires — never the
// batch. On cancellation the rows not yet attempted are given back at once.
// With a disabled notifier nothing is claimed.
//
// Deliver runs one claim of each lane (messages first, then documents); Run
// keeps the lanes apart in two goroutines.
func (s *Scheduler) Deliver(ctx context.Context) (sent, failed int, err error) {
	sent, failed, err = s.DeliverLane(ctx, LaneMessages)
	if err != nil {
		return sent, failed, err
	}
	ds, df, err := s.DeliverLane(ctx, LaneDocuments)
	return sent + ds, failed + df, err
}

// DeliverLane is Deliver for one lane: one claim of that lane's rows only.
func (s *Scheduler) DeliverLane(ctx context.Context, lane Lane) (sent, failed int, err error) {
	n := s.notifier()
	if !n.Enabled() {
		return 0, 0, nil
	}
	maxAttempts := orDefault(s.MaxAttempts, DefaultMaxAttempts)
	rows, err := s.claim(ctx, lane, maxAttempts)
	if err != nil {
		return 0, 0, err
	}
	// Outcomes are recorded even while ctx is being cancelled: a message that
	// went out must be marked, or it is sent again.
	record := func(fn func(ctx context.Context, tx *store.Tx) error) error {
		rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordTimeout)
		defer cancel()
		return s.Store.WithSystem(rctx, func(tx *store.Tx) error { return fn(rctx, tx) })
	}
	for i, r := range rows {
		if ctx.Err() != nil {
			s.release(rows[i:], record)
			return sent, failed, ctx.Err()
		}
		sctx, cancel := context.WithTimeout(ctx, timeoutFor(r.Kind))
		sendErr := n.Notify(sctx, Notification{
			ID: r.ID, HouseholdID: r.HouseholdID, UserID: deref(r.UserID), ChatID: deref(r.ChatID), TelegramID: r.TelegramID,
			Locale: r.Locale, Kind: r.Kind, Payload: json.RawMessage(r.Payload),
			Attempt: int(r.Attempts), CreatedAt: r.CreatedAt,
		})
		cancel()
		if sendErr == nil {
			sent++
			now := s.now()
			if err := record(func(ctx context.Context, tx *store.Tx) error {
				return tx.MarkNotificationSent(ctx, db.MarkNotificationSentParams{Now: &now, ID: r.ID})
			}); err != nil {
				s.release(rows[i+1:], record)
				return sent, failed, err
			}
			continue
		}
		if ctx.Err() != nil {
			// Shutting down mid-send: whether it went out is unknown, so the
			// row keeps its lease; the rest are given back.
			s.release(rows[i+1:], record)
			return sent, failed, ctx.Err()
		}
		failed++
		attempts := int(r.Attempts)
		if errors.Is(sendErr, ErrPermanent) {
			attempts = maxAttempts
		}
		msg := truncate(sendErr.Error(), 300)
		now := s.now()
		if err := record(func(ctx context.Context, tx *store.Tx) error {
			if err := tx.MarkNotificationFailed(ctx, db.MarkNotificationFailedParams{
				Attempts: int32(attempts), LastError: &msg, SendAfter: now.Add(Backoff(attempts)),
				Final: attempts >= maxAttempts, ID: r.ID, ClaimedAttempts: r.Attempts,
			}); err != nil {
				return err
			}
			if errors.Is(sendErr, ErrRecipientGone) {
				// The group cannot receive it any more: the owners get it.
				return groupFallback(ctx, tx, r, now)
			}
			return nil
		}); err != nil {
			s.release(rows[i+1:], record)
			return sent, failed, err
		}
	}
	return sent, failed, nil
}

// lease is how long a claimed row of the lane stays hidden from other
// runners: longer than a whole batch of the lane's sends can take
// (messages: 20 × 10 s + 1 min; documents: 1 × 60 s + 1 min).
func (s *Scheduler) lease(l Lane) time.Duration {
	if s.Lease > 0 {
		return s.Lease
	}
	timeout := sendTimeout
	if l == LaneDocuments {
		timeout = documentTimeout
	}
	return time.Duration(s.batch(l))*timeout + time.Minute
}

// timeoutFor is the send timeout of a row of kind.
func timeoutFor(kind string) time.Duration {
	if kind == KindHouseholdBackup || kind == KindExportCSV {
		return documentTimeout
	}
	return sendTimeout
}

// claim leases a batch and drops the claimed rows that are no longer worth
// sending, in one short transaction; it returns the rows to send in order.
func (s *Scheduler) claim(ctx context.Context, lane Lane, maxAttempts int) ([]db.ClaimDueNotificationsRow, error) {
	var out []db.ClaimDueNotificationsRow
	err := s.Store.WithSystem(ctx, func(tx *store.Tx) error {
		out = out[:0]
		now := s.now()
		rows, err := tx.ClaimDueNotifications(ctx, db.ClaimDueNotificationsParams{
			LeaseUntil: now.Add(s.lease(lane)), Now: now, MaxAttempts: int32(maxAttempts),
			DocumentKinds: DocumentKinds, Documents: lane == LaneDocuments,
			Lim: int32(s.batch(lane)),
		})
		if err != nil {
			return err
		}
		slices.SortFunc(rows, func(a, b db.ClaimDueNotificationsRow) int {
			if c := a.DueAt.Compare(b.DueAt); c != 0 {
				return c
			}
			return cmp.Compare(a.ID, b.ID)
		})
		for _, r := range rows {
			current, err := stillCurrent(ctx, tx, r, now, orDefault(s.Retention, DefaultRetention))
			if err != nil {
				return err
			}
			if !current {
				if err := tx.DropNotification(ctx, db.DropNotificationParams{Now: &now, ID: r.ID}); err != nil {
					return err
				}
				continue
			}
			out = append(out, r)
		}
		return nil
	})
	return out, err
}

// release gives claimed rows that were never attempted back as they were
// (best effort: if it fails, their lease simply expires).
func (s *Scheduler) release(rows []db.ClaimDueNotificationsRow, record func(func(context.Context, *store.Tx) error) error) {
	if len(rows) == 0 {
		return
	}
	err := record(func(ctx context.Context, tx *store.Tx) error {
		for _, r := range rows {
			if err := tx.ReleaseNotification(ctx, db.ReleaseNotificationParams{
				SendAfter: r.DueAt, ID: r.ID, ClaimedAttempts: r.Attempts,
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		s.log().Warn("notification release failed; the lease will expire", "count", len(rows), "error", err)
	}
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = s[:n]
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}

// childTransferSQL: transaction $1 of household $2 is a transfer into an
// account owned by user $3's active membership (a child's wallet).
const childTransferSQL = `
SELECT EXISTS (
  SELECT 1 FROM transactions t
  JOIN accounts a ON a.id = t.to_account_id AND a.household_id = t.household_id
  JOIN memberships m ON m.id = a.owner_member_id AND m.left_at IS NULL
  WHERE t.id = $1 AND t.household_id = $2 AND t.type = 'transfer' AND m.user_id = $3
)`

// stillCurrent re-checks a row before sending. Every kind needs a recipient
// who is still an active member of the household (not archived) with a role
// that can read the ledger; a child (6-bosqich) receives confirmation
// requests only (planning kinds need an owner, see planningCurrent). Beyond that, a confirmation request whose
// transaction is no longer pending for them (decided, edited again, deleted)
// or a reminder of a debt that was settled or closed meanwhile is dropped;
// so is a bill reminder once the bill is paid, a reading reminder once the
// reading exists, a rule reminder once the rule moved on, was paused or
// archived, and an anomaly notice or a photo whose reading was deleted.
// Kinds unknown here are sent as they are (the Notifier decides; the bot
// answers an unknown kind with ErrPermanent, so it is tried once only).
//
// 4-bosqich rows (budget alerts, digests, reports, backups; a group chat or
// an owner) are re-checked by planningCurrent.
//
// The evening reminder (0020) is re-checked by eveningCurrent, before the
// role gate (a child gets it too): the user still has the reminder at the
// payload's hour and is not blocked; the row's membership is still active
// with a role that records (access.WriteWallet) in a household that is not
// archived; it is still the payload's day in the user's time zone and within
// EveningWindow of its hour; and the user has created no transaction since
// that local midnight in any household.
func stillCurrent(ctx context.Context, tx *store.Tx, r db.ClaimDueNotificationsRow, now time.Time, retention time.Duration) (bool, error) {
	if current, handled, err := planningCurrent(ctx, tx, r, now, retention); handled || err != nil {
		return current, err
	}
	if r.UserID == nil {
		return false, nil // a chat row of a kind no group receives
	}
	uid := *r.UserID
	if current, handled, err := eveningCurrent(ctx, tx, r, uid, now); handled || err != nil {
		return current, err
	}
	role, err := tx.RecipientRole(ctx, db.RecipientRoleParams{HouseholdID: r.HouseholdID, UserID: &uid})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	switch rm := (access.Membership{Role: role}); {
	case rm.IsChild():
		// 6-bosqich: a child receives only the confirmation requests of
		// transfers into its wallet (and, from 0011, the pocket money notices
		// of such transfers); nothing else about the household.
		if r.Kind != KindConfirmRequest && r.Kind != KindPocketMoney {
			return false, nil
		}
	case !rm.Can(access.ReadLedger):
		return false, nil
	}
	// A reminder goes to someone who can act on it (the role may have
	// changed since it was queued): bills and readings to owners and adults,
	// a rule's due date to a member who may pay or skip it.
	switch r.Kind {
	case KindUtilityBill, KindUtilityReading:
		if !(access.Membership{Role: role}).Can(access.ManageLedger) {
			return false, nil
		}
	case KindRecurringDue:
		if !(access.Membership{Role: role}).Can(access.WriteTransactions) {
			return false, nil
		}
	}
	if current, handled, err := pocketCurrent(ctx, tx, r, uid, role); handled || err != nil {
		return current, err
	}
	if current, handled, err := utilityCurrent(ctx, tx, r); handled || err != nil {
		return current, err
	}
	if current, handled, err := circleCurrent(ctx, tx, r); handled || err != nil {
		return current, err
	}
	var p struct {
		TransactionID int64 `json:"transactionId"`
		DebtID        int64 `json:"debtId"`
	}
	switch r.Kind {
	case KindConfirmRequest:
		if err := json.Unmarshal(r.Payload, &p); err != nil {
			return false, nil
		}
		if role == access.RoleChild {
			// Only a transfer into the child's own wallet (what it can see).
			var mine bool
			if err := tx.Raw.QueryRow(ctx, childTransferSQL, p.TransactionID, r.HouseholdID, uid).Scan(&mine); err != nil || !mine {
				return false, err
			}
		}
		return tx.ConfirmRequestCurrent(ctx, db.ConfirmRequestCurrentParams{TransactionID: p.TransactionID, UserID: &uid, ID: r.ID})
	case KindDebtDue, KindDebtPlan:
		if err := json.Unmarshal(r.Payload, &p); err != nil {
			return false, nil
		}
		return tx.DebtReminderCurrent(ctx, p.DebtID)
	}
	return true, nil
}

// ── Reminders ───────────────────────────────────────────────────────────────

// Occurrence is one reminder of a debt.
type Occurrence struct {
	Kind  string    // KindDebtDue or KindDebtPlan
	Stage string    // StageBefore, StageDue, StageOverdue, StageDay
	Week  int       // overdue: 1..OverdueWeeks
	Date  time.Time // the due date or the plan payment date (civil date, UTC midnight)
	At    time.Time // when it fires (ReminderHour local time)
}

// Key is the occurrence's dedupe key for debtID.
func (o Occurrence) Key(debtID int64) string {
	k := o.Kind + ":" + strconv.FormatInt(debtID, 10) + ":" + o.Date.Format(time.DateOnly) + ":" + o.Stage
	if o.Week > 0 {
		k += ":" + strconv.Itoa(o.Week)
	}
	return k
}

func civil(d time.Time) (int, time.Month, int) { return d.Year(), d.Month(), d.Day() }

func at(y int, m time.Month, d int, loc *time.Location) time.Time {
	return time.Date(y, m, d, ReminderHour, 0, 0, 0, loc)
}

// Occurrences returns the reminders of a debt that fire in (now−lookback, now].
// dueOn is a civil date (as pgx scans a DATE: midnight UTC); planDay is 1..28.
//
//   - due date: 3 days before, on the day, then weekly up to OverdueWeeks times;
//   - payment plan: the day before and on planDay, every month.
//
// All at ReminderHour in loc. Whether the debt is open with a balance is the
// caller's filter.
func Occurrences(dueOn *time.Time, planDay *int32, loc *time.Location, now time.Time, lookback time.Duration) []Occurrence {
	var all []Occurrence
	if dueOn != nil {
		y, m, d := civil(dueOn.UTC())
		date := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
		all = append(all,
			Occurrence{Kind: KindDebtDue, Stage: StageBefore, Date: date, At: at(y, m, d-3, loc)},
			Occurrence{Kind: KindDebtDue, Stage: StageDue, Date: date, At: at(y, m, d, loc)},
		)
		for w := 1; w <= OverdueWeeks; w++ {
			all = append(all, Occurrence{Kind: KindDebtDue, Stage: StageOverdue, Week: w, Date: date, At: at(y, m, d+7*w, loc)})
		}
	}
	if planDay != nil && *planDay >= 1 && *planDay <= 28 {
		ly, lm, _ := now.In(loc).Date()
		for _, off := range []int{-1, 0, 1} { // the previous, this and the next month's payment
			p := time.Date(ly, lm+time.Month(off), int(*planDay), 0, 0, 0, 0, time.UTC)
			y, m, d := civil(p)
			all = append(all,
				Occurrence{Kind: KindDebtPlan, Stage: StageBefore, Date: p, At: at(y, m, d-1, loc)},
				Occurrence{Kind: KindDebtPlan, Stage: StageDay, Date: p, At: at(y, m, d, loc)},
			)
		}
	}
	out := all[:0]
	for _, o := range all {
		if !o.At.After(now) && o.At.After(now.Add(-lookback)) {
			out = append(out, o)
		}
	}
	return out
}

func location(tz string) *time.Location {
	if loc, err := time.LoadLocation(tz); err == nil {
		return loc
	}
	loc, err := time.LoadLocation(fallbackTimezone)
	if err != nil {
		return time.FixedZone("UTC+5", 5*3600)
	}
	return loc
}

// EnqueueReminders enqueues the reminders due now for every open external
// debt with a due date or a payment plan and a non-zero balance, (from
// 3-bosqich) for utility services and recurring rules, circles, gaps and
// pocket money rules, and the evening reminders (0020). Repeated runs are
// no-ops thanks to the dedupe keys. It returns how many rows were inserted.
func (s *Scheduler) EnqueueReminders(ctx context.Context) (int, error) {
	now := s.now()
	lookback := orDefault(s.Lookback, DefaultLookback)
	inserted := 0
	err := s.Store.WithSystem(ctx, func(tx *store.Tx) error {
		debts, err := tx.ListReminderDebts(ctx)
		if err != nil {
			return err
		}
		for _, d := range debts {
			occ := Occurrences(d.DueOn, d.PlanDay, location(d.Timezone), now, lookback)
			for _, o := range occ {
				payload, err := reminderPayload(d, o)
				if err != nil {
					return err
				}
				ok, err := Enqueue(ctx, tx, d.HouseholdID, d.UserID, o.Kind, payload, o.Key(d.ID), o.At)
				if err != nil {
					return fmt.Errorf("enqueue reminder for debt %d: %w", d.ID, err)
				}
				if ok {
					inserted++
				}
			}
		}
		n, err := enqueueUtilityReminders(ctx, tx, now, lookback)
		inserted += n
		if err != nil {
			return err
		}
		n, err = enqueueCircleReminders(ctx, tx, now, lookback)
		inserted += n
		if err != nil {
			return err
		}
		n, err = enqueueGapReminders(ctx, tx, now, lookback)
		inserted += n
		if err != nil {
			return err
		}
		n, err = enqueuePocketReminders(ctx, tx, now, lookback)
		inserted += n
		if err != nil {
			return err
		}
		n, err = enqueueEveningReminders(ctx, tx, now)
		inserted += n
		return err
	})
	return inserted, err
}

func reminderPayload(d db.ListReminderDebtsRow, o Occurrence) (any, error) {
	deref := func(p *string) string {
		if p == nil {
			return ""
		}
		return *p
	}
	var cp int64
	if d.CounterpartyID != nil {
		cp = *d.CounterpartyID
	}
	switch o.Kind {
	case KindDebtDue:
		return DebtDuePayload{
			HouseholdID: d.HouseholdID, DebtID: d.ID, Stage: o.Stage, OverdueWeek: o.Week,
			DueOn: o.Date.Format(time.DateOnly), Direction: deref(d.Direction), Currency: d.Currency,
			BalanceMinor: d.BalanceMinor, CounterpartyID: cp, CounterpartyName: d.CounterpartyName, Title: d.Title,
		}, nil
	case KindDebtPlan:
		var amt int64
		if d.PlanAmountMinor != nil {
			amt = *d.PlanAmountMinor
		}
		return DebtPlanPayload{
			HouseholdID: d.HouseholdID, DebtID: d.ID, Stage: o.Stage, PaymentOn: o.Date.Format(time.DateOnly),
			PlanAmountMinor: amt, Direction: deref(d.Direction), Currency: d.Currency,
			BalanceMinor: d.BalanceMinor, CounterpartyID: cp, CounterpartyName: d.CounterpartyName, Title: d.Title,
		}, nil
	}
	return nil, fmt.Errorf("notify: unknown reminder kind %q", o.Kind)
}
