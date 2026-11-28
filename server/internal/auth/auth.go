// Package auth handles passwords, JWTs, input validation and the signed
// values (OAuth state, password-reset tokens) the server hands out.
package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

// TokenTTL matches jwt.sign(..., { expiresIn: '15d' }) in the Node server.
const TokenTTL = 15 * 24 * time.Hour

// CookieName is the cookie the Node server set ("jwt").
const CookieName = "jwt"

// HashPassword uses bcrypt cost 10, like bcrypt.genSalt(10) in Node. The
// hashes are interchangeable with the Node bcrypt package ($2a$/$2b$).
func HashPassword(pw string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(pw), 10)
	return string(b), err
}

func CheckPassword(hash, pw string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(pw)) == nil
}

// Tokens signs and verifies session JWTs and other signed values.
type Tokens struct {
	secret []byte
	now    func() time.Time
}

func NewTokens(secret string) *Tokens {
	return &Tokens{secret: []byte(secret), now: time.Now}
}

// SetClock replaces the clock (tests).
func (t *Tokens) SetClock(now func() time.Time) { t.now = now }

type sessionClaims struct {
	UserID int `json:"userId"`
	jwt.RegisteredClaims
}

// Sign issues {userId, iat, exp} with HS256, the same payload jsonwebtoken
// produced, so tokens from either server verify on the other.
func (t *Tokens) Sign(userID int) (string, error) {
	now := t.now()
	claims := sessionClaims{
		UserID: userID,
		RegisteredClaims: jwt.RegisteredClaims{
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(TokenTTL)),
		},
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(t.secret)
}

// Verify returns the user ID in a valid, unexpired session token.
func (t *Tokens) Verify(token string) (int, error) {
	var claims sessionClaims
	_, err := jwt.ParseWithClaims(token, &claims, func(*jwt.Token) (any, error) { return t.secret, nil },
		jwt.WithValidMethods([]string{"HS256", "HS384", "HS512"}),
		jwt.WithTimeFunc(t.now),
	)
	if err != nil {
		return 0, err
	}
	if claims.UserID <= 0 {
		return 0, errors.New("token has no userId")
	}
	return claims.UserID, nil
}

// SessionCookie builds the cookie generateToken() set in Node: httpOnly,
// path /, 15 days, SameSite=None+Secure in production and Lax otherwise.
func SessionCookie(token string, production bool, now time.Time) *http.Cookie {
	c := &http.Cookie{
		Name:     CookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   int(TokenTTL / time.Second),
		Expires:  now.Add(TokenTTL).UTC(),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	}
	if production {
		c.SameSite = http.SameSiteNoneMode
		c.Secure = true
	}
	return c
}

// ClearedSessionCookie mirrors res.clearCookie("jwt").
func ClearedSessionCookie() *http.Cookie {
	return &http.Cookie{Name: CookieName, Value: "", Path: "/", Expires: time.Unix(0, 0).UTC()}
}

// ---------------------------------------------------------- reset tokens

const resetTTL = time.Hour

type resetClaims struct {
	Purpose     string `json:"purpose"`
	Fingerprint string `json:"pwh"`
	jwt.RegisteredClaims
}

func passwordFingerprint(hash string) string {
	sum := sha256.Sum256([]byte(hash))
	return hex.EncodeToString(sum[:8])
}

// SignReset issues a one-hour password-reset token. It embeds a fingerprint
// of the current password hash, so it stops working once the password has
// been changed (single use) without needing a database column.
func (t *Tokens) SignReset(userID int, passwordHash string) (string, error) {
	now := t.now()
	claims := resetClaims{
		Purpose:     "password_reset",
		Fingerprint: passwordFingerprint(passwordHash),
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   fmt.Sprint(userID),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(resetTTL)),
		},
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(t.secret)
}

// ParseReset returns the user ID and fingerprint of a reset token.
func (t *Tokens) ParseReset(token string) (userID int, fingerprint string, err error) {
	var claims resetClaims
	_, err = jwt.ParseWithClaims(token, &claims, func(*jwt.Token) (any, error) { return t.secret, nil },
		jwt.WithValidMethods([]string{"HS256"}), jwt.WithTimeFunc(t.now))
	if err != nil {
		return 0, "", err
	}
	if claims.Purpose != "password_reset" {
		return 0, "", errors.New("not a reset token")
	}
	if _, err := fmt.Sscan(claims.Subject, &userID); err != nil {
		return 0, "", errors.New("bad subject")
	}
	return userID, claims.Fingerprint, nil
}

// ResetMatches reports whether a reset token's fingerprint matches the
// user's current password hash.
func ResetMatches(fingerprint, passwordHash string) bool {
	return hmac.Equal([]byte(fingerprint), []byte(passwordFingerprint(passwordHash)))
}

// ----------------------------------------------------------- OAuth state

// OAuth state format: "<platform>:<unix-seconds>.<nonce>.<signature>".
// The prefix before ":" is what the frontend reads to know which provider
// sent the callback (as with the Node server's "<platform>:<nonce>").
const stateTTL = time.Hour

// NewState creates a signed OAuth state for platform.
func (t *Tokens) NewState(platform string) string {
	nonce := make([]byte, 12)
	rand.Read(nonce) //nolint:errcheck // crypto/rand never fails on supported platforms
	body := fmt.Sprintf("%s:%d.%s", platform, t.now().Unix(), base64.RawURLEncoding.EncodeToString(nonce))
	return body + "." + t.sign("state", body)[:22]
}

// CheckState verifies a state produced by NewState for platform.
func (t *Tokens) CheckState(platform, state string) error {
	i := strings.LastIndex(state, ".")
	if i < 0 {
		return errors.New("malformed state")
	}
	body, sig := state[:i], state[i+1:]
	want := t.sign("state", body)[:22]
	if !hmac.Equal([]byte(sig), []byte(want)) {
		return errors.New("state signature mismatch")
	}
	p, rest, ok := strings.Cut(body, ":")
	if !ok || p != platform {
		return errors.New("state is for another platform")
	}
	var ts int64
	if _, err := fmt.Sscanf(rest, "%d.", &ts); err != nil {
		return errors.New("malformed state timestamp")
	}
	if t.now().Sub(time.Unix(ts, 0)) > stateTTL {
		return errors.New("state expired")
	}
	return nil
}

// PKCEVerifier derives the PKCE code_verifier from the state, so the
// verifier never has to be stored: the login redirect and the later token
// exchange (a separate request from the frontend) both compute it.
func (t *Tokens) PKCEVerifier(state string) string {
	return t.sign("pkce", state) // 43 chars of base64url, within RFC 7636's 43-128
}

func (t *Tokens) sign(purpose, msg string) string {
	m := hmac.New(sha256.New, t.secret)
	m.Write([]byte(purpose + "\x00" + msg))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// OTP returns a random six-digit code (100000-999999), like the Node
// Math.floor(100000 + Math.random() * 900000), but from crypto/rand.
func OTP() string {
	n, err := rand.Int(rand.Reader, big.NewInt(900000))
	if err != nil {
		panic(err)
	}
	return fmt.Sprint(100000 + n.Int64())
}
