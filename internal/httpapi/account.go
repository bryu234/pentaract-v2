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
	"github.com/jackc/pgx/v5"
)

type contextKey string

const sessionKey contextKey = "session"

type session struct {
	ID      uuid.UUID
	UserID  uuid.UUID
	CSRF    string
	Expires time.Time
}

func (s *Server) setupStatus(w http.ResponseWriter, r *http.Request) {
	var exists bool
	if err := s.DB.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM users WHERE setup_completed)`).Scan(&exists); err != nil {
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
	ctx := r.Context()
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		problem(w, 500, "database error")
		return
	}
	defer tx.Rollback(ctx)
	var userID uuid.UUID
	var sealed []byte
	err = tx.QueryRow(ctx, `SELECT id,totp_secret_enc FROM users WHERE NOT setup_completed AND NOT EXISTS(SELECT 1 FROM users WHERE setup_completed) LIMIT 1 FOR UPDATE`).Scan(&userID, &sealed)
	if err != nil {
		problem(w, 409, "no pending setup")
		return
	}
	secret, err := cryptostore.OpenSecret(s.MasterKey, sealed)
	if err != nil || !auth.ValidateTOTP(in.Code, string(secret)) {
		problem(w, 401, "invalid TOTP code")
		return
	}
	codes, err := activateTOTP(ctx, tx, userID, sealed)
	if err != nil {
		problem(w, 500, "cannot complete setup")
		return
	}
	csrf, cookie, err := s.createSession(ctx, tx, userID)
	if err != nil || tx.Commit(ctx) != nil {
		problem(w, 500, "cannot complete setup")
		return
	}
	http.SetCookie(w, cookie)
	writeJSON(w, 200, map[string]any{"csrf_token": csrf, "recovery_codes": codes})
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	s.loginStep(w, r, false)
}

func (s *Server) verifyPassword(w http.ResponseWriter, r *http.Request) {
	s.loginStep(w, r, true)
}

func (s *Server) loginStep(w http.ResponseWriter, r *http.Request, passwordStep bool) {
	var in struct{ Email, Password, Code string }
	if !decodeJSON(w, r, &in) {
		return
	}
	key := accountKey(in.Email)
	if blocked, wait := s.LoginGuard.accountBlocked(key); blocked {
		rateDenied(w, wait)
		return
	}
	ctx := r.Context()
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		problem(w, 500, "database error")
		return
	}
	defer tx.Rollback(ctx)
	var userID uuid.UUID
	var passwordHash string
	var sealed []byte
	var enabled bool
	err = tx.QueryRow(ctx, `SELECT id,password_hash,totp_secret_enc,totp_enabled FROM users WHERE email=$1 AND setup_completed FOR UPDATE`, strings.ToLower(strings.TrimSpace(in.Email))).Scan(&userID, &passwordHash, &sealed, &enabled)
	if err != nil && err != pgx.ErrNoRows {
		problem(w, 500, "database error")
		return
	}
	if err == pgx.ErrNoRows || !auth.VerifyPassword(passwordHash, in.Password) {
		s.LoginGuard.failure(key)
		if !passwordStep {
			_ = tx.Rollback(ctx)
			time.Sleep(300 * time.Millisecond)
		}
		problem(w, 401, "invalid credentials")
		return
	}
	if enabled && passwordStep {
		writeJSON(w, 200, map[string]bool{"otp_required": true})
		return
	}
	if !enabled && !passwordStep {
		problem(w, 409, "authentication mode changed")
		return
	}
	if enabled {
		valid, err := s.verifySecondFactor(ctx, tx, userID, sealed, in.Code)
		if err != nil {
			problem(w, 500, "cannot verify second factor")
			return
		}
		if !valid {
			s.LoginGuard.failure(key)
			problem(w, 401, "invalid second factor")
			return
		}
	}
	csrf, cookie, err := s.createSession(ctx, tx, userID)
	if err != nil || tx.Commit(ctx) != nil {
		problem(w, 500, "cannot create session")
		return
	}
	s.LoginGuard.reset(key)
	http.SetCookie(w, cookie)
	writeJSON(w, 200, map[string]any{"csrf_token": csrf, "otp_required": false})
}

func (s *Server) createSession(ctx context.Context, tx pgx.Tx, userID uuid.UUID) (string, *http.Cookie, error) {
	raw, hash, err := auth.RandomToken(32)
	if err != nil {
		return "", nil, err
	}
	csrf, _, err := auth.RandomToken(24)
	if err != nil {
		return "", nil, err
	}
	expires := auth.SessionExpiry()
	_, err = tx.Exec(ctx, `INSERT INTO sessions(id,user_id,token_hash,csrf_token,expires_at) VALUES($1,$2,$3,$4,$5)`, uuid.New(), userID, hash, csrf, expires)
	if err != nil {
		return "", nil, err
	}
	return csrf, &http.Cookie{Name: "pv2_session", Value: raw, Path: "/", HttpOnly: true, Secure: s.Config.CookieSecure, SameSite: http.SameSiteStrictMode, Expires: expires, MaxAge: int(time.Until(expires).Seconds())}, nil
}

func (s *Server) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie("pv2_session")
		if err != nil {
			problem(w, 401, "authentication required")
			return
		}
		var sess session
		err = s.DB.QueryRow(r.Context(), `SELECT id,user_id,csrf_token,LEAST(expires_at,created_at+interval '24 hours') FROM sessions WHERE token_hash=$1 AND expires_at>now() AND created_at+interval '24 hours'>now()`, auth.TokenHash(cookie.Value)).Scan(&sess.ID, &sess.UserID, &sess.CSRF, &sess.Expires)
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

type rowQuerier interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func (s *Server) verifySecondFactor(ctx context.Context, db rowQuerier, userID uuid.UUID, sealed []byte, code string) (bool, error) {
	secret, err := cryptostore.OpenSecret(s.MasterKey, sealed)
	if err == nil && auth.ValidateTOTP(code, string(secret)) {
		return true, nil
	}
	return consumeRecoveryCode(ctx, db, userID, code)
}

func consumeRecoveryCode(ctx context.Context, db rowQuerier, userID uuid.UUID, code string) (bool, error) {
	hash := sha256.Sum256([]byte(strings.ToUpper(strings.TrimSpace(code))))
	var consumed bool
	err := db.QueryRow(ctx, `UPDATE recovery_codes SET used_at=now() WHERE user_id=$1 AND code_hash=$2 AND used_at IS NULL RETURNING true`, userID, hash[:]).Scan(&consumed)
	if err == pgx.ErrNoRows {
		return false, nil
	}
	return consumed, err
}
