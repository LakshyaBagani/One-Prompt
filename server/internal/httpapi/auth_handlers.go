package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/LakshyaBagani/One-Prompt/server/internal/auth"
	"github.com/LakshyaBagani/One-Prompt/server/internal/db"
	"github.com/LakshyaBagani/One-Prompt/server/internal/mail"
	"github.com/LakshyaBagani/One-Prompt/server/internal/publish"
)

// issueSession signs a JWT and sets the "jwt" cookie (utils/token.ts).
func (s *Server) issueSession(w http.ResponseWriter, userID int) (string, error) {
	token, err := s.Tokens.Sign(userID)
	if err != nil {
		return "", err
	}
	http.SetCookie(w, auth.SessionCookie(token, s.Cfg.IsProduction(), s.now()))
	return token, nil
}

// sendCode stores a fresh OTP for email and mails it.
func (s *Server) sendCode(ctx context.Context, email string) (found bool, err error) {
	code := auth.OTP()
	found, err = s.Store.SetOTP(ctx, email, code)
	if err != nil || !found {
		return found, err
	}
	mctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return true, s.Mail.Send(mctx, mail.OTPMessage(email, code))
}

// Without SMTP (and without the dev logger) no email can be sent, so an
// address cannot be verified and a password cannot be reset by email. The
// routes say so plainly instead of failing after the fact.
const (
	msgSignupUnavailable = "Email verification isn't available yet, so new accounts can't be created right now. Please check back soon."
	msgOTPUnavailable    = "Email verification isn't available yet, so a code can't be sent right now."
	msgResetUnavailable  = "Password reset by email isn't available yet."
)

func (s *Server) emailAvailable() bool { return mail.Available(s.Mail) }

// GET /auth/options: what the sign-up and reset forms can offer.
func (s *Server) authOptions(w http.ResponseWriter, r *http.Request) {
	ok := s.emailAvailable()
	out := map[string]any{"success": true, "emailVerification": ok, "signup": ok, "passwordReset": ok}
	if !ok {
		out["message"] = msgSignupUnavailable
	}
	writeJSON(w, http.StatusOK, out)
}

// POST /auth/signup
func (s *Server) signup(w http.ResponseWriter, r *http.Request) {
	b, ok := readJSON(w, r)
	if !ok {
		return
	}
	// Refuse before creating anything: an account nobody can verify would
	// only block the address once email works.
	if !s.emailAvailable() {
		fail(w, http.StatusServiceUnavailable, msgSignupUnavailable)
		return
	}
	in, valid := auth.ValidateSignup(b["name"], b["email"], b["password"])
	if !valid {
		fail(w, http.StatusBadRequest, "Validation failed")
		return
	}
	existing, err := s.Store.UserByEmail(r.Context(), in.Email)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	if existing != nil {
		fail(w, http.StatusBadRequest, "User already exists")
		return
	}
	hash, err := auth.HashPassword(in.Password)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	user, err := s.Store.CreateUser(r.Context(), in.Name, in.Email, hash)
	if errors.Is(err, db.ErrUniqueViolation) {
		fail(w, http.StatusBadRequest, "User already exists")
		return
	}
	if err != nil {
		s.internal(w, r, err)
		return
	}
	// The frontend moves straight to "enter the code we emailed you" after
	// signup but never calls /auth/otp, so the code is sent here. A mail
	// failure does not undo the signup; /auth/otp can resend.
	if _, err := s.sendCode(r.Context(), user.Email); err != nil {
		s.Log.Error("verification email failed", "user_id", user.ID, "err", err)
	}
	token, err := s.issueSession(w, user.ID)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"success": true,
		"message": "User signup successfully",
		"user":    user, // password hash and OTP are never serialised
		"token":   token,
	})
}

// POST /auth/login
func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	b, ok := readJSON(w, r)
	if !ok {
		return
	}
	email, password, valid := auth.ValidateLogin(b["email"], b["password"])
	if !valid {
		fail(w, http.StatusBadRequest, "Validation failed")
		return
	}
	user, err := s.Store.UserByEmail(r.Context(), email)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	if user == nil {
		fail(w, http.StatusNotFound, "User does not exists")
		return
	}
	if !auth.CheckPassword(user.Password, password) {
		fail(w, http.StatusUnauthorized, "Password does not match")
		return
	}
	token, err := s.issueSession(w, user.ID)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"message": "User logged in successfully",
		"token":   token,
		"user":    map[string]any{"email": user.Email, "id": user.ID, "name": user.Name},
	})
}

// POST /auth/logout
func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, auth.ClearedSessionCookie())
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "message": "User log out successfully"})
}

