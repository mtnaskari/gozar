package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" //nolint:gosec // RFC 6238 TOTP uses HMAC-SHA-1, which authenticator apps expect
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// TOTP follows RFC 6238 with the settings every authenticator app supports:
// HMAC-SHA-1, six digits, 30-second steps.
const (
	totpStep   = 30
	totpDigits = 6
)

var totpB32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// NewTOTPSecret returns a random 160-bit secret.
func NewTOTPSecret() []byte {
	b := make([]byte, 20)
	_, _ = rand.Read(b)
	return b
}

// TOTPText is the secret as people type it into an app.
func TOTPText(secret []byte) string { return totpB32.EncodeToString(secret) }

// TOTPURL is the otpauth:// link that QR codes carry.
func TOTPURL(secret []byte, account, issuer string) string {
	v := url.Values{}
	v.Set("secret", TOTPText(secret))
	v.Set("issuer", issuer)
	v.Set("algorithm", "SHA1")
	v.Set("digits", "6")
	v.Set("period", "30")
	return "otpauth://totp/" + url.PathEscape(issuer+":"+account) + "?" + v.Encode()
}

func totpAt(secret []byte, step int64) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step)) //nolint:gosec // steps are positive
	m := hmac.New(sha1.New, secret)
	m.Write(msg[:])
	sum := m.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	code := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	return fmt.Sprintf("%06d", code%1_000_000)
}

// TOTPCode returns the code for a time, for tests.
func TOTPCode(secret []byte, t time.Time) string { return totpAt(secret, t.Unix()/totpStep) }

// CheckTOTP checks a code against the current step and one step either side.
// It returns the matching step, which must be newer than last, so a code that
// was seen once can't be replayed.
func CheckTOTP(secret []byte, code string, last int64, now time.Time) (int64, bool) {
	code = strings.Map(func(r rune) rune {
		switch {
		case r >= '0' && r <= '9':
			return r
		case r >= '۰' && r <= '۹': // Persian digits, as a Persian keyboard types them
			return '0' + (r - '۰')
		case r >= '٠' && r <= '٩': // Arabic-Indic digits
			return '0' + (r - '٠')
		}
		return -1
	}, code)
	if len(code) != totpDigits {
		return 0, false
	}
	cur := now.Unix() / totpStep
	for _, step := range []int64{cur - 1, cur, cur + 1} {
		if step <= last {
			continue
		}
		if subtle.ConstantTimeCompare([]byte(totpAt(secret, step)), []byte(code)) == 1 {
			return step, true
		}
	}
	return 0, false
}
