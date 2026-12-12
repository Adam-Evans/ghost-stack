package auth

import (
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"github.com/Adam-Evans/ghost-stack/internal/i18n"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

// argon2id with OWASP's minimum settings: 19 MiB, 2 passes, 1 thread. Each
// check takes about 20-40 ms and 19 MiB, which is the point; raise memory if
// your server has room. Stored hashes record their settings, so old ones keep
// verifying after a change.
const (
	argonMemory  = 19 * 1024
	argonTime    = 2
	argonThreads = 1
	argonKeyLen  = 32

	// NIST SP 800-63B-4 asks for 15 characters when a password is the only factor,
	// and no composition rules. A short phrase is easy to type and to remember.
	minPasswordLen = 15
	maxPasswordLen = 128
)

// dummyHash is verified when an email has no account, so both paths cost the same.
var dummyHash = hashPassword("not-a-real-password-just-for-timing")

func checkPassword(p string) error {
	switch n := utf8.RuneCountInString(p); {
	case n < minPasswordLen:
		return &InvalidError{Message: i18n.Mark("Use at least %d characters. A few words in a row works well."), Args: []any{minPasswordLen}}
	case n > maxPasswordLen:
		return &InvalidError{Message: i18n.Mark("Keep it under %d characters."), Args: []any{maxPasswordLen}}
	}
	return nil
}

func hashPassword(p string) string {
	salt := randomBytes(16)
	key := argon2.IDKey([]byte(p), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	b64 := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argonMemory, argonTime, argonThreads, b64.EncodeToString(salt), b64.EncodeToString(key))
}

// verifyPassword checks p against a PHC-format argon2id hash in constant time.
func verifyPassword(encoded, p string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var version int
	var mem, iter uint32
	var threads uint8
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return false
	}
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &mem, &iter, &threads); err != nil {
		return false
	}
	salt, err1 := base64.RawStdEncoding.DecodeString(parts[4])
	want, err2 := base64.RawStdEncoding.DecodeString(parts[5])
	if err1 != nil || err2 != nil {
		return false
	}
	got := argon2.IDKey([]byte(p), salt, iter, mem, threads, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}
