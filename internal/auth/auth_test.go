package auth

import (
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestPassword(t *testing.T) {
	h := HashPassword("correct horse battery")
	if !strings.HasPrefix(h, "$argon2id$v=19$m=65536,t=2,p=1$") {
		t.Fatalf("hash format: %s", h)
	}
	if !verify(h, "correct horse battery") {
		t.Fatal("right password refused")
	}
	if verify(h, "correct horse batterY") {
		t.Fatal("wrong password accepted")
	}
	if HashPassword("correct horse battery") == h {
		t.Fatal("salt is not random")
	}
	if verify("", "gozar-dummy-password") {
		t.Fatal("empty hash matched")
	}
	evil := "$argon2id$v=19$m=99999999,t=1,p=1$c2FsdHNhbHQ$aGFzaA"
	if verify(evil, "x") {
		t.Fatal("accepted huge parameters")
	}
}

func TestCheckPassword(t *testing.T) {
	for _, bad := range []string{"short", "aaaaaaaaaaaa", "1234567890", "admin-is-me-ok", strings.Repeat("ab", 70)} {
		if err := CheckPassword(bad, "admin"); !errors.Is(err, ErrWeakPassword) {
			t.Errorf("accepted %q", bad)
		}
	}
	if err := CheckPassword("رمز عبور خیلی خوب ۱۴۰۵", "admin"); err != nil {
		t.Errorf("refused a Persian password: %v", err)
	}
}

func TestTOTP(t *testing.T) {
	secret := []byte("12345678901234567890") // RFC 6238 test secret
	// RFC 6238 appendix B, SHA-1, last six digits.
	for unix, want := range map[int64]string{59: "287082", 1111111109: "081804", 1234567890: "005924", 2000000000: "279037"} {
		if got := TOTPCode(secret, time.Unix(unix, 0)); got != want {
			t.Errorf("TOTP at %d = %s, want %s", unix, got, want)
		}
	}
	now := time.Unix(1234567890, 0)
	step, ok := CheckTOTP(secret, "005 924", 0, now)
	if !ok {
		t.Fatal("current code refused")
	}
	if _, ok := CheckTOTP(secret, "005924", step, now); ok {
		t.Fatal("replayed code accepted")
	}
	if _, ok := CheckTOTP(secret, "۰۰۵۹۲۴", 0, now); !ok {
		t.Fatal("Persian digits refused")
	}
	if _, ok := CheckTOTP(secret, TOTPCode(secret, now.Add(-30*time.Second)), 0, now); !ok {
		t.Fatal("previous step refused")
	}
	if _, ok := CheckTOTP(secret, TOTPCode(secret, now.Add(-90*time.Second)), 0, now); ok {
		t.Fatal("old code accepted")
	}
	if u := TOTPURL(secret, "admin", "gozar"); !strings.HasPrefix(u, "otpauth://totp/gozar:admin?") {
		t.Fatalf("url: %s", u)
	}
}

func TestLimiter(t *testing.T) {
	l := NewLimiter(3, time.Second, 8*time.Second, time.Hour)
	now := time.Unix(0, 0)
	l.now = func() time.Time { return now }
	for range 2 {
		l.Fail("ip")
	}
	if l.Wait("ip") != 0 {
		t.Fatal("waited within the free failures")
	}
	l.Fail("ip")
	if w := l.Wait("ip"); w != time.Second {
		t.Fatalf("wait %v", w)
	}
	for range 10 {
		l.Fail("ip")
	}
	if w := l.Wait("ip"); w != 8*time.Second {
		t.Fatalf("wait not capped: %v", w)
	}
	now = now.Add(2 * time.Hour)
	if l.Wait("ip") != 0 {
		t.Fatal("not forgotten after reset")
	}
	l.Fail("u")
	l.Succeed("u")
	if l.Wait("u") != 0 {
		t.Fatal("success did not clear")
	}
}

func TestLimiterAttempt(t *testing.T) {
	l := NewLimiter(2, time.Second, time.Minute, time.Hour)
	// Parallel attempts are counted before they finish.
	for range 2 {
		if l.Attempt("k") != 0 {
			t.Fatal("free attempt refused")
		}
	}
	if l.Attempt("k") == 0 {
		t.Fatal("third attempt not limited")
	}
	l.Succeed("k")
	if l.Attempt("k") != 0 {
		t.Fatal("success did not reset")
	}
}

func TestLimiterBounded(t *testing.T) {
	l := NewLimiter(5, time.Second, time.Minute, time.Hour)
	for i := range MaxKeys {
		l.Attempt(strconv.Itoa(i))
	}
	if l.Attempt("one more") == 0 {
		t.Fatal("a full limiter accepted a new key")
	}
	if len(l.m) > MaxKeys {
		t.Fatalf("limiter grew to %d", len(l.m))
	}
}

func TestVerifyBusy(t *testing.T) {
	for range cap(hashQueue) {
		hashQueue <- struct{}{}
	}
	defer func() {
		for range cap(hashQueue) {
			<-hashQueue
		}
	}()
	if _, err := VerifyPassword("", "x"); !errors.Is(err, ErrBusy) {
		t.Fatalf("full queue: %v", err)
	}
}
