package auth

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf16"
)

// Len counts a string the way JavaScript's String.length does (UTF-16 code
// units). The client and the Node server measure every limit this way.
func Len(s string) int { return len(utf16.Encode([]rune(s))) }

// Same email pattern as zod v4's z.string().email().
var emailRe = regexp.MustCompile(`^(?:[A-Za-z0-9_'+\-.]*)[A-Za-z0-9_+-]@(?:[A-Za-z0-9][A-Za-z0-9\-]*\.)+[A-Za-z]{2,}$`)

// ValidEmail applies zod's email rule (no leading dot, no "..").
func ValidEmail(e string) bool {
	return !strings.HasPrefix(e, ".") && !strings.Contains(e, "..") && emailRe.MatchString(e)
}

var nameRe = regexp.MustCompile(`^[a-zA-Z\s]+$`)

// NormalizeEmail mirrors z.string().toLowerCase().trim().
func NormalizeEmail(e string) string { return strings.TrimSpace(strings.ToLower(e)) }

// SignupInput is the body of POST /auth/signup.
type SignupInput struct {
	Name, Email, Password string
}

// ValidateSignup applies model/authZodSchema.ts signupSchema and returns
// the normalised input, or ok=false.
func ValidateSignup(name, email, password any) (SignupInput, bool) {
	n, ok1 := name.(string)
	e, ok2 := email.(string)
	p, ok3 := password.(string)
	if !ok1 || !ok2 || !ok3 {
		return SignupInput{}, false
	}
	n = strings.TrimSpace(n)
	e = NormalizeEmail(e)
	if l := Len(n); l < 2 || l > 50 || !nameRe.MatchString(n) {
		return SignupInput{}, false
	}
	if !ValidEmail(e) {
		return SignupInput{}, false
	}
	if PasswordProblem(p) != "" {
		return SignupInput{}, false
	}
	return SignupInput{Name: n, Email: e, Password: p}, true
}

// PasswordProblem returns the first rule a password breaks, or "".
func PasswordProblem(p string) string {
	switch l := Len(p); {
	case l < 8:
		return "Password must be at least 8 characters long"
	case l > 100:
		return "Password must be at most 100 characters long"
	}
	var upper, lower, digit, special bool
	for _, r := range p {
		switch {
		case r >= 'A' && r <= 'Z':
			upper = true
		case r >= 'a' && r <= 'z':
			lower = true
		case r >= '0' && r <= '9':
			digit = true
		default:
			special = true
		}
	}
	switch {
	case !upper:
		return "Password must contain at least one uppercase letter"
	case !lower:
		return "Password must contain at least one lowercase letter"
	case !digit:
		return "Password must contain at least one number"
	case !special:
		return "Password must contain at least one special character"
	}
	return ""
}

// ValidateLogin applies loginSchema.
func ValidateLogin(email, password any) (string, string, bool) {
	e, ok1 := email.(string)
	p, ok2 := password.(string)
	if !ok1 || !ok2 {
		return "", "", false
	}
	e = NormalizeEmail(e)
	if !ValidEmail(e) || p == "" {
		return "", "", false
	}
	return e, p, true
}

// IsBlank mirrors !text?.trim() in JavaScript.
func IsBlank(s string) bool {
	return strings.TrimFunc(s, unicode.IsSpace) == ""
}
