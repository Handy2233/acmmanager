package identity

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

var errWeak = errors.New("密码需为 10 至 72 字节，不能全为空格")

const prefix = "$argon2id$v=19$m=32768,t=2,p=1$"

func acceptableSecret(s string, minBytes int) bool {
	return len(s) >= minBytes && len(s) <= 72 && strings.TrimSpace(s) != "" && utf8.ValidString(s)
}
func validPassword(s string) bool {
	return acceptableSecret(s, 10)
}

// Only a pending installation administrator may use a nine-byte temporary
// secret. User-chosen passwords and all other account policies are unchanged.
func validCurrentSecret(code, role string, pending bool, raw string) bool {
	if code == DefaultAdminCode && role == "admin" && pending {
		return acceptableSecret(raw, 9)
	}
	return validPassword(raw)
}

func hashPassword(password string) (string, error) {
	if !validPassword(password) {
		return "", errWeak
	}
	return encodePassword(password), nil
}

func encodePassword(password string) string {
	var salt [16]byte
	rand.Read(salt[:])
	sum := argon2.IDKey([]byte(password), salt[:], 2, 32768, 1, 32)
	return prefix + base64.RawStdEncoding.EncodeToString(salt[:]) + "$" + base64.RawStdEncoding.EncodeToString(sum)
}

// Only accept parameters issued by this service. Use the same cost even for
// an unknown or inactive account, without accepting a malformed hash.
func matches(password, stored string) bool {
	body, valid := strings.CutPrefix(stored, prefix)
	saltText, hashText, ok := strings.Cut(body, "$")
	salt, e1 := base64.RawStdEncoding.DecodeString(saltText)
	expected, e2 := base64.RawStdEncoding.DecodeString(hashText)
	valid = valid && ok && e1 == nil && e2 == nil && len(salt) == 16 && len(expected) == 32
	if !valid {
		salt = make([]byte, 16)
		expected = make([]byte, 32)
	}
	actual := argon2.IDKey([]byte(password), salt, 2, 32768, 1, 32)
	return subtle.ConstantTimeCompare(expected, actual) == 1 && valid
}
