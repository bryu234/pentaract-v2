package httpapi

import (
	"context"
	"crypto/sha256"
	"net/http"
	"strings"
	"time"

	"github.com/bryu234/pentaract-v2/internal/auth"
	"github.com/bryu234/pentaract-v2/internal/cryptostore"
	"github.com/google/uuid"
)

type contextKey string

const sessionKey contextKey = "session"

type session struct {
	UserID  uuid.UUID
	CSRF    string
	Expires time.Time
}

func (s *Server) setupStatus(w http.ResponseWriter, r *http.Request) {
	var exists bool
	if err := s.DB.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM users WHERE totp_enabled)`).Scan(&exists); err != nil {
		problem(w, 500, "database error")
		return
	}
	writeJSON(w, 200, map[string]bool{"configured": exists})
}

func (s *Server) setup(w http.ResponseWriter, r *http.Request) {
	var in struct{ Email, Password string }
	if !decodeJSON(w, r, &in) {
		return
	}
	var count int
	if err := s.DB.QueryRow(r.Context(), `SELECT COUNT(*) FROM users`).Scan(&count); err != nil || count > 0 {
		problem(w, 409, "owner setup is already initialized")
		return
	}
	hash, err := auth.HashPassword(in.Password)
	if err != nil {
		problem(w, 400, err.Error())
		return
	}
	secret, uri, err := auth.GenerateTOTP(strings.ToLower(strings.TrimSpace(in.Email)), "Pentaract V2")
	if err != nil {
		problem(w, 500, "cannot generate TOTP")
		return
	}
	sealed, err := cryptostore.SealSecret(s.MasterKey, []byte(secret))
	if err != nil {
		problem(w, 500, "cannot protect TOTP secret")
		return
	}
	_, err = s.DB.Exec(r.Context(), `INSERT INTO users(id,email,password_hash,totp_secret_enc) VALUES($1,$2,$3,$4)`, uuid.New(), strings.ToLower(strings.TrimSpace(in.Email)), hash, sealed)
	if err != nil {
		problem(w, 409, "owner already exists")
		return
	}
	writeJSON(w, 201, map[string]string{"otpauth_uri": uri, "manual_secret": secret})
}

func (s *Server) verifySetup(w http.ResponseWriter, r *http.Request) {
	var in struct{ Code string }
	if !decodeJSON(w, r, &in) {
		return
	}
	var userID uuid.UUID
	var sealed []byte
	if err := s.DB.QueryRow(r.Context(), `SELECT id,totp_secret_enc FROM users WHERE NOT totp_enabled LIMIT 1`).Scan(&userID, &sealed); err != nil {
		problem(w, 409, "no pending setup")
		return
	}
	secret, err := cryptostore.OpenSecret(s.MasterKey, sealed)
	if err != nil || !auth.ValidateTOTP(in.Code, string(secret)) {
		problem(w, 401, "invalid TOTP code")
		return
	}
	codes, hashes, err := auth.GenerateRecoveryCodes(10)
	if err != nil {
		problem(w, 500, "cannot generate recovery codes")
		return
	}
	tx, err := s.DB.Begin(r.Context())
	if err != nil {
		problem(w, 500, "database error")
		return
	}
	defer tx.Rollback(r.Context())
	if _, err = tx.Exec(r.Context(), `UPDATE users SET totp_enabled=true WHERE id=$1`, userID); err == nil {
		for _, hash := range hashes {
			_, err = tx.Exec(r.Context(), `INSERT INTO recovery_codes(id,user_id,code_hash) VALUES($1,$2,$3)`, uuid.New(), userID, hash)
			if err != nil {
				break
			}
		}
	}
	if err != nil || tx.Commit(r.Context()) != nil {
		problem(w, 500, "cannot complete setup")
		return
	}
	csrf, err := s.createSession(w, r, userID)
	if err != nil {
		problem(w, 500, "cannot create session")
		return
	}
	writeJSON(w, 200, map[string]any{"csrf_token": csrf, "recovery_codes": codes})
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var in struct{ Email, Password, Code string }
	if !decodeJSON(w, r, &in) {
		return
	}
	key := accountKey(in.Email)
	if blocked, wait := s.LoginGuard.accountBlocked(key); blocked {
		rateDenied(w, wait)
		return
	}
	var userID uuid.UUID
	var passwordHash string
	var sealed []byte
	var enabled bool
	err := s.DB.QueryRow(r.Context(), `SELECT id,password_hash,totp_secret_enc,totp_enabled FROM users WHERE email=$1`, strings.ToLower(strings.TrimSpace(in.Email))).Scan(&userID, &passwordHash, &sealed, &enabled)
	if err != nil || !enabled || !auth.VerifyPassword(passwordHash, in.Password) {
		s.LoginGuard.failure(key)
		time.Sleep(300 * time.Millisecond)
		problem(w, 401, "invalid credentials")
		return
	}
	secret, err := cryptostore.OpenSecret(s.MasterKey, sealed)
	valid := err == nil && auth.ValidateTOTP(in.Code, string(secret))
	if !valid {
		valid = s.consumeRecoveryCode(r.Context(), userID, in.Code)
	}
	if !valid {
		s.LoginGuard.failure(key)
		problem(w, 401, "invalid second factor")
		return
	}
	s.LoginGuard.reset(key)
	csrf, err := s.createSession(w, r, userID)
	if err != nil {
		problem(w, 500, "cannot create session")
		return
	}
	writeJSON(w, 200, map[string]string{"csrf_token": csrf})
}

func (s *Server) createSession(w http.ResponseWriter, r *http.Request, userID uuid.UUID) (string, error) {
	raw, hash, err := auth.RandomToken(32)
	if err != nil {
		return "", err
	}
	csrf, _, err := auth.RandomToken(24)
	if err != nil {
		return "", err
	}
	expires := auth.SessionExpiry()
	_, err = s.DB.Exec(r.Context(), `INSERT INTO sessions(id,user_id,token_hash,csrf_token,expires_at) VALUES($1,$2,$3,$4,$5)`, uuid.New(), userID, hash, csrf, expires)
	if err != nil {
		return "", err
	}
	http.SetCookie(w, &http.Cookie{Name: "pv2_session", Value: raw, Path: "/", HttpOnly: true, Secure: s.Config.CookieSecure, SameSite: http.SameSiteStrictMode, Expires: expires, MaxAge: int(time.Until(expires).Seconds())})
	return csrf, nil
}

func (s *Server) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie("pv2_session")
		if err != nil {
			problem(w, 401, "authentication required")
			return
		}
		var sess session
		err = s.DB.QueryRow(r.Context(), `SELECT user_id,csrf_token,LEAST(expires_at,created_at+interval '24 hours') FROM sessions WHERE token_hash=$1 AND expires_at>now() AND created_at+interval '24 hours'>now()`, auth.TokenHash(cookie.Value)).Scan(&sess.UserID, &sess.CSRF, &sess.Expires)
		if err != nil {
			problem(w, 401, "session expired")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), sessionKey, sess)))
	})
}

func (s *Server) csrf(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			sess := r.Context().Value(sessionKey).(session)
			if r.Header.Get("X-CSRF-Token") != sess.CSRF {
				problem(w, 403, "invalid CSRF token")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) currentSession(w http.ResponseWriter, r *http.Request) {
	sess := r.Context().Value(sessionKey).(session)
	var email string
	_ = s.DB.QueryRow(r.Context(), `SELECT email FROM users WHERE id=$1`, sess.UserID).Scan(&email)
	writeJSON(w, 200, map[string]any{"email": email, "csrf_token": sess.CSRF, "expires_at": sess.Expires})
}
func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	cookie, _ := r.Cookie("pv2_session")
	if cookie != nil {
		_, _ = s.DB.Exec(r.Context(), `DELETE FROM sessions WHERE token_hash=$1`, auth.TokenHash(cookie.Value))
	}
	http.SetCookie(w, &http.Cookie{Name: "pv2_session", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	w.WriteHeader(204)
}

func (s *Server) consumeRecoveryCode(ctx context.Context, userID uuid.UUID, code string) bool {
	hash := sha256.Sum256([]byte(strings.ToUpper(code)))
	var consumed bool
	err := s.DB.QueryRow(ctx, `UPDATE recovery_codes SET used_at=now() WHERE user_id=$1 AND code_hash=$2 AND used_at IS NULL RETURNING true`, userID, hash[:]).Scan(&consumed)
	return err == nil && consumed
}
