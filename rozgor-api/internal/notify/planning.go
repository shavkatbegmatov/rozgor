package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// 4-bosqich notification kinds. The scheduler creates them (system path,
// EnqueuePlanning); from the user path only export_csv and household_backup
// (/nusxa) can be queued, for the requester, and never a row for a group
// chat. Payloads are small; the bot renders the message from live data when
// it delivers the row.
//
// Recipients: a row is either for the household's linked Telegram group
// (Notification.ChatID) or for one owner (Notification.UserID). Each is
// re-checked at delivery (planningCurrent): the group must still be linked
// (and, for the reports, the setting still on), an owner must still be an
// owner of the active household. A budget alert, a monthly or a year report
// the group can no longer receive (unlinked, moved, re-linked, the bot
// removed: a reason about the group, not the message) goes to the owners
// instead (groupFallback), under the same key.
const (
	// KindBudgetAlert: a budget's spending in the current month reached its
	// alert percentage (LevelAlert) or 100 % (LevelLimit)
	// (BudgetAlertPayload). Once per budget, month and level, whoever the
	// recipient was: to the group when one is linked, else (or when the
	// group cannot get it) to every owner. A budget that reaches 100 % before
	// its alert was sent gets only the LevelLimit one. Dropped at delivery when the budget was archived, its
	// amount raised above the spending, or the month is over.
	KindBudgetAlert = "budget_alert"
	// KindWeeklyDigest: the week's summary (WeeklyDigestPayload), Sunday at
	// DigestHour local time, to the linked group with weekly digests on;
	// nobody else gets it. Once per household and week, whatever happens to
	// the link. Not sent for a week without transactions.
	KindWeeklyDigest = "weekly_digest"
	// KindMonthlyReport: the report of the month that ended
	// (MonthlyReportPayload), on the first day of the month at ReportHour
	// local time: to the linked group with monthly reports on, otherwise to
	// every owner privately (also when the group cannot get it). Once per
	// household and month, whatever happens to the link (a group unlinked
	// after it got the report sends the owners no copy). Not sent for a
	// month without transactions.
	KindMonthlyReport = "monthly_report"
	// KindYearReport: «Yil yakuni» of the year that ended (YearReportPayload;
	// planning.Service.Year), on 1 January at YearReportHour local time. It
	// goes where the monthly report goes, under the same setting: to the
	// linked group with monthly reports on, otherwise to every owner privately
	// (also when the group cannot get it). Once per household and year,
	// whatever happens to the link. Not sent for a year without transactions.
	KindYearReport = "year_report"
	// KindHouseholdBackup asks the bot to send one owner the household's JSON
	// export as a document (HouseholdBackupPayload; planning.Service.
	// ExportHouseholdJSON as that owner), on the first day of the month at
	// BackupHour local time. Households without any transaction get none.
	// From the user path an owner queues one with /nusxa (planning.Service.
	// RequestBackup; at most one pending per owner and household). The
	// recipient must still be an owner at delivery.
	KindHouseholdBackup = "household_backup"
	// KindExportCSV asks the bot to send the requester (UserID) the
	// transactions export of [From, To) as a document (ExportCSVPayload;
	// planning.Service.ExportTransactionsCSV, or ExportTransactionsXLSX when
	// the payload's format is "xlsx", as that user). Enqueued on the user
	// path by POST …/export/transactions/send: files cannot be downloaded
	// inside Telegram on phones. At most one pending per user, household and
	// format.
	//
	// Both document kinds (DocumentKinds) are delivered in their own lane.
	KindExportCSV = "export_csv"
)

// Budget alert levels.
const (
	LevelAlert = "alert" // alertPercent reached
	LevelLimit = "limit" // 100 % reached
)

// Planning schedule (household local time) and defaults.
const (
	DigestHour     = 20 // Sunday evening
	ReportHour     = 9  // first day of the month
	BackupHour     = 10 // first day of the month
	YearReportHour = 12 // 1 January, after that day's monthly report and backup
	digestDay      = time.Sunday
	reportLabel    = "2006-01"
	// DefaultPlanningEvery: how often budget alerts and the timed planning
	// notifications are evaluated.
	DefaultPlanningEvery = 5 * time.Minute
	// AlertRetention: how long budget-alert rows are kept (they are the
	// memory of which levels were sent this month); longer than any month.
	AlertRetention = 40 * 24 * time.Hour
)

