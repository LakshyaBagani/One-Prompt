package auth

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"
)

// Produced by the Node server's jsonwebtoken:
// jwt.sign({userId: 42}, "node-compat-test-secret", {expiresIn: "15d"})
const nodeToken = "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJ1c2VySWQiOjQyLCJpYXQiOjE3OTU4NDU5OTQsImV4cCI6MTc5NzE0MTk5NH0.zcDqGx5xh6tR6cQNtnmM0QOnE2-tML6rSjvcYjlpUe0"
const nodeTokenIAT = 1795845994

// Produced by the Node server's bcrypt: bcrypt.hashSync("Node#Compat1", 10)
const nodeHash = "$2b$10$RsyHInxUeWFkaTbDJPUSVOeiMWtEWYlJw6u8vBH88k21m6gGT3uPW"

func fixedClock(t time.Time) func() time.Time { return func() time.Time { return t } }

func TestVerifiesTokenIssuedByNode(t *testing.T) {
	tk := NewTokens("node-compat-test-secret")
	tk.SetClock(fixedClock(time.Unix(nodeTokenIAT+3600, 0)))
	id, err := tk.Verify(nodeToken)
	if err != nil || id != 42 {
		t.Fatalf("Verify(node token) = %d, %v; want 42", id, err)
	}
	tk.SetClock(fixedClock(time.Unix(nodeTokenIAT, 0).Add(TokenTTL + time.Minute)))
	if _, err := tk.Verify(nodeToken); err == nil {
		t.Fatal("expired node token accepted")
	}
	if _, err := NewTokens("other-secret").Verify(nodeToken); err == nil {
		t.Fatal("token accepted with the wrong secret")
	}
}

func TestSignMatchesNodePayload(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	tk := NewTokens("s3cret")
	tk.SetClock(fixedClock(now))
	tok, err := tk.Sign(7)
	if err != nil {
		t.Fatal(err)
	}
	id, err := tk.Verify(tok)
	if err != nil || id != 7 {
		t.Fatalf("round trip = %d, %v", id, err)
	}
	// 15 days, like expiresIn: '15d'
	tk.SetClock(fixedClock(now.Add(15*24*time.Hour - time.Second)))
	if _, err := tk.Verify(tok); err != nil {
		t.Fatalf("token should still be valid: %v", err)
	}
	tk.SetClock(fixedClock(now.Add(15*24*time.Hour + time.Second)))
	if _, err := tk.Verify(tok); err == nil {
		t.Fatal("token should have expired after 15 days")
	}
}

func TestRejectsUnsignedAndGarbage(t *testing.T) {
	tk := NewTokens("s3cret")
	none := "eyJhbGciOiJub25lIiwidHlwIjoiSldUIn0.eyJ1c2VySWQiOjF9."
	for _, tok := range []string{"", "abc", none, nodeToken + "x"} {
		if _, err := tk.Verify(tok); err == nil {
			t.Errorf("Verify(%q) accepted", tok)
		}
	}
}

func TestPasswordHashesInteroperateWithNode(t *testing.T) {
	if !CheckPassword(nodeHash, "Node#Compat1") {
		t.Fatal("Node bcrypt hash not accepted")
	}
	if CheckPassword(nodeHash, "wrong") {
		t.Fatal("wrong password accepted")
	}
	h, err := HashPassword("Go#Compat1")
	if err != nil || !strings.HasPrefix(h, "$2a$10$") || !CheckPassword(h, "Go#Compat1") {
		t.Fatalf("HashPassword = %q, %v", h, err)
	}
}

func TestSessionCookie(t *testing.T) {
	now := time.Now()
	dev := SessionCookie("tok", false, now)
	if dev.Name != "jwt" || !dev.HttpOnly || dev.Secure || dev.SameSite != http.SameSiteLaxMode || dev.Path != "/" || dev.MaxAge != 15*24*3600 {
		t.Errorf("dev cookie = %+v", dev)
	}
	prod := SessionCookie("tok", true, now)
	if !prod.Secure || prod.SameSite != http.SameSiteNoneMode {
		t.Errorf("prod cookie = %+v", prod)
	}
	if c := ClearedSessionCookie(); c.Name != "jwt" || !c.Expires.Before(now) {
		t.Errorf("cleared cookie = %+v", c)
	}
}

