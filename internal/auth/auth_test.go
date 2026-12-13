package auth

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"

	"github.com/hostdeck/hostdeck/internal/apperr"
	"github.com/hostdeck/hostdeck/internal/db"
)

func newSvc(t *testing.T) (*Service, *db.DB) {
	t.Helper()
	dir := t.TempDir()
	d, err := db.Open(filepath.Join(dir, "t.db"), filepath.Join(dir, "secret.key"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return New(d), d
}

func code(err error) string {
	if e, ok := apperr.As(err); ok {
		return e.Code
	}
	return ""
}

var m1 = Meta{IP: "10.0.0.1", UserAgent: "test-agent/1"}

func TestPasswordHash(t *testing.T) {
	h, err := HashPassword("correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if ok, _ := VerifyPassword("correct horse", h); !ok {
		t.Fatal("expected match")
	}
	if ok, _ := VerifyPassword("wrong", h); ok {
		t.Fatal("expected mismatch")
	}
	h2, _ := HashPassword("correct horse")
	if h == h2 {
		t.Fatal("salt not random")
	}
}

func TestSetupOnlyOnce(t *testing.T) {
	s, _ := newSvc(t)
	ctx := context.Background()
	need, _ := s.NeedsSetup(ctx)
	if !need {
		t.Fatal("fresh db must need setup")
	}
	if _, _, err := s.Setup(ctx, "ab", "password123", m1); code(err) != apperr.CodeValidation {
		t.Fatalf("short username: %v", err)
	}
	u, tok, err := s.Setup(ctx, "owner", "password123", m1)
	if err != nil || tok == "" || u.Role != RoleOwner {
		t.Fatalf("setup: %v %q %+v", err, tok, u)
	}
	if _, _, err := s.Setup(ctx, "other", "password123", m1); !errors.Is(err, ErrAlreadySetup) {
		t.Fatalf("second setup: %v", err)
	}
}

func TestLoginSessionsAndRevoke(t *testing.T) {
	s, _ := newSvc(t)
	ctx := context.Background()
	owner, tok1, err := s.Setup(ctx, "owner", "password123", m1)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Login(ctx, "owner", "nope-nope", "", m1); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("bad password: %v", err)
	}
	if _, _, err := s.Login(ctx, "ghost", "password123", "", m1); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("unknown user: %v", err)
	}
	m2 := Meta{IP: "10.0.0.2", UserAgent: "phone"}
	_, tok2, err := s.Login(ctx, "OWNER", "password123", "", m2) // usernames are case-insensitive
	if err != nil {
		t.Fatal(err)
	}
	_, tok3, _ := s.Login(ctx, "owner", "password123", "", m2)

	u, sess1, _, err := s.Authenticate(ctx, tok1, m1)
	if err != nil || u.ID != owner.ID {
		t.Fatalf("auth tok1: %v", err)
	}
	list, err := s.ListSessions(ctx, owner.ID, sess1.ID)
	if err != nil || len(list) != 3 {
		t.Fatalf("sessions: %v %d", err, len(list))
	}
	cur := 0
	for _, x := range list {
		if x.Current {
			cur++
			if x.ID != sess1.ID || x.UserAgent != "test-agent/1" || x.IP != "10.0.0.1" {
				t.Fatalf("bad current session %+v", x)
			}
		}
	}
	if cur != 1 {
		t.Fatalf("current count %d", cur)
	}

	// Revoke one.
	_, sess2, _, _ := s.Authenticate(ctx, tok2, m2)
	if err := s.RevokeSession(ctx, owner.ID, sess2.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := s.Authenticate(ctx, tok2, m2); !errors.Is(err, ErrNoSession) {
		t.Fatalf("revoked token still valid: %v", err)
	}
	// Revoke others keeps the current one.
	if err := s.RevokeOthers(ctx, owner.ID, sess1.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := s.Authenticate(ctx, tok3, m2); !errors.Is(err, ErrNoSession) {
		t.Fatal("tok3 should be revoked")
	}
	if _, _, _, err := s.Authenticate(ctx, tok1, m1); err != nil {
		t.Fatalf("current session must survive: %v", err)
	}
	if _, _, _, err := s.Authenticate(ctx, "garbage", m1); !errors.Is(err, ErrNoSession) {
		t.Fatal("garbage token accepted")
	}
}

func TestSlidingExpiry(t *testing.T) {
	s, d := newSvc(t)
	ctx := context.Background()
	now := time.Now()
	s.now = func() time.Time { return now }
	_, tok, err := s.Setup(ctx, "owner", "password123", m1)
	if err != nil {
		t.Fatal(err)
	}
	// 29 days later: still valid, and the expiry slides forward.
	now = now.Add(29 * 24 * time.Hour)
	_, sess, refreshed, err := s.Authenticate(ctx, tok, m1)
	if err != nil || !refreshed {
		t.Fatalf("day 29: %v refreshed=%v", err, refreshed)
	}
	if got := sess.ExpiresAt.Sub(now); got < SessionLifetime-time.Second {
		t.Fatalf("expiry not extended: %v", got)
	}
	// 29 more days: valid because it slid.
	now = now.Add(29 * 24 * time.Hour)
	if _, _, _, err := s.Authenticate(ctx, tok, m1); err != nil {
		t.Fatalf("day 58: %v", err)
	}
	// 31 idle days: expired.
	now = now.Add(31 * 24 * time.Hour)
	if _, _, _, err := s.Authenticate(ctx, tok, m1); !errors.Is(err, ErrNoSession) {
		t.Fatalf("expected expiry, got %v", err)
	}
	_ = d
}

func TestRateLimit(t *testing.T) {
	s, _ := newSvc(t)
	ctx := context.Background()
	if _, _, err := s.Setup(ctx, "owner", "password123", m1); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		if _, _, err := s.Login(ctx, "owner", "wrong-pass", "", m1); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("attempt %d: %v", i, err)
		}
	}
	if _, _, err := s.Login(ctx, "owner", "password123", "", m1); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("expected rate limit, got %v", err)
	}
	// The window passes.
	later := time.Now().Add(16 * time.Minute)
	s.ipLim.now = func() time.Time { return later }
	s.userLim.now = func() time.Time { return later }
	if _, _, err := s.Login(ctx, "owner", "password123", "", m1); err != nil {
		t.Fatalf("after window: %v", err)
	}
}