// BudgetAlertPayload: the budget BudgetID (CategoryID nil: the general
// limit) reached Level in Month. AmountMinor and SpentMinor are the values
// when it was enqueued; render from live data
// (planning.Service.BudgetStatus).
type BudgetAlertPayload struct {
	HouseholdID  int64  `json:"householdId"`
	BudgetID     int64  `json:"budgetId"`
	CategoryID   *int64 `json:"categoryId"`
	Currency     string `json:"currency"`
	Month        string `json:"month"` // YYYY-MM, household time zone
	Level        string `json:"level"` // alert | limit
	AlertPercent int    `json:"alertPercent"`
	AmountMinor  int64  `json:"amountMinor"`
	SpentMinor   int64  `json:"spentMinor"`
}

// WeeklyDigestPayload: the week [From, To) (Monday 00:00 to the next Monday
// 00:00 local time; RFC 3339, UTC). Render with planning.Service.Digest.
type WeeklyDigestPayload struct {
	HouseholdID int64     `json:"householdId"`
	WeekStart   string    `json:"weekStart"` // YYYY-MM-DD, the Monday
	From        time.Time `json:"from"`
	To          time.Time `json:"to"`
}

// MonthlyReportPayload: the month Month = [From, To) that ended. Render with
// planning.Service.Digest.
type MonthlyReportPayload struct {
	HouseholdID int64     `json:"householdId"`
	Month       string    `json:"month"` // YYYY-MM
	From        time.Time `json:"from"`
	To          time.Time `json:"to"`
}

// YearReportPayload: the year Year = [From, To) (1 January 00:00 local time
// to the next 1 January; RFC 3339, UTC) that ended. Render with
// planning.Service.Year.
type YearReportPayload struct {
	HouseholdID int64     `json:"householdId"`
	Year        int       `json:"year"`
	From        time.Time `json:"from"`
	To          time.Time `json:"to"`
}

// HouseholdBackupPayload: send the household's JSON export to the
// recipient (an owner) as a document. On is the first day of the month the
// backup is for (YYYY-MM-DD). Requested: the owner asked for it (/nusxa)
// rather than the monthly schedule.
type HouseholdBackupPayload struct {
	HouseholdID int64  `json:"householdId"`
	On          string `json:"on"`
	Requested   bool   `json:"requested,omitempty"`
}

// ExportCSVPayload: the transactions of [From, To) (RFC 3339, UTC). Format
// is the file's: "" (CSV, as before formats existed) or "xlsx" (Excel).
type ExportCSVPayload struct {
	HouseholdID int64     `json:"householdId"`
	From        time.Time `json:"from"`
	To          time.Time `json:"to"`
	Format      string    `json:"format,omitempty"`
}

func deref(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}

// Window is one timed planning notification of a household.
type Window struct {
	Kind     string
	At       time.Time // when it fires
	From, To time.Time // the period it is about
	Label    string    // weekStart (YYYY-MM-DD), month (YYYY-MM), backup day (YYYY-MM-DD) or year (YYYY)
}

// PlanningWindows returns the digest, the reports and the backup of a
// household whose firing time lies in (now−lookback, now], in loc.
func PlanningWindows(loc *time.Location, now time.Time, lookback time.Duration) []Window {
	local := now.In(loc)
	y, m, d := local.Date()
	var all []Window

	// The latest Sunday DigestHour at or before now.
	back := (int(local.Weekday()) - int(digestDay) + 7) % 7
	sun := time.Date(y, m, d-back, DigestHour, 0, 0, 0, loc)
	if sun.After(now) {
		sun = time.Date(y, m, d-back-7, DigestHour, 0, 0, 0, loc)
	}
	sy, sm, sd := sun.Date()
	monday := time.Date(sy, sm, sd-6, 0, 0, 0, 0, loc)
	all = append(all, Window{
		Kind: KindWeeklyDigest, At: sun, From: monday, To: time.Date(sy, sm, sd+1, 0, 0, 0, 0, loc),
		Label: monday.Format(time.DateOnly),
	})

	first := time.Date(y, m, 1, 0, 0, 0, 0, loc)
	prev := time.Date(y, m-1, 1, 0, 0, 0, 0, loc)
	all = append(all,
		Window{Kind: KindMonthlyReport, At: time.Date(y, m, 1, ReportHour, 0, 0, 0, loc), From: prev, To: first, Label: prev.Format(reportLabel)},
		Window{Kind: KindHouseholdBackup, At: time.Date(y, m, 1, BackupHour, 0, 0, 0, loc), From: prev, To: first, Label: first.Format(time.DateOnly)},
		Window{
			Kind: KindYearReport, At: time.Date(y, time.January, 1, YearReportHour, 0, 0, 0, loc),
			From: time.Date(y-1, time.January, 1, 0, 0, 0, 0, loc), To: time.Date(y, time.January, 1, 0, 0, 0, 0, loc),
			Label: strconv.Itoa(y - 1),
		},
	)
	out := all[:0]
	for _, w := range all {
		if !w.At.After(now) && w.At.After(now.Add(-lookback)) {
			out = append(out, w)
		}
	}
	return out
}

