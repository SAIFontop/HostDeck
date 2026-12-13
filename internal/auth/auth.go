// Package auth implements accounts, server-side sessions, TOTP 2FA and login rate limiting.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/pquerna/otp/totp"

	"github.com/hostdeck/hostdeck/internal/apperr"
	"github.com/hostdeck/hostdeck/internal/db"
)

const (
	CookieName      = "hd_session"
	SessionLifetime = 30 * 24 * time.Hour
	// touchInterval limits how often last-seen / expiry are written.
	touchInterval = time.Minute
)

// Roles.
const (
	RoleOwner = "owner"
	RoleAdmin = "admin"
	RoleUser  = "user"
)

var (
	ErrAlreadySetup       = apperr.Conflict("HostDeck is already set up")
	ErrInvalidCredentials = apperr.Unauthorized("invalid username or password")
	ErrWrongPassword      = apperr.Validation("current password is incorrect")
	ErrTOTPRequired       = apperr.New(http.StatusUnauthorized, apperr.CodeTOTPRequired, "two-factor code required")
	ErrInvalidTOTP        = apperr.Validation("invalid two-factor code")
	ErrInvalidLoginTOTP   = apperr.Unauthorized("invalid two-factor code")
	ErrRateLimited        = apperr.New(http.StatusTooManyRequests, apperr.CodeRateLimited, "too many failed attempts, try again in a few minutes")
	ErrNoSession          = apperr.Unauthorized("not logged in")
	ErrUsernameTaken      = apperr.Conflict("username already taken")
)

func invalid(format string, a ...any) error { return apperr.Validation(format, a...) }

// Meta describes the client of a request.
type Meta struct {
	IP        string
	UserAgent string
}

// Service is the auth API used by HTTP handlers.
type Service struct {
	db      *db.DB
	setupMu sync.Mutex
	ipLim   *limiter
	userLim *limiter
	now     func() time.Time
}

func New(d *db.DB) *Service {
	return &Service{
		db:      d,
		ipLim:   newLimiter(10, 15*time.Minute),
		userLim: newLimiter(5, 15*time.Minute),
		now:     time.Now,
	}
}

var usernameRe = regexp.MustCompile(`^[A-Za-z0-9_.-]{3,32}$`)

// ValidateUsername checks the username format.
func ValidateUsername(u string) error {
	if !usernameRe.MatchString(u) {
		return invalid("username must be 3-32 characters: letters, digits, _ . -")
	}
	return nil
}

// ValidatePassword checks password strength.
func ValidatePassword(p string) error {
	if len(p) < 8 {
		return invalid("password must be at least 8 characters")
	}
	if len(p) > 256 {
		return invalid("password is too long")
	}
	return nil
}

// ValidRole reports whether r is a known role.
func ValidRole(r string) bool { return r == RoleOwner || r == RoleAdmin || r == RoleUser }

// NeedsSetup reports whether no account exists yet.
func (s *Service) NeedsSetup(ctx context.Context) (bool, error) {
	n, err := s.db.CountUsers(ctx)
	return n == 0, err
}

// Setup creates the owner account and logs it in. Fails with ErrAlreadySetup once any user exists.
func (s *Service) Setup(ctx context.Context, username, password string, m Meta) (*db.User, string, error) {
	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	need, err := s.NeedsSetup(ctx)
	if err != nil {
		return nil, "", err
	}
	if !need {
		return nil, "", ErrAlreadySetup
	}
	u, err := s.CreateUser(ctx, username, password, RoleOwner)
	if err != nil {
		return nil, "", err
	}
	tok, err := s.newSession(ctx, u.ID, m)
	if err != nil {
		return nil, "", err
	}
	_ = s.db.Audit(ctx, u.ID, u.Username, "setup", u.Username, m.IP)
	return u, tok, nil
}

// CreateUser validates and stores a new user.
func (s *Service) CreateUser(ctx context.Context, username, password, role string) (*db.User, error) {
	username = strings.TrimSpace(username)
	if err := ValidateUsername(username); err != nil {
		return nil, err
	}
	if err := ValidatePassword(password); err != nil {
		return nil, err
	}
	if !ValidRole(role) {
		return nil, invalid("invalid role")
	}
	if _, err := s.db.GetUserByName(ctx, username); err == nil {
		return nil, ErrUsernameTaken
	}
	h, err := HashPassword(password)
	if err != nil {
		return nil, err
	}
	u := &db.User{Username: username, PasswordHash: h, Role: role}
	if err := s.db.CreateUser(ctx, u); err != nil {
		return nil, err
	}
	return u, nil
}

