package planning

import (
	"context"
	"encoding/json"
	"io"
	"strconv"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
)

// The household's full copy (GET …/export/household.json, owner only, and
// the monthly backup the bot sends to owners). Format "rozgor.household",
// ExportVersion 1:
//
//	{
//	  "format": "rozgor.household", "version": 1, "exportedAt": RFC 3339 (UTC),
//	  "household":       {id, name, baseCurrency, timezone, createdAt},
//	  "members":         [{id, displayName, role, virtual, joinedAt, leftAt}],
//	  "accounts":        [{id, name, type, currency, ownerMemberId, cardLast4, sortOrder, createdAt, archivedAt}],
//	  "categories":      [{id, kind, parentId, name, icon, systemKey, sortOrder, archivedAt}],
//	  "counterparties":  [{id, name, kind, phone, note, archivedAt}],
//	  "debts":           [{id, kind, direction, counterpartyId, memberId, memberAId, memberBId, currency,
//	                       title, openedOn, dueOn, planAmountMinor, planDay, closedAt, createdBy, createdAt}],
//	  "properties":      [{id, name, kind, note, archivedAt}],
//	  "utilityServices": [{id, propertyId, kind, name, provider, accountNumber, unit, hasMeter, prepaid,
//	                       tariff, currency, categoryId, billingDay, readingDay, archivedAt}],
//	  "meterReadings":   [{id, serviceId, readingOn, value, reset, balanceMinor, hasPhoto, note, createdBy, createdAt}],
//	  "recurringRules":  [{id, title, kind, amountMinor, currency, accountId, categoryId, memberId, frequency,
//	                       weekday, dayOfMonth, month, nextDueOn, remindDaysBefore, utilityServiceId,
//	                       pausedAt, archivedAt, createdBy}],
//	  "budgets":         [{id, categoryId, currency, amountMinor, alertPercent, createdBy, createdAt, archivedAt}],
//	  "goals":           [{id, title, icon, targetMinor, currency, accountId, memberId, targetOn, createdBy,
//	                       createdAt, achievedAt, archivedAt}],
//	  "transactions":    [{id, type, occurredAt, amountMinor, currency, accountId, toAccountId, toAmountMinor,
//	                       toCurrency, categoryId, memberId, note, source, createdBy, createdAt, updatedAt,
//	                       debtId, debtDeltaMinor, relatedId, purpose, confirmStatus, confirmMemberId,
//	                       confirmDecidedAt, utilityServiceId, utilityPeriod, recurringRuleId,
//	                       recurringDueOn, postings: [{leg, accountId, categoryId, debtId, amountMinor, currency}]}]
//	}
//
// Every list is ordered by id; ids refer to each other within the file.
// Money is integer minor units, timestamps RFC 3339 in UTC, dates
// YYYY-MM-DD, meter values decimal numbers. Never included: sessions,
// invites and login codes, users and their Telegram ids, usernames and
// photos, the linked group chat, meter photo file ids, notifications, the
// audit log and client idempotency keys. Fields may be added in a later
// version 1 file; removing or changing one bumps the version.
const (
	ExportFormat  = "rozgor.household"
	ExportVersion = 1
)

// exportSection is one list of the copy: a SELECT of (id, doc) for $1 =
// household, $2 = the last id of the previous page, $3 = page size.
type exportSection struct {
	name, sql string
}

const pageClause = ` AND x.id > $2 ORDER BY x.id LIMIT $3`