// Key is the window's dedupe key for a household.
func (w Window) Key(householdID int64) string {
	return w.Kind + ":" + strconv.FormatInt(householdID, 10) + ":" + w.Label
}

// BudgetAlertKey is the dedupe key of a budget alert.
func BudgetAlertKey(budgetID int64, month, level string) string {
	return KindBudgetAlert + ":" + strconv.FormatInt(budgetID, 10) + ":" + month + ":" + level
}

// EnqueuePlanning enqueues the 4-bosqich notifications due now: budget
// alerts (for all households in one query), weekly digests, monthly and
// year reports and monthly backups. Repeated runs insert nothing new. It returns how many
// rows were inserted.
func (s *Scheduler) EnqueuePlanning(ctx context.Context) (int, error) {
	now := s.now()
	lookback := orDefault(s.Lookback, DefaultLookback)
	inserted := 0
	err := s.Store.WithSystem(ctx, func(tx *store.Tx) error {
		if err := tx.LockPlanningEnqueue(ctx); err != nil {
			return err
		}
		households, err := tx.ListPlanningHouseholds(ctx)
		if err != nil {
			return err
		}
		chats := make(map[int64]db.ListPlanningHouseholdsRow, len(households))
		zones := make([]string, 0, len(households))
		for _, h := range households {
			if h.ChatID != nil {
				chats[h.ID] = h
			}
			zones = append(zones, h.Timezone)
		}
		// Time zones PostgreSQL does not know are read as the default in SQL
		// (writes validate against PostgreSQL; this covers older rows).
		bad, err := store.UnknownTimezones(ctx, tx, zones)
		if err != nil {
			return err
		}
		n, err := enqueueBudgetAlerts(ctx, tx, now, chats, bad)
		inserted += n
		if err != nil {
			return err
		}
		for _, h := range households {
			n, err := enqueueWindows(ctx, tx, h, now, lookback)
			inserted += n
			if err != nil {
				return err
			}
		}
		return nil
	})
	return inserted, err
}

func enqueueBudgetAlerts(ctx context.Context, tx *store.Tx, now time.Time, chats map[int64]db.ListPlanningHouseholdsRow, badZones []string) (int, error) {
	if badZones == nil {
		badZones = []string{}
	}
	cands, err := tx.ListBudgetAlertCandidates(ctx, db.ListBudgetAlertCandidatesParams{Now: now, BadZones: badZones})
	if err != nil {
		return 0, err
	}
	inserted := 0
	taken := func(hh int64, key string) (bool, error) {
		return tx.NotificationKeyTaken(ctx, db.NotificationKeyTakenParams{HouseholdID: hh, DedupeKey: key})
	}
	for _, c := range cands {
		limitKey := BudgetAlertKey(c.ID, c.Month, LevelLimit)
		done, err := taken(c.HouseholdID, limitKey)
		if err != nil || done {
			if err != nil {
				return inserted, err
			}
			continue
		}
		level, key := LevelLimit, limitKey
		if c.SpentMinor < c.AmountMinor {
			level, key = LevelAlert, BudgetAlertKey(c.ID, c.Month, LevelAlert)
			if done, err := taken(c.HouseholdID, key); err != nil || done {
				if err != nil {
					return inserted, err
				}
				continue
			}
		}
		p := BudgetAlertPayload{
			HouseholdID: c.HouseholdID, BudgetID: c.ID, CategoryID: c.CategoryID, Currency: c.Currency, Month: c.Month,
			Level: level, AlertPercent: int(c.AlertPercent), AmountMinor: c.AmountMinor, SpentMinor: c.SpentMinor,
		}
		n, err := deliverTo(ctx, tx, c.HouseholdID, chats[c.HouseholdID].ChatID, KindBudgetAlert, p, key, now)
		inserted += n
		if err != nil {
			return inserted, fmt.Errorf("enqueue alert for budget %d: %w", c.ID, err)
		}
	}
	return inserted, nil
}

