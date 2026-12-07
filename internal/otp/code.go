package otp

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"math/big"
	"regexp"
	"strings"

	"github.com/google/uuid"
)

// newCode returns n uniformly random decimal digits.
func newCode(n int) (string, error) {
	var b strings.Builder
	ten := big.NewInt(10)
	for range n {
		d, err := rand.Int(rand.Reader, ten)
		if err != nil {
			return "", err
		}
		b.WriteByte(byte('0' + d.Int64()))
	}
	return b.String(), nil
}

// hashCode binds the code to its row, so a hash copied onto another row does
// not verify there.
func hashCode(pepper []byte, id uuid.UUID, code string) string {
	mac := hmac.New(sha256.New, pepper)
	mac.Write([]byte(id.String()))
	mac.Write([]byte{':'})
	mac.Write([]byte(code))
	return hex.EncodeToString(mac.Sum(nil))
}

func codeMatches(pepper []byte, id uuid.UUID, code, stored string) bool {
	return hmac.Equal([]byte(hashCode(pepper, id, code)), []byte(stored))
}

var (
	e164Re   = regexp.MustCompile(`^\+[1-9][0-9]{6,14}$`)
	localeRe = regexp.MustCompile(`^[a-z]{2,3}(-[A-Za-z]{2,4})?$`)
	codeRe   = regexp.MustCompile(`^[0-9]{4,8}$`)
)

// ValidPhone reports whether s is an E.164 number. Normalising local formats
// is the caller's job: only it knows which country a bare number belongs to.
func ValidPhone(s string) bool { return e164Re.MatchString(s) }
