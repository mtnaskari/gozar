// Package auth hashes passwords, checks one-time codes and limits guessing.
package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

// Argon2id parameters: 64 MiB, 2 passes, 1 lane, above the OWASP minimum.
var (
	argonTime   uint32 = 2
	argonMemory uint32 = 64 * 1024
)

const (
	argonThreads = 1
	argonKeyLen  = 32
	saltLen      = 16
)

// FastForTests makes hashing cheap. Only tests call it.
func FastForTests() {
	argonTime, argonMemory = 1, 1024
	dummyHash = HashPassword("gozar-dummy-password")
}

// Password length limits, in characters.
const (
	MinPassword = 10
	MaxPassword = 128
)

// ErrWeakPassword is returned for a password the panel won't accept.
var ErrWeakPassword = errors.New("weak password")

// hashSlots limits concurrent hashing, so a flood of sign-ins can't use up
// memory, and hashQueue limits how many checks may wait for a slot.
var (
	hashSlots = make(chan struct{}, 2)
	hashQueue = make(chan struct{}, 32)
)

// ErrBusy means too many password checks are waiting; try again shortly.
var ErrBusy = errors.New("too many sign-ins at once; try again in a moment")

// CheckPassword reports why a password is not acceptable, or nil.
func CheckPassword(pw, username string) error {
	n := utf8.RuneCountInString(pw)
	switch {
	case n < MinPassword:
		return fmt.Errorf("%w: use at least %d characters", ErrWeakPassword, MinPassword)
	case n > MaxPassword:
		return fmt.Errorf("%w: use at most %d characters", ErrWeakPassword, MaxPassword)
	case username != "" && strings.Contains(strings.ToLower(pw), strings.ToLower(username)):
		return fmt.Errorf("%w: don't use your username in it", ErrWeakPassword)
	case common[strings.ToLower(pw)]:
		return fmt.Errorf("%w: it is one of the most common passwords", ErrWeakPassword)
	}
	distinct := map[rune]bool{}
	for _, r := range pw {
		distinct[r] = true
	}
	if len(distinct) < 5 {
		return fmt.Errorf("%w: use more different characters", ErrWeakPassword)
	}
	return nil
}

var common = map[string]bool{}

func init() {
	for p := range strings.FieldsSeq(`1234567890 12345678910 123456789a qwertyuiop 1q2w3e4r5t password12 password123
		passw0rd123 iloveyou12 qwerty1234 1qaz2wsx3edc administrator admin12345 0987654321 abcdefghij
		zaq12wsxcde qwertyuiop123 a1b2c3d4e5 letmein123 welcome123 football12 princess12 sunshine12`) {
		common[p] = true
	}
}

// HashPassword returns an Argon2id hash in PHC string format.
func HashPassword(pw string) string {
	salt := make([]byte, saltLen)
	_, _ = rand.Read(salt) // crypto/rand.Read never fails on supported platforms
	hashSlots <- struct{}{}
	key := argon2.IDKey([]byte(pw), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	<-hashSlots
	b64 := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, argonMemory, argonTime, argonThreads,
		b64.EncodeToString(salt), b64.EncodeToString(key))
}

// dummyHash is checked when a user doesn't exist, so the answer takes as long
// as for a real user and doesn't tell which usernames exist.
var dummyHash = HashPassword("gozar-dummy-password")

// VerifyPassword reports whether pw matches a hash from HashPassword. An empty
// hash never matches but takes the same time. It returns ErrBusy, without
// checking, when too many checks are already waiting.
func VerifyPassword(hash, pw string) (bool, error) {
	select {
	case hashQueue <- struct{}{}:
		defer func() { <-hashQueue }()
	default:
		return false, ErrBusy
	}
	return verify(hash, pw), nil
}

func verify(hash, pw string) bool {
	real := hash != ""
	if !real {
		hash = dummyHash
	}
	parts := strings.Split(hash, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var version int
	var mem, iters uint32
	var threads uint8
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return false
	}
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &mem, &iters, &threads); err != nil {
		return false
	}
	if mem > 1<<20 || iters > 10 || threads == 0 || threads > 8 {
		return false // refuse parameters that could exhaust the server
	}
	b64 := base64.RawStdEncoding
	salt, err1 := b64.DecodeString(parts[4])
	want, err2 := b64.DecodeString(parts[5])
	if err1 != nil || err2 != nil || len(want) == 0 || len(want) > 64 {
		return false
	}
	hashSlots <- struct{}{}
	got := argon2.IDKey([]byte(pw), salt, iters, mem, threads, uint32(len(want))) //nolint:gosec // checked above
	<-hashSlots
	return subtle.ConstantTimeCompare(got, want) == 1 && real
}
