package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/bryu234/pentaract-v2/internal/auth"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	ctx := r.Context()
	s.withSettingsAccount(w, r, func(tx pgx.Tx, account settingsAccount) {
		if !s.checkSettingsPassword(w, account, in.CurrentPassword) {
			return
		}
		hash, err := auth.HashPassword(in.NewPassword)
		if errors.Is(err, auth.ErrPasswordTooShort) {
			problem(w, 422, err.Error())
			return
		}
		if err != nil {
			problem(w, 500, "cannot protect password")
			return
		}
		if _, err := tx.Exec(ctx, `UPDATE users SET password_hash=$2 WHERE id=$1`, account.UserID, hash); err != nil {
			problem(w, 500, "cannot change password")
			return
		}
		if err := finishAccountChange(ctx, tx, account.session); err != nil {
			problem(w, 500, "cannot change password")
			return
		}
		s.LoginGuard.reset(account.attemptKey())
		w.WriteHeader(204)
	})
}

type settingsAccount struct {
	session
	email, passwordHash string
	secret              []byte
	enabled             bool
}

func (s *Server) withSettingsAccount(w http.ResponseWriter, r *http.Request, action func(pgx.Tx, settingsAccount)) {
	ctx := r.Context()
	account := settingsAccount{session: ctx.Value(sessionKey).(session)}
	key := account.attemptKey()
	if blocked, wait := s.LoginGuard.accountBlocked(key); blocked {
		rateDenied(w, wait)
		return
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		problem(w, 500, "database error")
		return
	}
	defer tx.Rollback(ctx)
	err = tx.QueryRow(ctx, `SELECT email,password_hash,totp_secret_enc,totp_enabled FROM users WHERE id=$1 AND setup_completed FOR UPDATE`, account.UserID).Scan(&account.email, &account.passwordHash, &account.secret, &account.enabled)
	if err != nil {
		problem(w, 500, "cannot read account")
		return
	}
	var sessionID uuid.UUID
	err = tx.QueryRow(ctx, `SELECT id FROM sessions WHERE id=$1 AND user_id=$2 AND expires_at>clock_timestamp() AND created_at+interval '24 hours'>clock_timestamp() FOR UPDATE`, account.ID, account.UserID).Scan(&sessionID)
	if err == pgx.ErrNoRows {
		problem(w, 401, "session expired")
		return
	}
	if err != nil {
		problem(w, 500, "database error")
		return
	}
	action(tx, account)
}

func (account settingsAccount) attemptKey() string {
	return "account-settings:" + account.UserID.String()
}

func (s *Server) checkSettingsPassword(w http.ResponseWriter, account settingsAccount, password string) bool {
	if auth.VerifyPassword(account.passwordHash, password) {
		return true
	}
	s.LoginGuard.failure(account.attemptKey())
	problem(w, 422, "invalid password")
	return false
}

func finishAccountChange(ctx context.Context, tx pgx.Tx, sess session) error {
	if _, err := tx.Exec(ctx, `DELETE FROM totp_enrollments WHERE user_id=$1`, sess.UserID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE user_id=$1 AND id<>$2`, sess.UserID, sess.ID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
