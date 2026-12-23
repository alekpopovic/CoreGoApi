package validator

import "testing"

func FuzzEmail(f *testing.F) {
	f.Add("test@example.org")
	f.Fuzz(func(t *testing.T, email string) {
		v := New()
		v.Check(Matches(email, EmailRX), "email", "invalid")
		v.Check(false, "email", "second")
		if v.Valid() || !PermittedValue(v.Errors["email"], "invalid", "second") {
			t.Fatal("unexpected validation")
		}
	})
}

func TestUnique(t *testing.T) {
	if !Unique([]int{1, 2}) || Unique([]int{1, 1}) {
		t.Fatal("unexpected uniqueness")
	}
}