// deliverTo enqueues one row for the group chat when chatID is set, else one
// per owner.
func deliverTo(ctx context.Context, tx *store.Tx, householdID int64, chatID *int64, kind string, payload any, key string, at time.Time) (int, error) {
	if chatID != nil {
		ok, err := EnqueueChat(ctx, tx, householdID, *chatID, kind, payload, key, at)
		if ok {
			return 1, err
		}
		return 0, err
	}
	return toOwners(ctx, tx, householdID, kind, payload, key, at)
}

func toOwners(ctx context.Context, tx *store.Tx, householdID int64, kind string, payload any, key string, at time.Time) (int, error) {
	owners, err := tx.ListHouseholdOwnerUsers(ctx, householdID)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, u := range owners {
		ok, err := Enqueue(ctx, tx, householdID, u, kind, payload, key, at)
		if err != nil {
			return n, err
		}
		if ok {
			n++
		}
	}
	return n, nil
}

// everything is the "any transaction at all" range of the backup check.
var everything = [2]time.Time{time.Date(1, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)}

func enqueueWindows(ctx context.Context, tx *store.Tx, h db.ListPlanningHouseholdsRow, now time.Time, lookback time.Duration) (int, error) {
	inserted := 0
	for _, w := range PlanningWindows(location(h.Timezone), now, lookback) {
		var chat *int64
		switch w.Kind {
		case KindWeeklyDigest:
			if h.ChatID == nil || !h.WeeklyDigest {
				continue // the digest is for the group only
			}
			chat = h.ChatID
		case KindMonthlyReport, KindYearReport: // the year report follows the monthly one's setting
			if h.ChatID != nil && h.MonthlyReport {
				chat = h.ChatID
			}
		}
		if w.Kind != KindHouseholdBackup {
			// One digest and one report per household and period, whatever
			// happened to the link since (re-linked, moved to a supergroup,
			// unlinked after the group got it).
			taken, err := tx.NotificationKeyTaken(ctx, db.NotificationKeyTakenParams{HouseholdID: h.ID, DedupeKey: w.Key(h.ID)})
			if err != nil {
				return inserted, err
			}
			if taken {
				continue
			}
		}
		from, to := w.From, w.To
		if w.Kind == KindHouseholdBackup {
			from, to = everything[0], everything[1]
		}
		active, err := tx.HouseholdHasTransactions(ctx, db.HouseholdHasTransactionsParams{HouseholdID: h.ID, FromAt: from, ToAt: to})
		if err != nil {
			return inserted, err
		}
		if !active {
			continue
		}
		var payload any
		switch w.Kind {
		case KindWeeklyDigest:
			payload = WeeklyDigestPayload{HouseholdID: h.ID, WeekStart: w.Label, From: w.From.UTC(), To: w.To.UTC()}
		case KindMonthlyReport:
			payload = MonthlyReportPayload{HouseholdID: h.ID, Month: w.Label, From: w.From.UTC(), To: w.To.UTC()}
		case KindYearReport:
			payload = YearReportPayload{HouseholdID: h.ID, Year: w.From.Year(), From: w.From.UTC(), To: w.To.UTC()}
		case KindHouseholdBackup:
			payload = HouseholdBackupPayload{HouseholdID: h.ID, On: w.Label}
		}
		var n int
		if w.Kind == KindHouseholdBackup {
			n, err = toOwners(ctx, tx, h.ID, w.Kind, payload, w.Key(h.ID), w.At)
		} else {
			n, err = deliverTo(ctx, tx, h.ID, chat, w.Kind, payload, w.Key(h.ID), w.At)
		}
		inserted += n
		if err != nil {
			return inserted, fmt.Errorf("enqueue %s for household %d: %w", w.Kind, h.ID, err)
		}
	}
	return inserted, nil
}

