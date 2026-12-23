package users

import (
	"api.codepop.co.rs/internal/data"
	"testing"
)

func TestInvalidRoleSets(t *testing.T) {
	for _, roles := range [][]string{nil, {""}, {"reader", "reader"}} {
		if SetRoles(t.Context(), data.Models{}, 2, 1, roles) != ErrRole {
			t.Fatal("invalid roles accepted")
		}
	}
}
