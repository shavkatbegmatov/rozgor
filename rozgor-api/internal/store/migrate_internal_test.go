package store

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
)

type fakeRow struct {
	val bool
	err error
}

func (r fakeRow) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	*dest[0].(*bool) = r.val
	return nil
}

type fakeLockConn struct {
	row      fakeRow
	released bool
	hijacked bool
}

func (c *fakeLockConn) QueryRow(context.Context, string, ...any) pgx.Row { return c.row }
func (c *fakeLockConn) Release()                                         { c.released = true }
func (c *fakeLockConn) Hijack() *pgx.Conn                                { c.hijacked = true; return nil }

func TestReleaseLock(t *testing.T) {
	cases := []struct {
		name   string
		row    fakeRow
		pooled bool
	}{
		{"unlocked", fakeRow{val: true}, true},
		{"unlock error", fakeRow{err: errors.New("conn reset")}, false},
		{"lock not held", fakeRow{val: false}, false},
	}
	for _, tc := range cases {
		c := &fakeLockConn{row: tc.row}
		releaseLock(context.Background(), c)
		if c.released != tc.pooled || c.hijacked == tc.pooled {
			t.Errorf("%s: released=%v hijacked=%v, want pooled=%v", tc.name, c.released, c.hijacked, tc.pooled)
		}
	}
}