// planningCurrent is stillCurrent for the 4-bosqich kinds; handled is false
// for other kinds.
//
// A group row the group can no longer receive (unlinked, re-linked to
// another group, moved to a supergroup, the bot removed, the monthly report
// switched off — the year report too) is dropped; a budget alert, a monthly
// or a year report then goes to the household's owners instead
// (groupFallback), under the same key.
func planningCurrent(ctx context.Context, tx *store.Tx, r db.ClaimDueNotificationsRow, now time.Time, retention time.Duration) (current, handled bool, err error) {
	switch r.Kind {
	case KindBudgetAlert, KindWeeklyDigest, KindMonthlyReport, KindYearReport, KindHouseholdBackup:
	default:
		return false, false, nil
	}
	if r.Kind == KindBudgetAlert {
		ok, err := alertCurrent(ctx, tx, r, now, retention)
		if err != nil || !ok {
			return false, true, err
		}
	}
	if r.ChatID != nil {
		if r.Kind == KindHouseholdBackup {
			return false, true, nil // backups go to owners only
		}
		ok, err := tx.ChatRecipientCurrent(ctx, db.ChatRecipientCurrentParams{HouseholdID: r.HouseholdID, ChatID: *r.ChatID, Kind: r.Kind})
		if err != nil {
			return false, true, err
		}
		if !ok {
			return false, true, groupFallback(ctx, tx, r, now)
		}
		return true, true, nil
	}
	if r.UserID == nil || r.Kind == KindWeeklyDigest {
		return false, true, nil
	}
	role, err := tx.RecipientRole(ctx, db.RecipientRoleParams{HouseholdID: r.HouseholdID, UserID: r.UserID})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, true, nil
	}
	if err != nil {
		return false, true, err
	}
	return (access.Membership{Role: role}).Can(access.ManageHousehold), true, nil
}

// alertCurrent: a budget alert is still worth sending (not stale, the
// budget active, the month current and the level still reached).
func alertCurrent(ctx context.Context, tx *store.Tx, r db.ClaimDueNotificationsRow, now time.Time, retention time.Duration) (bool, error) {
	// Alert rows outlive Retention (AlertRetention); one unsent for longer
	// than Retention since it was due is stale.
	if now.Sub(r.DueAt) > retention {
		return false, nil
	}
	var p BudgetAlertPayload
	if json.Unmarshal(r.Payload, &p) != nil || (p.Level != LevelAlert && p.Level != LevelLimit) {
		return false, nil
	}
	bad := []string{}
	var tz string
	if err := tx.Raw.QueryRow(ctx, "SELECT timezone FROM households WHERE id = $1", r.HouseholdID).Scan(&tz); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	if known, err := store.TimezoneKnown(ctx, tx, tz); err != nil {
		return false, err
	} else if !known {
		bad = append(bad, tz)
	}
	return tx.BudgetAlertCurrent(ctx, db.BudgetAlertCurrentParams{BadZones: bad, BudgetID: p.BudgetID, Now: now, Month: p.Month, Level: p.Level})
}

// groupFallback queues a group row that the group could not receive — for a
// reason about the group, not the notification — for every owner of the
// household instead, with the same payload and key: a budget alert, a
// monthly or a year report still reaches someone, exactly once per household and key
// (the key is taken household-wide, so the scheduler never queues it again;
// each owner's row is unique per key). Other kinds have no fallback (the
// weekly digest is for the group only). Each owner's row is re-checked at
// its own delivery.
func groupFallback(ctx context.Context, tx *store.Tx, r db.ClaimDueNotificationsRow, now time.Time) error {
	if r.ChatID == nil || (r.Kind != KindBudgetAlert && r.Kind != KindMonthlyReport && r.Kind != KindYearReport) {
		return nil
	}
	_, err := toOwners(ctx, tx, r.HouseholdID, r.Kind, json.RawMessage(r.Payload), r.DedupeKey, now)
	return err
}