// Login verifies credentials (+ TOTP when enabled) and creates a session.
func (s *Service) Login(ctx context.Context, username, password, code string, m Meta) (*db.User, string, error) {
	userKey := "u:" + strings.ToLower(strings.TrimSpace(username))
	if s.ipLim.Blocked(m.IP) || s.userLim.Blocked(userKey) {
		_ = s.db.Audit(ctx, "", username, "login.blocked", username, m.IP)
		return nil, "", ErrRateLimited
	}
	fail := func(err error) (*db.User, string, error) {
		s.ipLim.Fail(m.IP)
		s.userLim.Fail(userKey)
		_ = s.db.Audit(ctx, "", username, "login.failed", username, m.IP)
		return nil, "", err
	}
	u, err := s.db.GetUserByName(ctx, strings.TrimSpace(username))
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			_, _ = VerifyPassword(password, dummyHash)
			return fail(ErrInvalidCredentials)
		}
		return nil, "", err
	}
	ok, err := VerifyPassword(password, u.PasswordHash)
	if err != nil {
		return nil, "", err
	}
	if !ok {
		return fail(ErrInvalidCredentials)
	}
	if u.TOTPEnabled {
		if strings.TrimSpace(code) == "" {
			return nil, "", ErrTOTPRequired
		}
		ok, err := s.checkSecondFactor(ctx, u, code)
		if err != nil {
			return nil, "", err
		}
		if !ok {
			return fail(ErrInvalidLoginTOTP)
		}
	}
	s.ipLim.Reset(m.IP)
	s.userLim.Reset(userKey)
	tok, err := s.newSession(ctx, u.ID, m)
	if err != nil {
		return nil, "", err
	}
	_ = s.db.Audit(ctx, u.ID, u.Username, "login", u.Username, m.IP)
	return u, tok, nil
}

// checkSecondFactor accepts a TOTP code or consumes an unused recovery code.
func (s *Service) checkSecondFactor(ctx context.Context, u *db.User, code string) (bool, error) {
	code = strings.TrimSpace(code)
	secret, err := s.totpSecret(u)
	if err != nil {
		return false, err
	}
	if secret != "" && totp.Validate(strings.ReplaceAll(code, " ", ""), secret) {
		return true, nil
	}
	h := hashCode(code)
	for i, rc := range u.RecoveryCodes {
		if rc == h {
			u.RecoveryCodes = append(u.RecoveryCodes[:i:i], u.RecoveryCodes[i+1:]...)
			if err := s.db.UpdateUser(ctx, u); err != nil {
				return false, err
			}
			return true, nil
		}
	}
	return false, nil
}

func (s *Service) totpSecret(u *db.User) (string, error) {
	if len(u.TOTPSecret) == 0 {
		return "", nil
	}
	p, err := s.db.Cipher().Decrypt(u.TOTPSecret)
	if err != nil {
		return "", err
	}
	return string(p), nil
}

func hashToken(tok string) string {
	h := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(h[:])
}

func hashCode(code string) string {
	return hashToken(strings.ToLower(strings.ReplaceAll(strings.TrimSpace(code), " ", "")))
}

func (s *Service) newSession(ctx context.Context, userID string, m Meta) (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	tok := base64.RawURLEncoding.EncodeToString(b)
	now := s.now().UTC()
	sess := &db.Session{
		ID: db.NewID(12), UserID: userID, TokenHash: hashToken(tok),
		UserAgent: truncate(m.UserAgent, 512), IP: m.IP,
		CreatedAt: now, LastSeenAt: now, ExpiresAt: now.Add(SessionLifetime),
	}
	if err := s.db.CreateSession(ctx, sess); err != nil {
		return "", err
	}
	return tok, nil
}

// Authenticate resolves a session token. refreshed is true when the expiry was extended
// (the caller should re-send the cookie).
func (s *Service) Authenticate(ctx context.Context, token string, m Meta) (u *db.User, sess *db.Session, refreshed bool, err error) {
	if token == "" {
		return nil, nil, false, ErrNoSession
	}
	sess, err = s.db.GetSessionByTokenHash(ctx, hashToken(token))
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return nil, nil, false, ErrNoSession
		}
		return nil, nil, false, err
	}
	now := s.now().UTC()
	if !now.Before(sess.ExpiresAt) {
		_ = s.db.DeleteSession(ctx, sess.UserID, sess.ID)
		return nil, nil, false, ErrNoSession
	}
	u, err = s.db.GetUser(ctx, sess.UserID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return nil, nil, false, ErrNoSession
		}
		return nil, nil, false, err
	}
	if now.Sub(sess.LastSeenAt) >= touchInterval || sess.IP != m.IP {
		sess.LastSeenAt, sess.ExpiresAt, sess.IP = now, now.Add(SessionLifetime), m.IP
		if m.UserAgent != "" {
			sess.UserAgent = truncate(m.UserAgent, 512)
		}
		if err := s.db.TouchSession(ctx, sess.ID, sess.IP, sess.UserAgent, sess.LastSeenAt, sess.ExpiresAt); err != nil {
			return nil, nil, false, err
		}
		refreshed = true
	}
	return u, sess, refreshed, nil
}

// Logout deletes the session for token.
func (s *Service) Logout(ctx context.Context, sess *db.Session) error {
	return s.db.DeleteSession(ctx, sess.UserID, sess.ID)
}

