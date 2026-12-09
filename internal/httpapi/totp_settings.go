package httpapi

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/draw"
	"image/png"
	"net/http"

	"github.com/bryu234/pentaract-v2/internal/auth"
	"github.com/bryu234/pentaract-v2/internal/cryptostore"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pquerna/otp"
)

func (s *Server) totpStatus(w http.ResponseWriter, r *http.Request) {
	sess := r.Context().Value(sessionKey).(session)
	var enabled bool
	if err := s.DB.QueryRow(r.Context(), `SELECT totp_enabled FROM users WHERE id=$1`, sess.UserID).Scan(&enabled); err != nil {
		problem(w, 500, "database error")
		return
	}
	writeJSON(w, 200, map[string]bool{"enabled": enabled})
}

type totpAccount struct {
	session
	email, passwordHash string
	secret              []byte
	enabled             bool
}

func (s *Server) withTOTPAccount(w http.ResponseWriter, r *http.Request, enabled bool, action func(pgx.Tx, totpAccount)) {
	ctx := r.Context()
	account := totpAccount{session: ctx.Value(sessionKey).(session)}
	key := "totp:" + account.UserID.String()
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
	if account.enabled != enabled {
		problem(w, 409, "2FA status changed")
		return
	}
	action(tx, account)
}

func (s *Server) startTOTPEnrollment(w http.ResponseWriter, r *http.Request) {
	var in struct{ Password string }
	if !decodeJSON(w, r, &in) {
		return
	}
	ctx := r.Context()
	s.withTOTPAccount(w, r, false, func(tx pgx.Tx, account totpAccount) {
		if !s.checkTOTPPassword(w, account, in.Password) {
			return
		}
		secret, uri, err := auth.GenerateTOTP(account.email, "Pentaract V2")
		if err != nil {
			problem(w, 500, "cannot generate TOTP")
			return
		}
		qr, err := totpQRCode(uri)
		if err != nil {
			problem(w, 500, "cannot generate TOTP QR code")
			return
		}
		sealed, err := cryptostore.SealSecret(s.MasterKey, []byte(secret))
		if err != nil {
			problem(w, 500, "cannot protect TOTP secret")
			return
		}
		id := uuid.New()
		_, err = tx.Exec(ctx, `INSERT INTO totp_enrollments(user_id,session_id,id,secret_enc,expires_at)
			VALUES($1,$2,$3,$4,clock_timestamp()+interval '10 minutes')
			ON CONFLICT (user_id) DO UPDATE SET session_id=excluded.session_id,id=excluded.id,
			secret_enc=excluded.secret_enc,expires_at=excluded.expires_at`, account.UserID, account.ID, id, sealed)
		if err != nil || tx.Commit(ctx) != nil {
			problem(w, 500, "cannot start TOTP enrollment")
			return
		}
		writeJSON(w, 201, map[string]any{"enrollment_id": id, "manual_secret": secret, "otpauth_uri": uri, "qr_code_data_url": qr})
	})
}