func TestTOTPFlow(t *testing.T) {
	s, d := newSvc(t)
	ctx := context.Background()
	u, _, err := s.Setup(ctx, "owner", "password123", m1)
	if err != nil {
		t.Fatal(err)
	}
	secret, url, err := s.TOTPSetup(ctx, u)
	if err != nil || secret == "" || url == "" {
		t.Fatalf("setup: %v", err)
	}
	if _, err := s.TOTPEnable(ctx, u, "000000"); !errors.Is(err, ErrInvalidTOTP) {
		// 000000 could be valid by chance once in a million; good enough.
		t.Fatalf("bad code accepted: %v", err)
	}
	c, _ := totp.GenerateCode(secret, time.Now())
	codes, err := s.TOTPEnable(ctx, u, c)
	if err != nil || len(codes) != 10 {
		t.Fatalf("enable: %v %d", err, len(codes))
	}
	stored, _ := d.GetUser(ctx, u.ID)
	if !stored.TOTPEnabled || string(stored.TOTPSecret) == secret {
		t.Fatal("secret must be stored encrypted and 2FA enabled")
	}

	if _, _, err := s.Login(ctx, "owner", "password123", "", m1); code(err) != apperr.CodeTOTPRequired {
		t.Fatalf("expected totp_required, got %v", err)
	}
	c, _ = totp.GenerateCode(secret, time.Now())
	if _, _, err := s.Login(ctx, "owner", "password123", c, m1); err != nil {
		t.Fatalf("login with totp: %v", err)
	}
	// Recovery code works once.
	if _, _, err := s.Login(ctx, "owner", "password123", codes[0], m1); err != nil {
		t.Fatalf("recovery code: %v", err)
	}
	if _, _, err := s.Login(ctx, "owner", "password123", codes[0], m1); err == nil {
		t.Fatal("recovery code reused")
	}
	u, _ = d.GetUser(ctx, u.ID)
	if err := s.TOTPDisable(ctx, u, codes[1]); err != nil {
		t.Fatalf("disable: %v", err)
	}
	if _, _, err := s.Login(ctx, "owner", "password123", "", m1); err != nil {
		t.Fatalf("login after disable: %v", err)
	}
}

func TestChangePasswordRevokesOthers(t *testing.T) {
	s, d := newSvc(t)
	ctx := context.Background()
	u, tok1, _ := s.Setup(ctx, "owner", "password123", m1)
	_, tok2, _ := s.Login(ctx, "owner", "password123", "", m1)
	_, sess1, _, _ := s.Authenticate(ctx, tok1, m1)
	if err := s.ChangePassword(ctx, u, sess1.ID, "wrong", "newpassword1"); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("wrong current: %v", err)
	}
	if err := s.ChangePassword(ctx, u, sess1.ID, "password123", "short"); code(err) != apperr.CodeValidation {
		t.Fatalf("short next: %v", err)
	}
	u, _ = d.GetUser(ctx, u.ID)
	if err := s.ChangePassword(ctx, u, sess1.ID, "password123", "newpassword1"); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := s.Authenticate(ctx, tok2, m1); err == nil {
		t.Fatal("other session should be revoked")
	}
	if _, _, _, err := s.Authenticate(ctx, tok1, m1); err != nil {
		t.Fatal("current session should survive")
	}
	if _, _, err := s.Login(ctx, "owner", "newpassword1", "", m1); err != nil {
		t.Fatal(err)
	}
}