// SessionView is the API shape of a session.
type SessionView struct {
	ID         string    `json:"id"`
	Current    bool      `json:"current"`
	UserAgent  string    `json:"userAgent"`
	IP         string    `json:"ip"`
	CreatedAt  time.Time `json:"createdAt"`
	LastSeenAt time.Time `json:"lastSeenAt"`
}

// ListSessions returns the user's active sessions, marking the current one.
func (s *Service) ListSessions(ctx context.Context, userID, currentID string) ([]SessionView, error) {
	list, err := s.db.ListSessions(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]SessionView, 0, len(list))
	for _, x := range list {
		out = append(out, SessionView{ID: x.ID, Current: x.ID == currentID, UserAgent: x.UserAgent, IP: x.IP, CreatedAt: x.CreatedAt, LastSeenAt: x.LastSeenAt})
	}
	return out, nil
}

// RevokeSession deletes one of the user's sessions.
func (s *Service) RevokeSession(ctx context.Context, userID, id string) error {
	return s.db.DeleteSession(ctx, userID, id)
}

// RevokeOthers deletes all of the user's sessions except keepID.
func (s *Service) RevokeOthers(ctx context.Context, userID, keepID string) error {
	return s.db.DeleteSessionsExcept(ctx, userID, keepID)
}

// ChangePassword verifies current, sets next and revokes the user's other sessions.
func (s *Service) ChangePassword(ctx context.Context, u *db.User, keepSession, current, next string) error {
	ok, err := VerifyPassword(current, u.PasswordHash)
	if err != nil {
		return err
	}
	if !ok {
		return ErrWrongPassword
	}
	if err := s.SetPassword(ctx, u, next); err != nil {
		return err
	}
	return s.db.DeleteSessionsExcept(ctx, u.ID, keepSession)
}

// SetPassword validates and stores a new password (no session changes).
func (s *Service) SetPassword(ctx context.Context, u *db.User, next string) error {
	if err := ValidatePassword(next); err != nil {
		return err
	}
	h, err := HashPassword(next)
	if err != nil {
		return err
	}
	u.PasswordHash = h
	return s.db.UpdateUser(ctx, u)
}

// TOTPSetup generates a new pending secret for u (not active until TOTPEnable).
func (s *Service) TOTPSetup(ctx context.Context, u *db.User) (secret, url string, err error) {
	if u.TOTPEnabled {
		return "", "", invalid("two-factor authentication is already enabled")
	}
	key, err := totp.Generate(totp.GenerateOpts{Issuer: "HostDeck", AccountName: u.Username})
	if err != nil {
		return "", "", err
	}
	enc, err := s.db.Cipher().Encrypt([]byte(key.Secret()))
	if err != nil {
		return "", "", err
	}
	u.TOTPSecret = enc
	if err := s.db.UpdateUser(ctx, u); err != nil {
		return "", "", err
	}
	return key.Secret(), key.URL(), nil
}

// TOTPEnable activates the pending secret after verifying code; returns recovery codes.
func (s *Service) TOTPEnable(ctx context.Context, u *db.User, code string) ([]string, error) {
	if u.TOTPEnabled {
		return nil, invalid("two-factor authentication is already enabled")
	}
	secret, err := s.totpSecret(u)
	if err != nil {
		return nil, err
	}
	if secret == "" {
		return nil, invalid("run two-factor setup first")
	}
	if !totp.Validate(strings.ReplaceAll(strings.TrimSpace(code), " ", ""), secret) {
		return nil, ErrInvalidTOTP
	}
	codes := make([]string, 10)
	hashes := make([]string, 10)
	for i := range codes {
		codes[i] = recoveryCode()
		hashes[i] = hashCode(codes[i])
	}
	u.TOTPEnabled = true
	u.RecoveryCodes = hashes
	if err := s.db.UpdateUser(ctx, u); err != nil {
		return nil, err
	}
	return codes, nil
}

// TOTPDisable turns 2FA off after verifying a TOTP or recovery code.
func (s *Service) TOTPDisable(ctx context.Context, u *db.User, code string) error {
	if !u.TOTPEnabled {
		return invalid("two-factor authentication is not enabled")
	}
	ok, err := s.checkSecondFactor(ctx, u, code)
	if err != nil {
		return err
	}
	if !ok {
		return ErrInvalidTOTP
	}
	return s.DisableTOTP(ctx, u)
}

// DisableTOTP clears 2FA without verification (used by the CLI reset).
func (s *Service) DisableTOTP(ctx context.Context, u *db.User) error {
	u.TOTPEnabled = false
	u.TOTPSecret = nil
	u.RecoveryCodes = nil
	return s.db.UpdateUser(ctx, u)
}

func recoveryCode() string {
	const alphabet = "abcdefghjkmnpqrstuvwxyz23456789"
	b := make([]byte, 10)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	for i := range b {
		b[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return string(b[:5]) + "-" + string(b[5:])
}

// RandomPassword returns a random password for resets.
func RandomPassword() string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