func (s *Server) enableTOTP(w http.ResponseWriter, r *http.Request) {
	var in struct {
		EnrollmentID uuid.UUID `json:"enrollment_id"`
		Code         string
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	ctx := r.Context()
	s.withTOTPAccount(w, r, false, func(tx pgx.Tx, account totpAccount) {
		var sealed []byte
		err := tx.QueryRow(ctx, `SELECT secret_enc FROM totp_enrollments WHERE user_id=$1 AND session_id=$2 AND id=$3 AND expires_at>clock_timestamp()`, account.UserID, account.ID, in.EnrollmentID).Scan(&sealed)
		if err == pgx.ErrNoRows {
			problem(w, 409, "TOTP enrollment expired")
			return
		}
		if err != nil {
			problem(w, 500, "cannot read TOTP enrollment")
			return
		}
		secret, err := cryptostore.OpenSecret(s.MasterKey, sealed)
		if err != nil {
			problem(w, 500, "cannot read TOTP secret")
			return
		}
		if !auth.ValidateTOTP(in.Code, string(secret)) {
			s.LoginGuard.failure("totp:" + account.UserID.String())
			problem(w, 422, "invalid second factor")
			return
		}
		codes, err := activateTOTP(ctx, tx, account.UserID, sealed)
		if err != nil || finishTOTPChange(ctx, tx, account.session) != nil {
			problem(w, 500, "cannot enable TOTP")
			return
		}
		s.LoginGuard.reset("totp:" + account.UserID.String())
		writeJSON(w, 200, map[string][]string{"recovery_codes": codes})
	})
}

func totpQRCode(uri string) (string, error) {
	key, err := otp.NewKeyFromURL(uri)
	if err != nil {
		return "", err
	}
	code, err := key.Image(240, 240)
	if err != nil {
		return "", err
	}
	const margin = 32
	bounds := code.Bounds()
	canvas := image.NewGray(image.Rect(0, 0, bounds.Dx()+2*margin, bounds.Dy()+2*margin))
	draw.Draw(canvas, canvas.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(canvas, bounds.Sub(bounds.Min).Add(image.Pt(margin, margin)), code, bounds.Min, draw.Src)
	var pngData bytes.Buffer
	if err := png.Encode(&pngData, canvas); err != nil {
		return "", err
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngData.Bytes()), nil
}

func (s *Server) verifyDisableTOTPPassword(w http.ResponseWriter, r *http.Request) {
	var in struct{ Password string }
	if !decodeJSON(w, r, &in) {
		return
	}
	s.withTOTPAccount(w, r, true, func(_ pgx.Tx, account totpAccount) {
		if !s.checkTOTPPassword(w, account, in.Password) {
			return
		}
		w.WriteHeader(204)
	})
}

func (s *Server) checkTOTPPassword(w http.ResponseWriter, account totpAccount, password string) bool {
	if auth.VerifyPassword(account.passwordHash, password) {
		return true
	}
	s.LoginGuard.failure("totp:" + account.UserID.String())
	problem(w, 422, "invalid password")
	return false
}

func (s *Server) disableTOTP(w http.ResponseWriter, r *http.Request) {
	var in struct{ Password, Code string }
	if !decodeJSON(w, r, &in) {
		return
	}
	ctx := r.Context()
	s.withTOTPAccount(w, r, true, func(tx pgx.Tx, account totpAccount) {
		key := "totp:" + account.UserID.String()
		if !s.checkTOTPPassword(w, account, in.Password) {
			return
		}
		valid, err := s.verifySecondFactor(ctx, tx, account.UserID, account.secret, in.Code)
		if err != nil {
			problem(w, 500, "cannot verify second factor")
			return
		}
		if !valid {
			s.LoginGuard.failure(key)
			problem(w, 422, "invalid second factor")
			return
		}
		_, err = tx.Exec(ctx, `UPDATE users SET totp_enabled=false,totp_secret_enc=''::bytea WHERE id=$1`, account.UserID)
		if err == nil {
			_, err = tx.Exec(ctx, `DELETE FROM recovery_codes WHERE user_id=$1`, account.UserID)
		}
		if err != nil || finishTOTPChange(ctx, tx, account.session) != nil {
			problem(w, 500, "cannot disable TOTP")
			return
		}
		s.LoginGuard.reset(key)
		w.WriteHeader(204)
	})
}

func activateTOTP(ctx context.Context, tx pgx.Tx, userID uuid.UUID, sealed []byte) ([]string, error) {
	codes, hashes, err := auth.GenerateRecoveryCodes(10)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE users SET setup_completed=true,totp_enabled=true,totp_secret_enc=$2 WHERE id=$1`, userID, sealed); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM recovery_codes WHERE user_id=$1`, userID); err != nil {
		return nil, err
	}
	for _, hash := range hashes {
		if _, err := tx.Exec(ctx, `INSERT INTO recovery_codes(id,user_id,code_hash) VALUES($1,$2,$3)`, uuid.New(), userID, hash); err != nil {
			return nil, err
		}
	}
	return codes, nil
}

func finishTOTPChange(ctx context.Context, tx pgx.Tx, sess session) error {
	if _, err := tx.Exec(ctx, `DELETE FROM totp_enrollments WHERE user_id=$1`, sess.UserID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE user_id=$1 AND id<>$2`, sess.UserID, sess.ID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
