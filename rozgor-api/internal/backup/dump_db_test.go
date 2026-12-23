package backup

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/testdb"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/migrations"
)

func TestMain(m *testing.M) { os.Exit(testdb.Run(m, "backup")) }

// awkward values that the text COPY format must carry unchanged.
var awkward = []string{
	"tab\there",
	"line\nbreak",
	"carriage\rreturn",
	"back\\slash \\N \\t",
	`\.`,
	"before\n\\.\nafter", // a line that is exactly \.
	"Oʻgʻil va qiz — maʼno, Roʻzgʻor",
	"'quotes' \"double\" $rozgor$ ;",
	"emoji 🏦 and NUL-free",
}

// fill writes rows with awkward values into the database `name` (st is
// connected to it as the owner role): first through the system path,
// including a ledger transaction that passes the commit-time checks; then
// one realistic row in every other table through the administrator with
// session_replication_role = replica (foreign keys and triggers off; CHECK
// and NOT NULL still apply). The round trip fails if any table stays empty,
// so a table added by a future migration needs a row here.
func fill(t *testing.T, st *store.Store, name string) {
	t.Helper()
	ctx := context.Background()
	var users []int64
	var hh, member, acc, cat, txid int64
	err := st.WithSystem(ctx, func(tx *store.Tx) error {
		ex := func(sql string, args ...any) int64 {
			t.Helper()
			var id int64
			if strings.Contains(sql, "RETURNING") {
				if err := tx.Raw.QueryRow(ctx, sql, args...).Scan(&id); err != nil {
					t.Fatalf("%s: %v", sql, err)
				}
				return id
			}
			if _, err := tx.Raw.Exec(ctx, sql, args...); err != nil {
				t.Fatalf("%s: %v", sql, err)
			}
			return 0
		}
		for i, s := range awkward {
			var last any // NULL every other row
			if i%2 == 0 {
				last = s
			}
			users = append(users, ex(`INSERT INTO users (telegram_id, first_name, last_name, username, created_at)
				VALUES ($1, $2, $3, NULL, $4) RETURNING id`, 9_000_000+i, s, last,
				time.Date(2026, 1, 2, 3, 4, 5, 123456000, time.UTC).Add(time.Duration(i)*time.Hour)))
		}
		raw := make([]byte, 256)
		for i := range raw {
			raw[i] = byte(i)
		}
		ex(`INSERT INTO sessions (user_id, token_hash, kind, user_agent, ip, expires_at)
			VALUES ($1, $2, 'browser', $3, '2001:db8::1', '2027-01-01T00:00:00Z')`, users[0], raw, awkward[5])
		hh = ex(`INSERT INTO households (name, created_by) VALUES ($1, $2) RETURNING id`, "Oʻgʻil\tuy", users[0])
		member = ex(`INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, $2, 'owner', $3) RETURNING id`,
			hh, users[0], "Ota\\ \\.")
		ex(`INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, NULL, 'child', 'Kichik')`, hh)
		acc = ex(`INSERT INTO accounts (household_id, name, type, currency, card_last4) VALUES ($1, 'Karta', 'card', 'UZS', '1234') RETURNING id`, hh)
		cat = ex(`INSERT INTO categories (household_id, kind, name, icon) VALUES ($1, 'expense', $2, 'basket') RETURNING id`, hh, "Oziq-ovqat\nva boshqa")
		txid = ex(`INSERT INTO transactions (household_id, type, occurred_at, amount_minor, currency, account_id, category_id, member_id, note, created_by)
			VALUES ($1, 'expense', '2026-11-15T10:00:00.5+05', 1500000, 'UZS', $2, $3, $4, $5, $4) RETURNING id`, hh, acc, cat, member, awkward[3])
		ex(`INSERT INTO postings (household_id, transaction_id, leg, account_id, amount_minor, currency) VALUES ($1, $2, 'account', $3, -1500000, 'UZS')`, hh, txid, acc)
		ex(`INSERT INTO postings (household_id, transaction_id, leg, category_id, amount_minor, currency) VALUES ($1, $2, 'category', $3, 1500000, 'UZS')`, hh, txid, cat)
		// A sealed secret expense (0010): the bucket category, the sealed header and its details.
		secretCat := ex(`INSERT INTO categories (household_id, kind, name, icon, system_key, sort_order, archived_at)
			VALUES ($1, 'expense', 'Sirli xarajat', 'lock', 'secret', 0, '2026-11-15T10:00:00Z') RETURNING id`, hh)
		secretTx := ex(`INSERT INTO transactions (household_id, type, occurred_at, amount_minor, currency, account_id, category_id, member_id, note, created_by)
			VALUES ($1, 'expense', '2026-11-15T11:00:00Z', 2500000, 'UZS', $2, $3, $4, '', $4) RETURNING id`, hh, acc, secretCat, member)
		ex(`INSERT INTO postings (household_id, transaction_id, leg, account_id, amount_minor, currency) VALUES ($1, $2, 'account', $3, -2500000, 'UZS')`, hh, secretTx, acc)
		ex(`INSERT INTO postings (household_id, transaction_id, leg, category_id, amount_minor, currency) VALUES ($1, $2, 'category', $3, 2500000, 'UZS')`, hh, secretTx, secretCat)
		ex(`INSERT INTO secret_expenses (transaction_id, household_id, author_member_id, secret_until, category_id, note)
			VALUES ($1, $2, $3, '2026-12-25', $4, $5)`, secretTx, hh, member, cat, awkward[4])
		// 0018: a reconciled checkpoint of acc with a mark of a live transaction and one of a deleted one.
		cp := ex(`INSERT INTO account_checkpoints (household_id, account_id, at, balance_minor, note, created_by, reconciled_at, reconciled_by)
			VALUES ($1, $2, '2026-11-15T12:00:00.25Z', -4000000, $3, $4, '2026-11-16T09:00:00Z', $4) RETURNING id`, hh, acc, awkward[5], member)
		ex(`INSERT INTO reconciled_entries (household_id, checkpoint_id, account_id, transaction_id, amount_minor, occurred_at)
			VALUES ($1, $2, $3, $4, -1500000, '2026-11-15T10:00:00.5+05'), ($1, $2, $3, NULL, -700000, '2026-11-14T08:00:00Z')`,
			hh, cp, acc, txid)
		// 0022: a transaction balance record (bank stated + verified).
		ex(`INSERT INTO transaction_balances (transaction_id, account_id, household_id, stated_balance_minor, stated_source, verified_at, verified_by, verified_balance_minor, updated_by)
			VALUES ($1, $2, $3, -1500000, 'bank', '2026-11-16T09:05:00Z', $4, -1500000, $4)`,
			txid, acc, hh, member)
		ex(`INSERT INTO audit_log (household_id, actor_member_id, action, entity_id, before, after, hidden)
			VALUES ($1, $2, 'transaction.delete', 7, NULL, $3::jsonb, $4::jsonb)`, hh, member,
			`{"note": "a\tb\nc \\ \"q\" oʻ", "n": 1.50, "nested": {"x": [null, true, false]}}`,
			`{"before": {"secretUntil": "2026-12-25", "categoryId": 1, "note": "Velosiped\n\\."}, "after": null}`)
		// Chekdagi mahsulotlar: a weighed line with a fractional quantity, NULLs and an awkward name.
		ex(`INSERT INTO receipt_items (household_id, transaction_id, position, name, quantity, unit, unit_price_minor, total_minor,
			discount_minor, vat_minor, vat_percent, currency, product_code, barcode)
			VALUES ($1, $2, 1, $3, 0.290, 'килограмм', 8098997, 2348709, 1, NULL, 12, 'UZS', '04060001001000000', NULL)`, hh, txid, awkward[2])
		ex(`INSERT INTO notifications (household_id, user_id, kind, payload, dedupe_key) VALUES ($1, $2, 'debt_new', '{"k":"\\\\."}', 'k1')`, hh, users[1])
		ex(`INSERT INTO exchange_rates (rate_on, currency, uzs_per_unit) VALUES ('2026-11-15', 'USD', 12850.1234), ('2026-11-15', 'EUR', 0.0001)`)
		ex(`INSERT INTO backup_log (taken_at, sent_at, size_bytes, table_count, row_count) VALUES ('2026-11-14T22:00:00Z', '2026-11-14T22:00:01.25Z', 100, 3, 4)`)
		// Sequences ahead of the data: a deleted row and a skipped value.
		gone := ex(`INSERT INTO users (telegram_id, first_name) VALUES (9999999, 'gone') RETURNING id`)
		ex(`DELETE FROM users WHERE id = $1`, gone)
		ex(`SELECT nextval(pg_get_serial_sequence('households', 'id'))`)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	admin := adminConn(t, name)
	tx, err := admin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	ex := func(sql string, args ...any) int64 {
		t.Helper()
		var id int64
		if strings.Contains(sql, "RETURNING") {
			if err := tx.QueryRow(ctx, sql, args...).Scan(&id); err != nil {
				t.Fatalf("%s: %v", sql, err)
			}
			return id
		}
		if _, err := tx.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return 0
	}
	ex(`SET LOCAL session_replication_role = replica`)
	ex(`INSERT INTO login_requests (code_hash, poll_hash, match_code, status, user_id, user_agent, ip, expires_at, decided_at)
		VALUES ('\x01ff', '\x02ff', '42', 'approved', $1, 'Mozilla/5.0', '10.0.0.7', '2026-11-15T10:05:00Z', '2026-11-15T10:01:00Z')`, users[0])
	ex(`INSERT INTO household_invites (household_id, token_hash, role, created_by, expires_at, max_uses, used_count)
		VALUES ($1, '\xaa55', 'adult', $2, '2026-11-22T00:00:00Z', 3, 1)`, hh, member)
	ex(`INSERT INTO entry_aliases (household_id, phrase, category_id, hits) VALUES ($1, 'non', $2, 4)`, hh, cat)
	cp := ex(`INSERT INTO counterparties (household_id, name, kind, phone, note) VALUES ($1, 'Doʻkon «Baraka»', 'shop', '+998901234567', $2) RETURNING id`, hh, awkward[1])
	debt := ex(`INSERT INTO debts (household_id, kind, direction, counterparty_id, member_id, currency, title, opened_on, due_on, plan_amount_minor, plan_day, created_by)
		VALUES ($1, 'external', 'lent', $2, $3, 'UZS', 'Telefon uchun', '2026-11-01', '2026-12-31', 500000, 5, $3) RETURNING id`, hh, cp, member)
	_ = debt
	prop := ex(`INSERT INTO properties (household_id, name, kind, note) VALUES ($1, 'Chilonzor, 9-kvartal', 'apartment', '') RETURNING id`, hh)
	svc := ex(`INSERT INTO utility_services (household_id, property_id, kind, name, provider, account_number, unit, has_meter, tariff, currency, category_id, billing_day, reading_day)
		VALUES ($1, $2, 'electricity', 'Elektr', 'Hududiy elektr tarmoqlari', '0012345', 'kwh', true,
		'[{"upTo": 200, "priceMinor": 45000}, {"priceMinor": 90000}]', 'UZS', $3, 10, 25) RETURNING id`, hh, prop, cat)
	ex(`INSERT INTO meter_readings (household_id, service_id, reading_on, value, is_reset, balance_minor, photo_file_id, note, created_by)
		VALUES ($1, $2, '2026-11-01', 12345.678, false, -150000, 'AgACAgIAAxkBAAIB', $3, $4)`, hh, svc, awkward[0], member)
	ex(`INSERT INTO recurring_rules (household_id, title, kind, amount_minor, currency, account_id, category_id, member_id, frequency, day_of_month, next_due_on, remind_days_before, utility_service_id, created_by)
		VALUES ($1, 'Elektr toʻlovi', 'expense', 250000, 'UZS', $2, $3, $4, 'monthly', 10, '2026-12-10', 2, $5, $4)`, hh, acc, cat, member, svc)
	ex(`INSERT INTO budgets (household_id, category_id, currency, amount_minor, alert_percent, created_by) VALUES ($1, $2, 'UZS', 2000000, 80, $3)`, hh, cat, member)
	ex(`INSERT INTO goals (household_id, title, icon, target_minor, currency, account_id, member_id, target_on, created_by)
		VALUES ($1, 'Yozgi taʼtil', 'plane', 10000000, 'UZS', $2, $3, '2027-06-01', $3)`, hh, acc, member)
	ex(`INSERT INTO household_chats (household_id, chat_id, title, weekly_digest, monthly_report, linked_by)
		VALUES ($1, -1001234567890, 'Oila guruhi', false, true, $2)`, hh, users[0])
	ex(`INSERT INTO gift_records (household_id, direction, counterparty_id, occasion, occurred_on, amount_minor, currency, note, client_id, created_by)
		VALUES ($1, 'given', $2, 'Toʻy', '2026-10-05', 100000000, 'UZS', $3, '6f1c2a4e-8b7d-4c3a-9e5f-0a1b2c3d4e5f', $4)`, hh, cp, awkward[6], member)
	circle := ex(`INSERT INTO circles (name, created_by) VALUES ('Katta oila', $1) RETURNING id`, users[0])
	ex(`INSERT INTO circle_households (circle_id, household_id, label, is_admin) VALUES ($1, $2, 'Oʻgʻillar', true)`, circle, hh)
	ex(`INSERT INTO circle_invites (circle_id, token_hash, created_by, expires_at, max_uses, used_count) VALUES ($1, '\xbb00', $2, '2026-11-22T00:00:00Z', 5, 0)`, circle, users[0])
	pot := ex(`INSERT INTO circle_pots (circle_id, kind, title, currency, note, custodian_household_id, monthly_minor, starts_on, created_by_household, created_by)
		VALUES ($1, 'fund', 'Bobomning yubileyi', 'UZS', '', $2, 100000, '2026-11-01', $2, $3) RETURNING id`, circle, hh, users[0])
	ex(`INSERT INTO circle_pot_members (pot_id, circle_id, household_id, weight) VALUES ($1, $2, $3, 2)`, pot, circle, hh)
	ex(`INSERT INTO circle_pot_entries (pot_id, circle_id, kind, from_household_id, amount_minor, currency, occurred_on, note, confirm_status, created_by)
		VALUES ($1, $2, 'expense', $3, 300000, 'UZS', '2026-11-10', $4, 'none', $5)`, pot, circle, hh, awkward[2], users[0])
	kidWallet := ex(`INSERT INTO accounts (household_id, name, type, currency) VALUES ($1, 'Choʻntak', 'cash', 'UZS') RETURNING id`, hh)
	pocketRule := ex(`INSERT INTO pocket_money_rules (household_id, account_id, to_account_id, amount_minor, currency, frequency, weekday,
			starts_on, ends_on, next_due_on, note, paused_at, created_by)
		VALUES ($1, $2, $3, 5000000, 'UZS', 'weekly', 5, '2026-11-01', '2027-06-30', '2026-11-20', $4, NULL, $5) RETURNING id`,
		hh, acc, kidWallet, awkward[4], member)
	ex(`INSERT INTO pocket_money_payments (household_id, rule_id, due_on, transaction_id, created_by) VALUES ($1, $2, '2026-11-13', $3, $4),
		($1, $2, '2026-11-06', NULL, $4)`, hh, pocketRule, txid, member)
	// 0019: a statement note rule for any account and a transfer rule of the card.
	ex(`INSERT INTO statement_rules (household_id, account_id, kind, match, text, text_key, category_id, transfer_account_id, created_by)
		VALUES ($1, NULL, 'expense', 'contains', $2, $3, $4, NULL, $5), ($1, $6, 'income', 'exact', 'Perevod «P2P»', 'perevod «p2p»', NULL, $7, $5)`,
		hh, awkward[7], strings.ToLower(awkward[7]), cat, member, acc, kidWallet)
	// 0009: a gap of two households; the daughter's household receives round 1.
	hh2 := ex(`INSERT INTO households (name, created_by) VALUES ('Qiz uyi', $1) RETURNING id`, users[1])
	ex(`INSERT INTO circle_households (circle_id, household_id, label, is_admin) VALUES ($1, $2, 'Qizlar', false)`, circle, hh2)
	gap := ex(`INSERT INTO circle_pots (circle_id, kind, title, currency, note, starts_on, created_by_household, created_by)
		VALUES ($1, 'gap', 'Opa-singillar gapi', 'UZS', $2, '2026-12-05', $3, $4) RETURNING id`, circle, awkward[4], hh, users[0])
	ex(`INSERT INTO circle_pot_members (pot_id, circle_id, household_id, weight) VALUES ($1, $2, $3, 1), ($1, $2, $4, 1)`, gap, circle, hh, hh2)
	ex(`INSERT INTO circle_gaps (pot_id, circle_id, contribution_minor, period, remind_days_before)
		VALUES ($1, $2, 50000000, 'monthly', 3)`, gap, circle)
	ex(`INSERT INTO circle_gap_rounds (pot_id, circle_id, round_no, household_id, due_on)
		VALUES ($1, $2, 1, $3, '2026-12-05'), ($1, $2, 2, $4, '2027-01-05')`, gap, circle, hh2, hh)
	ex(`INSERT INTO circle_pot_entries (pot_id, circle_id, kind, from_household_id, to_household_id, amount_minor, currency,
		  occurred_on, note, confirm_status, created_by, gap_round)
		VALUES ($1, $2, 'transfer', $3, $4, 50000000, 'UZS', '2026-12-04', '', 'pending', $5, 1)`, gap, circle, hh, hh2, users[0])
	// 0017: hh records its gap payments through its own gap account.
	gapAcc := ex(`INSERT INTO accounts (household_id, name, type, currency) VALUES ($1, 'Gap: Opa-singillar gapi', 'other', 'UZS') RETURNING id`, hh)
	ex(`INSERT INTO circle_gap_accounts (household_id, pot_id, account_id, created_by) VALUES ($1, $2, $3, $4)`, hh, gap, gapAcc, member)
	// 0012: the parents' household shares its gas with the circle; hh paid November's bill (txid).
	parents := ex(`INSERT INTO households (name, created_by) VALUES ('Ota-onam', $1) RETURNING id`, users[1])
	ex(`INSERT INTO circle_households (circle_id, household_id, label) VALUES ($1, $2, 'Ota-onam')`, circle, parents)
	pprop := ex(`INSERT INTO properties (household_id, name, kind) VALUES ($1, 'Hovli', 'house') RETURNING id`, parents)
	psvc := ex(`INSERT INTO utility_services (household_id, property_id, kind, name, account_number, unit, has_meter, currency, billing_day)
		VALUES ($1, $2, 'gas', 'Gaz', '7700 1234', 'm3', true, 'UZS', 5) RETURNING id`, parents, pprop)
	share := ex(`INSERT INTO circle_shared_services (circle_id, household_id, service_id, show_amount, shared_by) VALUES ($1, $2, $3, false, $4) RETURNING id`,
		circle, parents, psvc, users[1])
	ex(`INSERT INTO circle_utility_payments (share_id, circle_id, service_household_id, service_id, service_kind, service_name, property_name,
		payer_household_id, period, paid_on, amount_minor, currency, note, transaction_id, confirm_status, confirm_decided_at, client_id, created_by)
		VALUES ($1, $2, $3, $4, 'gas', 'Gaz', 'Hovli', $5, '2026-11-01', '2026-11-15', 1500000, 'UZS', $6, $7, 'confirmed', '2026-11-16T08:00:00Z',
		'0b6f7c1e-2d3a-4b5c-8d9e-1f2a3b4c5d6e', $8)`, share, circle, parents, psvc, hh, awkward[4], txid, users[0])
	// 0021: an item to buy on the shopping list, and one recorded with txid.
	ex(`INSERT INTO shopping_items (household_id, title, title_key, added_by, created_at, bought_by, bought_at, done_by, done_at, transaction_id)
		VALUES ($1, $2, $3, $4, '2026-11-14T08:00:00Z', NULL, NULL, NULL, NULL, NULL),
		       ($1, 'Non', 'non', $4, '2026-11-14T08:00:00Z', $4, '2026-11-15T09:00:00Z', $4, '2026-11-15T09:30:00Z', $5)`,
		hh, awkward[6], strings.ToLower(awkward[6]), member, txid)
	// 0020: the first user's evening reminder at 21:00 (the others' stay off).
	ex(`UPDATE users SET evening_reminder_hour = 21 WHERE id = $1`, users[0])
	// 0025: a personal phone notification ingest token.
	ex(`INSERT INTO ingest_tokens (household_id, user_id, label, token_hash, token_prefix) VALUES ($1, $2, 'Android MacroDroid', '\xcc01', 'rzi_test01')`, hh, users[0])
	// 0026: a bank message's draft waiting in the bot (JSONB with awkward text and a large integer).
	ex(`INSERT INTO bot_drafts (user_id, token, household_id, kind, body, created_at, expires_at)
		VALUES ($1, 500000001, $2, 'bank', jsonb_build_object('v', 1, 'amount', 9007199254740993, 'merchant', $3::text),
		'2026-11-15T08:00:00.123456Z', '2026-11-29T08:00:00Z')`, users[0], hh, awkward[4])
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

// dumpTo returns the script of st's database.
func dumpScript(t *testing.T, st *store.Store) (string, Stats) {
	t.Helper()
	ctx := context.Background()
	conn, err := st.Pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	var buf bytes.Buffer
	stats, err := Dump(ctx, conn.Conn(), &buf, Meta{TakenAt: time.Date(2026, 11, 16, 22, 0, 0, 0, time.UTC), Version: "test\nv1"})
	if err != nil {
		t.Fatal(err)
	}
	return buf.String(), stats
}

// restore is the test-only loader of the script (what psql does with it):
// statements end with ";" at the end of a line, the DO block with
// "$rozgor$;", COPY data with "\.". It runs on conn and returns the first
// error; the transaction is then left open and the caller closes conn.
func restore(ctx context.Context, conn *pgx.Conn, script string) error {
	sc := bufio.NewScanner(strings.NewReader(script))
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	var stmt []string
	inDo := false
	for sc.Scan() {
		line := sc.Text()
		if len(stmt) == 0 && !inDo {
			switch {
			case line == "", strings.HasPrefix(line, "--"):
				continue
			case strings.HasPrefix(line, `\set `):
				continue // psql meta-command
			case strings.HasPrefix(line, "DO $rozgor$"):
				inDo = true
			}
		}
		stmt = append(stmt, line)
		if inDo {
			if line != "$rozgor$;" {
				continue
			}
			inDo = false
		} else if !strings.HasSuffix(line, ";") {
			continue
		}
		sql := strings.Join(stmt, "\n")
		stmt = stmt[:0]
		if strings.HasPrefix(sql, "COPY ") {
			var data bytes.Buffer
			ended := false
			for sc.Scan() {
				if sc.Text() == `\.` {
					ended = true
					break
				}
				data.WriteString(sc.Text())
				data.WriteByte('\n')
			}
			if !ended {
				return errors.New("restore: COPY data not terminated")
			}
			if _, err := conn.PgConn().CopyFrom(ctx, &data, strings.TrimSuffix(sql, ";")); err != nil {
				return fmt.Errorf("restore: %s: %w", sql, err)
			}
			continue
		}
		if _, err := conn.PgConn().Exec(ctx, sql).ReadAll(); err != nil {
			return fmt.Errorf("restore: %s: %w", firstLine(sql), err)
		}
	}
	if err := sc.Err(); err != nil {
		return err
	}
	if len(stmt) > 0 || inDo {
		return errors.New("restore: unterminated statement")
	}
	return nil
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(s, "\n")
	return s
}

func adminConn(t *testing.T, name string) *pgx.Conn {
	t.Helper()
	conn, err := pgx.Connect(context.Background(), testdb.AdminURL(name))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close(context.Background()) })
	if _, err := conn.Exec(context.Background(), "SET TimeZone = 'UTC'"); err != nil {
		t.Fatal(err)
	}
	return conn
}

// snapshot is every table's content (as sorted row texts) and every
// sequence's state of the database, read as the admin.
func snapshot(t *testing.T, name string) map[string]string {
	t.Helper()
	ctx := context.Background()
	conn := adminConn(t, name)
	out := map[string]string{}
	rows, err := conn.Query(ctx, `SELECT c.relname::text, c.relkind::text FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'public' AND c.relkind IN ('r', 'S') ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	type rel struct{ name, kind string }
	var rels []rel
	for rows.Next() {
		var r rel
		if err := rows.Scan(&r.name, &r.kind); err != nil {
			t.Fatal(err)
		}
		rels = append(rels, r)
	}
	if rows.Err() != nil {
		t.Fatal(rows.Err())
	}
	for _, r := range rels {
		id := pgx.Identifier{"public", r.name}.Sanitize()
		var v string
		q := `SELECT coalesce(string_agg(x::text, E'\n' ORDER BY x::text COLLATE "C"), '') FROM ` + id + ` x`
		if r.kind == "S" {
			q = `SELECT last_value::text || '/' || is_called::text FROM ` + id
		}
		if err := conn.QueryRow(ctx, q).Scan(&v); err != nil {
			t.Fatalf("%s: %v", r.name, err)
		}
		out[r.kind+":"+r.name] = v
	}
	return out
}

func compare(t *testing.T, want, got map[string]string) {
	t.Helper()
	if len(want) != len(got) {
		t.Fatalf("relations: %d vs %d", len(want), len(got))
	}
	for k, w := range want {
		if g, ok := got[k]; !ok || g != w {
			t.Errorf("%s differs:\nwant %q\n got %q", k, w, g)
		}
	}
}

// requireSuperuser: restoring needs session_replication_role (superuser).
func requireSuperuser(t *testing.T) {
	t.Helper()
	if !testdb.AdminIsSuperuser(t) {
		if os.Getenv("CI") == "true" {
			t.Fatal("the test database admin must be a superuser (CI=true)")
		}
		t.Skip("the test database admin is not a superuser")
	}
}

func TestDumpRestoreRoundTrip(t *testing.T) {
	testdb.Store(t)
	requireSuperuser(t)
	src, srcName := testdb.Another(t, "backupsrc")
	fill(t, src, srcName)
	script, stats := dumpScript(t, src)
	want := snapshot(t, srcName)
	delete(want, "r:schema_migrations")

	// The script's shape; the migrations line ends with the newest migration.
	names, err := fs.Glob(migrations.FS, "*.sql")
	if err != nil || len(names) == 0 {
		t.Fatalf("migrations: %v %v", names, err)
	}
	for _, s := range []string{"-- Roʻzgʻor data backup, format 1\n", "-- taken at: 2026-11-16T22:00:00Z\n",
		"-- app version: testv1\n", "-- migrations: 0001_", "0008_backup.sql", names[len(names)-1] + "\n", "\\set ON_ERROR_STOP on\n",
		"SET LOCAL session_replication_role = replica;\n", "TRUNCATE TABLE public.\"account_checkpoints\", public.\"accounts\", ", "\nCOMMIT;\n"} {
		if !strings.Contains(script, s) {
			t.Fatalf("script lacks %q", s)
		}
	}
	if strings.Contains(script, "COPY public.\"schema_migrations\"") {
		t.Fatal("schema_migrations is dumped")
	}
	var nTables, nSeqs int
	for k := range want {
		if strings.HasPrefix(k, "r:") {
			nTables++
		} else {
			nSeqs++
		}
	}
	if stats.Tables != nTables || stats.Sequences != nSeqs || stats.Rows < int64(len(awkward)+10) {
		t.Fatalf("stats: %+v, tables %d, sequences %d", stats, nTables, nSeqs)
	}

	// Every table and sequence of the restored database equals the source.
	ctx := context.Background()
	_, dstName := testdb.Another(t, "backupdst")
	conn := adminConn(t, dstName)
	if err := restore(ctx, conn, script); err != nil {
		t.Fatal(err)
	}
	got := snapshot(t, dstName)
	delete(got, "r:schema_migrations")
	compare(t, want, got)
	// Every table of the source holds a row (fill), so the comparison
	// covers every table; a new table needs a row in fill.
	for k, v := range want {
		if strings.HasPrefix(k, "r:") && v == "" {
			t.Errorf("table %s is empty in the source: add a row for it to fill", strings.TrimPrefix(k, "r:"))
		}
	}
	if t.Failed() {
		t.FailNow()
	}

	// Restoring again over existing data replaces it (TRUNCATE first).
	conn2 := adminConn(t, dstName)
	if err := restore(ctx, conn2, script); err != nil {
		t.Fatal(err)
	}
	got = snapshot(t, dstName)
	delete(got, "r:schema_migrations")
	compare(t, want, got)

	t.Run("psql", func(t *testing.T) {
		psql := requireTool(t, "psql")
		_, name := testdb.Another(t, "backuppsql")
		file := filepath.Join(t.TempDir(), "rozgor.sql")
		if err := os.WriteFile(file, []byte(script), 0o600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(psql, "-X", "-q", "-v", "ON_ERROR_STOP=1", "-f", file, testdb.AdminURL(name))
		cmd.Env = append(os.Environ(), "PGCLIENTENCODING=UTF8")
		if msg, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("psql: %v\n%s", err, msg)
		}
		got := snapshot(t, name)
		delete(got, "r:schema_migrations")
		compare(t, want, got)
	})

	t.Run("schema mismatch", func(t *testing.T) {
		_, name := testdb.Another(t, "backupmismatch")
		admin := adminConn(t, name)
		if _, err := admin.Exec(ctx, "INSERT INTO schema_migrations (version) VALUES ('9999_future.sql')"); err != nil {
			t.Fatal(err)
		}
		before := snapshot(t, name)
		c := adminConn(t, name)
		err := restore(ctx, c, script)
		if err == nil || !strings.Contains(err.Error(), "schema mismatch") {
			t.Fatalf("mismatch accepted: %v", err)
		}
		c.Close(ctx) // the failed transaction is rolled back
		compare(t, before, snapshot(t, name))
	})

	t.Run("truncated", func(t *testing.T) {
		_, name := testdb.Another(t, "backuptrunc")
		tables := func() map[string]string {
			m := snapshot(t, name)
			for k := range m {
				// Sequences are not transactional: a file cut between the
				// setval lines and COMMIT moves them (as with pg_dump).
				if strings.HasPrefix(k, "S:") {
					delete(m, k)
				}
			}
			return m
		}
		before := tables()
		for _, cut := range []string{script[:strings.LastIndex(script, "COMMIT;")], script[:len(script)/2]} {
			c := adminConn(t, name)
			_ = restore(ctx, c, cut) // may fail (cut inside a COPY block) or not
			c.Close(ctx)             // no COMMIT: nothing is kept
			compare(t, before, tables())
		}
	})
}

// Dump refuses a relation kind it does not copy.
func TestDumpUnsupportedRelation(t *testing.T) {
	st := testdb.Store(t)
	ctx := context.Background()
	for _, ddl := range []string{
		"CREATE MATERIALIZED VIEW public.zz_report AS SELECT 1 AS x",
		"CREATE TABLE public.zz_parts (x int) PARTITION BY RANGE (x)",
	} {
		if _, err := st.Pool.Exec(ctx, ddl); err != nil {
			t.Fatal(err)
		}
		conn, err := st.Pool.Acquire(ctx)
		if err != nil {
			t.Fatal(err)
		}
		_, err = Dump(ctx, conn.Conn(), io.Discard, Meta{})
		conn.Release()
		if err == nil || !strings.Contains(err.Error(), "zz_") {
			t.Fatalf("%s: dump did not fail: %v", ddl, err)
		}
		drop := "DROP TABLE public.zz_parts"
		if strings.Contains(ddl, "MATERIALIZED") {
			drop = "DROP MATERIALIZED VIEW public.zz_report"
		}
		if _, err := st.Pool.Exec(ctx, drop); err != nil {
			t.Fatal(err)
		}
	}
	// A view is ignored.
	if _, err := st.Pool.Exec(ctx, "CREATE VIEW public.zz_view AS SELECT 1 AS x"); err != nil {
		t.Fatal(err)
	}
	defer st.Pool.Exec(ctx, "DROP VIEW public.zz_view") //nolint:errcheck
	if script, _ := dumpScript(t, st); strings.Contains(script, "zz_view") {
		t.Fatal("a view was dumped")
	}
}

// A second backup while one runs: ErrBusy.
func TestDumpBusy(t *testing.T) {
	st := testdb.Store(t)
	ctx := context.Background()
	holder, err := st.Pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Release()
	if _, err := holder.Exec(ctx, "SELECT pg_advisory_lock($1)", lockKey); err != nil {
		t.Fatal(err)
	}
	defer holder.Exec(ctx, "SELECT pg_advisory_unlock($1)", lockKey) //nolint:errcheck
	conn, err := st.Pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err := Dump(ctx, conn.Conn(), io.Discard, Meta{}); !errors.Is(err, ErrBusy) {
		t.Fatalf("busy: %v", err)
	}
}

// The whole job against the database: the file is sent, backup_log gets a
// row, a second tick sends nothing; the file decrypts with openssl's format
// into a script.
func TestJobEndToEnd(t *testing.T) {
	testdb.Store(t)
	st, _ := testdb.Another(t, "backupjob")
	ctx := context.Background()
	// A fixed instant: the clock never crosses a 03:00 boundary in this test.
	now := time.Date(2026, 11, 17, 10, 0, 0, 0, tashkent())
	s := &fakeSender{ready: true}
	j := NewJob(st, s, 42, testPassphrase, "v-test", slog.New(slog.NewTextHandler(io.Discard, nil)))
	j.Now = func() time.Time { return now }
	// A fresh database (no users): nothing to back up.
	if sent, err := j.Tick(ctx); sent || err != nil || len(s.files) != 0 {
		t.Fatalf("empty database: %v %v %d", sent, err, len(s.files))
	}
	if err := st.WithSystem(ctx, func(tx *store.Tx) error {
		_, err := tx.Raw.Exec(ctx, "INSERT INTO users (telegram_id, first_name) VALUES (1, 'Ota')")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	now = now.Add(EmptyRecheck)
	if sent, err := j.Tick(ctx); !sent || err != nil {
		t.Fatalf("tick: %v %v", sent, err)
	}
	if len(s.files) != 1 || !strings.HasPrefix(s.files[0], "-- Roʻzgʻor data backup, format 1\n") || !strings.Contains(s.files[0], "-- app version: v-test\n") ||
		!strings.HasSuffix(s.files[0], "\nCOMMIT;\n") {
		t.Fatalf("file: %d", len(s.files))
	}
	var n int
	var taken, sentAt time.Time
	var size, rows int64
	var tables int
	if err := st.WithSystem(ctx, func(tx *store.Tx) error {
		return tx.Raw.QueryRow(ctx, "SELECT count(*), max(taken_at), max(sent_at), max(size_bytes), max(table_count), max(row_count) FROM backup_log").
			Scan(&n, &taken, &sentAt, &size, &tables, &rows)
	}); err != nil {
		t.Fatal(err)
	}
	if n != 1 || !taken.Equal(now) || !sentAt.Equal(now) || size <= 0 || tables < 20 || rows < 1 {
		t.Fatalf("backup_log: n=%d taken=%v sent=%v size=%d tables=%d rows=%d", n, taken, sentAt, size, tables, rows)
	}
	// The same night, and after a restart: nothing more.
	if sent, err := j.Tick(ctx); sent || err != nil {
		t.Fatalf("second tick: %v %v", sent, err)
	}
	j2 := NewJob(st, s, 42, testPassphrase, "v-test", nil)
	j2.Now = func() time.Time { return now.Add(time.Minute) }
	if sent, err := j2.Tick(ctx); sent || err != nil || len(s.files) != 1 {
		t.Fatalf("after restart: %v %v %d", sent, err, len(s.files))
	}
}

// A backup in parts, as the operator handles it: the parts saved under
// their names, joined in the order `cat name.part* > name` takes them,
// opened with the stock openssl command, and loaded into an empty database
// — which then equals the source, table by table.
func TestJobEndToEndInParts(t *testing.T) {
	testdb.Store(t)
	requireSuperuser(t)
	openssl := requireTool(t, "openssl")
	src, srcName := testdb.Another(t, "backupparts")
	fill(t, src, srcName)
	want := snapshot(t, srcName)
	delete(want, "r:schema_migrations")

	ctx := context.Background()
	now := time.Date(2026, 11, 17, 10, 0, 0, 0, tashkent())
	s := &fakeSender{ready: true}
	j := NewJob(src, s, 42, testPassphrase, "v-test", slog.New(slog.NewTextHandler(io.Discard, nil)))
	j.Now = func() time.Time { return now }
	j.MaxSize, j.MaxParts = 1024, 1000
	if sent, err := j.Tick(ctx); !sent || err != nil {
		t.Fatalf("tick: %v %v", sent, err)
	}
	name := FileName(now)
	if len(s.raw) < 3 || len(s.summaries) != 1 || s.summaries[0] != fmt.Sprintf("%s %d", name, len(s.raw)) {
		t.Fatalf("%d parts, summaries %v", len(s.raw), s.summaries)
	}
	var size int64
	if err := src.WithSystem(ctx, func(tx *store.Tx) error {
		return tx.Raw.QueryRow(ctx, "SELECT size_bytes FROM backup_log WHERE taken_at = $1", now).Scan(&size)
	}); err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	for i, raw := range s.raw {
		if err := os.WriteFile(filepath.Join(dir, s.names[i]), raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	parts, err := filepath.Glob(filepath.Join(dir, name+".part*")) // sorted, as the shell expands it
	if err != nil || len(parts) != len(s.raw) {
		t.Fatalf("glob: %v %v", parts, err)
	}
	var joined []byte
	for _, p := range parts {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		joined = append(joined, b...)
	}
	if int64(len(joined)) != size {
		t.Fatalf("joined %d bytes, backup_log says %d", len(joined), size)
	}
	enc, gz := filepath.Join(dir, name), filepath.Join(dir, "rozgor.sql.gz")
	if err := os.WriteFile(enc, joined, 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(openssl, "enc", "-d", "-aes-256-cbc", "-pbkdf2", "-iter", "600000", "-md", "sha256",
		"-pass", "env:ROZGOR_TEST_PASS", "-in", enc, "-out", gz)
	cmd.Env = append(os.Environ(), "ROZGOR_TEST_PASS="+testPassphrase)
	if msg, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("openssl: %v\n%s", err, msg)
	}
	f, err := os.Open(gz)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	script, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	if string(script) != s.files[0] {
		t.Fatal("openssl and the test's decrypter disagree")
	}

	_, dstName := testdb.Another(t, "backuppartsdst")
	if err := restore(ctx, adminConn(t, dstName), string(script)); err != nil {
		t.Fatal(err)
	}
	got := snapshot(t, dstName)
	delete(got, "r:schema_migrations")
	compare(t, want, got)
}

// hookWriter runs once before its first write: the dump transaction is
// still open then (the script is flushed before COMMIT).
type hookWriter struct {
	w    io.Writer
	once func()
}

func (h *hookWriter) Write(p []byte) (int, error) {
	if f := h.once; f != nil {
		h.once = nil
		f()
	}
	return h.w.Write(p)
}

func countUsersRows(t *testing.T, script string) int {
	t.Helper()
	i := strings.Index(script, "COPY public.\"users\" ")
	if i < 0 {
		t.Fatal("no users block")
	}
	block := script[i:]
	block = block[:strings.Index(block, "\n\\.\n")]
	return strings.Count(block, "\n") // the lines after the COPY line
}

// Every table is locked before the snapshot: a table-rewriting ALTER TABLE
// (or TRUNCATE) cannot slip in between and make a table look empty; a row
// committed after the LOCK but before the snapshot is in the copy; a table
// created meanwhile fails the run.
func TestDumpLocksBeforeSnapshot(t *testing.T) {
	testdb.Store(t)
	st, _ := testdb.Another(t, "backuplock")
	ctx := context.Background()
	if err := st.WithSystem(ctx, func(tx *store.Tx) error {
		_, err := tx.Raw.Exec(ctx, "INSERT INTO users (telegram_id, first_name) SELECT g, 'u' || g FROM generate_series(1, 9) g")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	other, err := st.Pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Release()

	// 1. After the LOCK, before the snapshot: a new row is visible to the
	// dump. Were the snapshot taken earlier (by any statement before the
	// LOCK), this row would be missing.
	afterLock = func() {
		if _, err := other.Exec(ctx, "INSERT INTO users (telegram_id, first_name) VALUES (10, 'late')"); err != nil {
			t.Errorf("insert: %v", err)
		}
	}
	t.Cleanup(func() { afterLock = nil })
	// 2. While the dump runs: a rewrite of users must wait for the dump's
	// lock (and times out here).
	var alterErr error
	hw := &hookWriter{once: func() {
		_, alterErr = other.Exec(ctx, "SET lock_timeout = '300ms'")
		if alterErr == nil {
			_, alterErr = other.Exec(ctx, "ALTER TABLE public.users ALTER COLUMN telegram_id TYPE bigint USING telegram_id + 0")
		}
		_, _ = other.Exec(ctx, "RESET lock_timeout")
	}}
	var buf bytes.Buffer
	hw.w = &buf
	conn, err := st.Pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	stats, err := Dump(ctx, conn.Conn(), hw, Meta{TakenAt: time.Date(2026, 11, 17, 0, 0, 0, 0, time.UTC)})
	conn.Release()
	if err != nil {
		t.Fatal(err)
	}
	var pgErr *pgconn.PgError
	if !errors.As(alterErr, &pgErr) || pgErr.Code != "55P03" {
		t.Fatalf("ALTER TABLE during the dump: %v (want lock_not_available)", alterErr)
	}
	if n := countUsersRows(t, buf.String()); n != 10 || stats.Rows < 10 {
		t.Fatalf("users rows in the script: %d (want 10), stats %+v", n, stats)
	}
	if !strings.Contains(buf.String(), "\tlate\t") {
		t.Fatal("the row committed after the LOCK is missing: the snapshot was taken before it")
	}

	// 3. A table created between the listing and the LOCK fails the run.
	afterLock = func() {
		if _, err := other.Exec(ctx, "CREATE TABLE public.zz_new (x int)"); err != nil {
			t.Errorf("create: %v", err)
		}
	}
	conn, err = st.Pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_, err = Dump(ctx, conn.Conn(), io.Discard, Meta{})
	conn.Release()
	if err == nil || !strings.Contains(err.Error(), "set of tables changed") {
		t.Fatalf("new table: %v", err)
	}
	afterLock = nil
	// The connection is usable again (rolled back) and the next run works.
	conn, err = st.Pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, "DROP TABLE public.zz_new"); err != nil {
		t.Fatal(err)
	}
	if _, err := Dump(ctx, conn.Conn(), io.Discard, Meta{}); err != nil {
		t.Fatal(err)
	}
}

// Data outside schema public fails the dump instead of being left out.
func TestDumpOtherSchema(t *testing.T) {
	st := testdb.Store(t)
	ctx := context.Background()
	if _, err := st.Pool.Exec(ctx, "CREATE SCHEMA zz_extra; CREATE TABLE zz_extra.notes (x int)"); err != nil {
		t.Fatal(err)
	}
	defer st.Pool.Exec(ctx, "DROP SCHEMA zz_extra CASCADE") //nolint:errcheck
	conn, err := st.Pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err := Dump(ctx, conn.Conn(), io.Discard, Meta{}); err == nil || !strings.Contains(err.Error(), "zz_extra.notes") {
		t.Fatalf("other schema: %v", err)
	}
}