var exportSections = []exportSection{
	{"members", `SELECT x.id, jsonb_build_object('id', x.id, 'displayName', x.display_name, 'role', x.role,
		'virtual', x.user_id IS NULL, 'joinedAt', x.created_at, 'leftAt', x.left_at)::text
		FROM memberships x WHERE x.household_id = $1` + pageClause},
	{"accounts", `SELECT x.id, jsonb_build_object('id', x.id, 'name', x.name, 'type', x.type, 'currency', x.currency,
		'ownerMemberId', x.owner_member_id, 'cardLast4', x.card_last4, 'sortOrder', x.sort_order,
		'createdAt', x.created_at, 'archivedAt', x.archived_at)::text
		FROM accounts x WHERE x.household_id = $1` + pageClause},
	{"categories", `SELECT x.id, jsonb_build_object('id', x.id, 'kind', x.kind, 'parentId', x.parent_id, 'name', x.name,
		'icon', x.icon, 'systemKey', x.system_key, 'sortOrder', x.sort_order, 'archivedAt', x.archived_at)::text
		FROM categories x WHERE x.household_id = $1` + pageClause},
	{"counterparties", `SELECT x.id, jsonb_build_object('id', x.id, 'name', x.name, 'kind', x.kind, 'phone', x.phone,
		'note', x.note, 'archivedAt', x.archived_at)::text
		FROM counterparties x WHERE x.household_id = $1` + pageClause},
	{"debts", `SELECT x.id, jsonb_build_object('id', x.id, 'kind', x.kind, 'direction', x.direction,
		'counterpartyId', x.counterparty_id, 'memberId', x.member_id, 'memberAId', x.member_a_id,
		'memberBId', x.member_b_id, 'currency', x.currency, 'title', x.title, 'openedOn', x.opened_on,
		'dueOn', x.due_on, 'planAmountMinor', x.plan_amount_minor, 'planDay', x.plan_day,
		'closedAt', x.closed_at, 'createdBy', x.created_by, 'createdAt', x.created_at)::text
		FROM debts x WHERE x.household_id = $1` + pageClause},
	{"properties", `SELECT x.id, jsonb_build_object('id', x.id, 'name', x.name, 'kind', x.kind, 'note', x.note,
		'archivedAt', x.archived_at)::text
		FROM properties x WHERE x.household_id = $1` + pageClause},
	{"utilityServices", `SELECT x.id, jsonb_build_object('id', x.id, 'propertyId', x.property_id, 'kind', x.kind,
		'name', x.name, 'provider', x.provider, 'accountNumber', x.account_number, 'unit', x.unit,
		'hasMeter', x.has_meter, 'prepaid', x.prepaid, 'tariff', x.tariff, 'currency', x.currency,
		'categoryId', x.category_id, 'billingDay', x.billing_day, 'readingDay', x.reading_day,
		'archivedAt', x.archived_at)::text
		FROM utility_services x WHERE x.household_id = $1` + pageClause},
	{"meterReadings", `SELECT x.id, jsonb_build_object('id', x.id, 'serviceId', x.service_id, 'readingOn', x.reading_on,
		'value', x.value, 'reset', x.is_reset, 'balanceMinor', x.balance_minor,
		'hasPhoto', x.photo_file_id IS NOT NULL, 'note', x.note, 'createdBy', x.created_by,
		'createdAt', x.created_at)::text
		FROM meter_readings x WHERE x.household_id = $1` + pageClause},
	{"recurringRules", `SELECT x.id, jsonb_build_object('id', x.id, 'title', x.title, 'kind', x.kind,
		'amountMinor', x.amount_minor, 'currency', x.currency, 'accountId', x.account_id,
		'categoryId', x.category_id, 'memberId', x.member_id, 'frequency', x.frequency, 'weekday', x.weekday,
		'dayOfMonth', x.day_of_month, 'month', x.month, 'nextDueOn', x.next_due_on,
		'remindDaysBefore', x.remind_days_before, 'utilityServiceId', x.utility_service_id,
		'pausedAt', x.paused_at, 'archivedAt', x.archived_at, 'createdBy', x.created_by)::text
		FROM recurring_rules x WHERE x.household_id = $1` + pageClause},
	{"budgets", `SELECT x.id, jsonb_build_object('id', x.id, 'categoryId', x.category_id, 'currency', x.currency,
		'amountMinor', x.amount_minor, 'alertPercent', x.alert_percent, 'createdBy', x.created_by,
		'createdAt', x.created_at, 'archivedAt', x.archived_at)::text
		FROM budgets x WHERE x.household_id = $1` + pageClause},
	{"goals", `SELECT x.id, jsonb_build_object('id', x.id, 'title', x.title, 'icon', x.icon,
		'targetMinor', x.target_minor, 'currency', x.currency, 'accountId', x.account_id,
		'memberId', x.member_id, 'targetOn', x.target_on, 'createdBy', x.created_by,
		'createdAt', x.created_at, 'achievedAt', x.achieved_at, 'archivedAt', x.archived_at)::text
		FROM goals x WHERE x.household_id = $1` + pageClause},
	{"transactions", `SELECT x.id, (jsonb_build_object('id', x.id, 'type', x.type, 'occurredAt', x.occurred_at,
		'amountMinor', x.amount_minor, 'currency', x.currency, 'accountId', x.account_id,
		'toAccountId', x.to_account_id, 'toAmountMinor', x.to_amount_minor, 'toCurrency', x.to_currency,
		'categoryId', x.category_id, 'memberId', x.member_id, 'note', x.note, 'source', x.source,
		'createdBy', x.created_by, 'createdAt', x.created_at, 'updatedAt', x.updated_at,
		'debtId', x.debt_id, 'debtDeltaMinor', x.debt_delta_minor, 'relatedId', x.related_id,
		'purpose', x.purpose, 'confirmStatus', x.confirm_status, 'confirmMemberId', x.confirm_member_id,
		'confirmDecidedAt', x.confirm_decided_at)
		|| jsonb_build_object('utilityServiceId', x.utility_service_id,
		'utilityPeriod', to_char(x.utility_period, 'YYYY-MM'), 'recurringRuleId', x.recurring_rule_id,
		'recurringDueOn', x.recurring_due_on,
		'postings', (SELECT COALESCE(jsonb_agg(jsonb_build_object('leg', p.leg, 'accountId', p.account_id,
			'categoryId', p.category_id, 'debtId', p.debt_id, 'amountMinor', p.amount_minor,
			'currency', p.currency) ORDER BY p.id), '[]'::jsonb)
			FROM postings p WHERE p.transaction_id = x.id AND p.household_id = x.household_id)))::text
		FROM transactions x WHERE x.household_id = $1` + pageClause},
}

