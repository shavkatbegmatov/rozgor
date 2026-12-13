package access

import (
	"slices"
	"testing"
)

// RolesWith is Can turned into a list (for SQL on the system path).
func TestRolesWith(t *testing.T) {
	if got := RolesWith(WriteWallet); !slices.Equal(got, []string{RoleAdult, RoleChild, RoleOwner, RoleProxy}) {
		t.Fatalf("WriteWallet: %v", got)
	}
	for p := range allowed {
		got := RolesWith(p)
		for _, role := range []string{RoleOwner, RoleAdult, RoleProxy, RoleViewer, RoleChild} {
			if slices.Contains(got, role) != (Membership{Role: role}).Can(p) {
				t.Errorf("permission %d: %s listed %v, Can %v", p, role, slices.Contains(got, role), (Membership{Role: role}).Can(p))
			}
		}
	}
}
