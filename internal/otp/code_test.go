package otp

import (
	"testing"

	"github.com/google/uuid"
)

func TestNewCode(t *testing.T) {
	seen := map[string]bool{}
	for range 200 {
		c, err := newCode(6)
		if err != nil {
			t.Fatal(err)
		}
		if !codeRe.MatchString(c) || len(c) != 6 {
			t.Fatalf("bad code %q", c)
		}
		seen[c] = true
	}
	if len(seen) < 190 {
		t.Fatalf("only %d distinct codes in 200", len(seen))
	}
}

func TestHashIsBoundToRow(t *testing.T) {
	pepper := []byte("p")
	a, b := uuid.New(), uuid.New()
	h := hashCode(pepper, a, "123456")
	if !codeMatches(pepper, a, "123456", h) {
		t.Fatal("same row, same code should match")
	}
	if codeMatches(pepper, b, "123456", h) {
		t.Fatal("a hash copied to another row must not match")
	}
	if codeMatches([]byte("other"), a, "123456", h) {
		t.Fatal("another pepper must not match")
	}
}

func TestValidPhone(t *testing.T) {
	for p, want := range map[string]bool{
		"+97699112233": true, "+14155552671": true,
		"97699112233": false, "+0123456789": false, "+976 9911 2233": false, "+12": false,
	} {
		if ValidPhone(p) != want {
			t.Errorf("ValidPhone(%q) = %v", p, !want)
		}
	}
}