const householdDocSQL = `SELECT jsonb_build_object('id', h.id, 'name', h.name, 'baseCurrency', h.base_currency,
	'timezone', h.timezone, 'createdAt', h.created_at)::text FROM households h WHERE h.id = $1`

// exportTx runs fn as the owner userID of householdID, with timestamps
// rendered in UTC.
func (s *Service) exportTx(ctx context.Context, userID, householdID int64, fn func(tx *store.Tx) error) error {
	return s.withUser(ctx, userID, func(tx *store.Tx) error {
		if _, err := access.LoadFor(ctx, tx, userID, householdID, permOwner); err != nil {
			return err
		}
		if _, err := tx.Raw.Exec(ctx, "SET LOCAL TimeZone = 'UTC'"); err != nil {
			return err
		}
		return fn(tx)
	})
}

// ExportHouseholdJSON writes the household's full copy (owner only) to w in
// the documented format. It streams like the CSV export: each list is read
// in pages, each page in its own short database transaction that re-checks
// the role, and written (and flushed, when w is a Flusher) before the next.
// The lists are therefore read one after another, not as one snapshot.
// Nothing is written before the household itself was read.
func (s *Service) ExportHouseholdJSON(ctx context.Context, userID, householdID int64, w io.Writer) error {
	var head string
	if err := s.exportTx(ctx, userID, householdID, func(tx *store.Tx) error {
		return tx.Raw.QueryRow(ctx, householdDocSQL, householdID).Scan(&head)
	}); err != nil {
		return err
	}
	exported, _ := json.Marshal(s.now().UTC().Format(time.RFC3339))
	write := func(parts ...string) error {
		for _, p := range parts {
			if _, err := io.WriteString(w, p); err != nil {
				return err
			}
		}
		return nil
	}
	flush := func() error {
		if f, ok := w.(Flusher); ok {
			return f.Flush()
		}
		return nil
	}
	if err := write(`{"format":"`+ExportFormat+`","version":1,"exportedAt":`, string(exported), `,"household":`, head); err != nil {
		return err
	}
	page := s.page()
	for _, sec := range exportSections {
		if err := write(`,"`, sec.name, `":[`); err != nil {
			return err
		}
		var after int64
		first := true
		for {
			docs := make([]string, 0, page)
			err := s.exportTx(ctx, userID, householdID, func(tx *store.Tx) error {
				rows, err := tx.Raw.Query(ctx, sec.sql, householdID, after, page)
				if err != nil {
					return err
				}
				defer rows.Close()
				for rows.Next() {
					var (
						id  int64
						doc string
					)
					if err := rows.Scan(&id, &doc); err != nil {
						return err
					}
					docs = append(docs, doc)
					after = id
				}
				return rows.Err()
			})
			if err != nil {
				return err
			}
			for _, d := range docs {
				sep := ","
				if first {
					sep, first = "", false
				}
				if err := write(sep, d); err != nil {
					return err
				}
			}
			if err := flush(); err != nil {
				return err
			}
			if len(docs) < page {
				break
			}
		}
		if err := write("]"); err != nil {
			return err
		}
	}
	if err := write("}\n"); err != nil {
		return err
	}
	return flush()
}

// JSONFileName is the download name of a household copy made at t.
func JSONFileName(householdID int64, t time.Time, tz string) string {
	return text("file.household") + "-" + strconv.FormatInt(householdID, 10) + "-" + t.In(location(tz)).Format("20060102") + ".json"
}