func TestOAuthState(t *testing.T) {
	now := time.Now()
	tk := NewTokens("s3cret")
	tk.SetClock(fixedClock(now))
	st := tk.NewState("twitter")
	if !strings.HasPrefix(st, "twitter:") {
		t.Fatalf("state %q lacks the platform prefix the frontend reads", st)
	}
	if err := tk.CheckState("twitter", st); err != nil {
		t.Fatalf("valid state rejected: %v", err)
	}
	if err := tk.CheckState("reddit", st); err == nil {
		t.Error("state accepted for another platform")
	}
	if err := tk.CheckState("twitter", st[:len(st)-1]+"x"); err == nil {
		t.Error("tampered state accepted")
	}
	if err := NewTokens("other").CheckState("twitter", st); err == nil {
		t.Error("state from another secret accepted")
	}
	tk.SetClock(fixedClock(now.Add(2 * time.Hour)))
	if err := tk.CheckState("twitter", st); err == nil {
		t.Error("expired state accepted")
	}
}

func TestPKCEVerifierIsDerivedFromState(t *testing.T) {
	tk := NewTokens("s3cret")
	st := tk.NewState("twitter")
	v1, v2 := tk.PKCEVerifier(st), tk.PKCEVerifier(st)
	if v1 != v2 || len(v1) < 43 || len(v1) > 128 {
		t.Fatalf("verifier %q (len %d) not stable or outside RFC 7636 length", v1, len(v1))
	}
	if tk.PKCEVerifier(tk.NewState("twitter")) == v1 {
		t.Fatal("different states produced the same verifier")
	}
	if oauth2.S256ChallengeFromVerifier(v1) == v1 {
		t.Fatal("challenge should differ from verifier")
	}
}

func TestResetTokenIsSingleUse(t *testing.T) {
	tk := NewTokens("s3cret")
	hash, _ := HashPassword("Old#Pass1")
	tok, err := tk.SignReset(5, hash)
	if err != nil {
		t.Fatal(err)
	}
	id, fp, err := tk.ParseReset(tok)
	if err != nil || id != 5 || !ResetMatches(fp, hash) {
		t.Fatalf("ParseReset = %d %q %v", id, fp, err)
	}
	newHash, _ := HashPassword("New#Pass1")
	if ResetMatches(fp, newHash) {
		t.Fatal("reset token still valid after the password changed")
	}
	session, _ := tk.Sign(5)
	if _, _, err := tk.ParseReset(session); err == nil {
		t.Fatal("session token accepted as a reset token")
	}
}

func TestValidateSignup(t *testing.T) {
	cases := []struct {
		name, email, pw string
		ok              bool
	}{
		{"Ada Lovelace", "ADA@Example.com ", "Str0ng#Pass", true},
		{"A", "ada@example.com", "Str0ng#Pass", false},                        // name too short
		{"Ada99", "ada@example.com", "Str0ng#Pass", false},                    // digits in name
		{"Ada", "ada@example", "Str0ng#Pass", false},                          // no TLD
		{"Ada", ".ada@example.com", "Str0ng#Pass", false},                     // leading dot
		{"Ada", "a..da@example.com", "Str0ng#Pass", false},                    // double dot
		{"Ada", "ada@example.com", "short#1A", true},                          // exactly 8
		{"Ada", "ada@example.com", "Sh0rt#", false},                           // < 8
		{"Ada", "ada@example.com", "alllower#1", false},                       // no upper
		{"Ada", "ada@example.com", "ALLUPPER#1", false},                       // no lower
		{"Ada", "ada@example.com", "NoDigits#x", false},                       // no digit
		{"Ada", "ada@example.com", "NoSpecial1x", false},                      // no special
		{strings.Repeat("a", 51), "ada@example.com", "Str0ng#Pass", false},    // name > 50
		{"Ada", "ada@example.com", strings.Repeat("Aa1#", 25) + "x", false}, // > 100
	}
	for _, c := range cases {
		in, ok := ValidateSignup(c.name, c.email, c.pw)
		if ok != c.ok {
			t.Errorf("ValidateSignup(%q, %q, %q) ok=%v want %v", c.name, c.email, c.pw, ok, c.ok)
		}
		if ok && in.Email != strings.TrimSpace(strings.ToLower(c.email)) {
			t.Errorf("email not normalised: %q", in.Email)
		}
	}
	if _, ok := ValidateSignup(nil, "a@b.co", "Str0ng#Pass"); ok {
		t.Error("missing name accepted")
	}
	if _, ok := ValidateSignup("Ada", 123, "Str0ng#Pass"); ok {
		t.Error("numeric email accepted")
	}
}

func TestLenCountsUTF16LikeJavaScript(t *testing.T) {
	if Len("hello") != 5 || Len("héllo") != 5 || Len("😀") != 2 || Len("a😀b") != 4 {
		t.Fatal("Len must match JavaScript String.length")
	}
}

func TestOTP(t *testing.T) {
	for i := 0; i < 200; i++ {
		c := OTP()
		if len(c) != 6 || c[0] == '0' {
			t.Fatalf("OTP %q is not a 6-digit code in 100000-999999", c)
		}
	}
}