// POST /auth/otp
func (s *Server) sendOTP(w http.ResponseWriter, r *http.Request) {
	b, ok := readJSON(w, r)
	if !ok {
		return
	}
	email := str(b, "email")
	if email == "" {
		fail(w, http.StatusBadRequest, "Email is required")
		return
	}
	if !s.emailAvailable() {
		fail(w, http.StatusServiceUnavailable, msgOTPUnavailable)
		return
	}
	found, err := s.sendCode(r.Context(), email)
	if err != nil {
		if found {
			s.Log.Error("verification email failed", "err", err)
			fail(w, http.StatusInternalServerError, "Failed to send OTP email")
			return
		}
		s.internal(w, r, err)
		return
	}
	if !found {
		fail(w, http.StatusNotFound, "User not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "message": "OTP send successfully!"})
}

// POST /auth/verifyOTP
func (s *Server) verifyOTP(w http.ResponseWriter, r *http.Request) {
	b, ok := readJSON(w, r)
	if !ok {
		return
	}
	if !truthy(b, "verificationCode") {
		fail(w, http.StatusBadRequest, "OTP not received")
		return
	}
	code := str(b, "verificationCode")
	user, err := s.Store.UserByEmail(r.Context(), str(b, "email"))
	if err != nil {
		s.internal(w, r, err)
		return
	}
	if user == nil {
		fail(w, http.StatusBadRequest, "User not found")
		return
	}
	if user.OTPCode == "" || code != user.OTPCode {
		fail(w, http.StatusBadRequest, "Invalid OTP")
		return
	}
	if err := s.Store.MarkVerified(r.Context(), user.Email); err != nil {
		s.internal(w, r, err)
		return
	}
	// The frontend stores data.token after verification when present; the
	// Node server sent none, which left a fresh signup without a usable
	// session. A token is returned so the user is signed in.
	token, err := s.issueSession(w, user.ID)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"message": "Email verified successfully",
		"token":   token,
		"user":    map[string]any{"id": user.ID, "email": user.Email, "name": user.Name},
	})
}

// POST /auth/resetPassword accepts three bodies:
//   - {email, password, newPassword}: change password (the Node behaviour)
//   - {email}: send a reset link (the frontend's "forgot password" form)
//   - {token, password}: set a new password from the link (/reset-password)
func (s *Server) resetPassword(w http.ResponseWriter, r *http.Request) {
	b, ok := readJSON(w, r)
	if !ok {
		return
	}
	email, password, newPassword, token := str(b, "email"), str(b, "password"), str(b, "newPassword"), str(b, "token")

	switch {
	case token != "":
		s.resetWithToken(w, r, token, password)
		return
	case email != "" && password == "" && newPassword == "":
		s.sendResetLink(w, r, auth.NormalizeEmail(email))
		return
	}

	if password == "" || newPassword == "" || email == "" {
		fail(w, http.StatusBadRequest, "Invalid creditentials")
		return
	}
	if password == newPassword {
		fail(w, http.StatusBadRequest, "Password cannot be same")
		return
	}
	user, err := s.Store.UserByEmail(r.Context(), email)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	if user == nil {
		fail(w, http.StatusBadRequest, "User not found")
		return
	}
	if !auth.CheckPassword(user.Password, password) {
		fail(w, http.StatusUnauthorized, "Invalid credientials")
		return
	}
	hash, err := auth.HashPassword(newPassword)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	if err := s.Store.SetPassword(r.Context(), user.ID, hash); err != nil {
		s.internal(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "message": "Password reset successfully"})
}

func (s *Server) sendResetLink(w http.ResponseWriter, r *http.Request, email string) {
	const msg = "If an account exists for that email, a password reset link has been sent."
	// Checked before the lookup, so the answer never depends on whether the
	// account exists.
	if !s.emailAvailable() {
		fail(w, http.StatusServiceUnavailable, msgResetUnavailable)
		return
	}
	user, err := s.Store.UserByEmail(r.Context(), email)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	if user != nil {
		token, err := s.Tokens.SignReset(user.ID, user.Password)
		if err != nil {
			s.internal(w, r, err)
			return
		}
		link := s.Cfg.ClientURL + "/reset-password?token=" + url.QueryEscape(token)
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		if err := s.Mail.Send(ctx, mail.ResetMessage(user.Email, link)); err != nil {
			s.Log.Error("password reset email failed", "user_id", user.ID, "err", err)
			fail(w, http.StatusInternalServerError, "Failed to send reset email")
			return
		}
	}
	// Same answer whether or not the account exists.
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "message": msg})
}

func (s *Server) resetWithToken(w http.ResponseWriter, r *http.Request, token, password string) {
	id, fp, err := s.Tokens.ParseReset(token)
	if err != nil {
		fail(w, http.StatusBadRequest, "Invalid or expired reset link")
		return
	}
	user, err := s.Store.UserByID(r.Context(), id)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	if user == nil || !auth.ResetMatches(fp, user.Password) {
		fail(w, http.StatusBadRequest, "Invalid or expired reset link")
		return
	}
	if p := auth.PasswordProblem(password); p != "" {
		fail(w, http.StatusBadRequest, p)
		return
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	if err := s.Store.SetPassword(r.Context(), user.ID, hash); err != nil {
		s.internal(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "message": "Password reset successfully"})
}

// GET /auth/me: profile and plan usage.
func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	user, err := s.Store.UserByID(r.Context(), userID(r))
	if err != nil {
		s.internal(w, r, err)
		return
	}
	if user == nil {
		fail(w, http.StatusNotFound, "User not found")
		return
	}
	aiq, err := s.aiQuota(r.Context(), user)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "user": user, "quota": publish.QuotaFor(user), "aiQuota": aiq})
}
