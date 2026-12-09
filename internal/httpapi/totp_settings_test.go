package httpapi

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/bryu234/pentaract-v2/internal/cryptostore"
	"github.com/bryu234/pentaract-v2/internal/database"
	"github.com/pquerna/otp/totp"
)

func TestTOTPSettingsLifecycle(t *testing.T) {
	dsn := os.Getenv("TOTP_SETTINGS_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("empty isolated database required")
	}
	ctx := context.Background()
	db, err := database.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	masterKey, err := cryptostore.RandomKey()
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{DB: db, MasterKey: masterKey, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), LoginGuard: newLoginGuard()}
	// Advance the IP rate-limit clock between independent steps of the lifecycle.
	now := time.Now()
	s.LoginGuard.now = func() time.Time { return now }
	handler := s.Handler()
	type response struct {
		QRCode     string   `json:"qr_code_data_url"`
		CSRF       string   `json:"csrf_token"`
		Secret     string   `json:"manual_secret"`
		Enrollment string   `json:"enrollment_id"`
		Recovery   []string `json:"recovery_codes"`
		OTP        bool     `json:"otp_required"`
		Configured bool     `json:"configured"`
		Enabled    bool     `json:"enabled"`
	}
	call := func(method, path string, input any, cookie *http.Cookie, csrf string, want int) (response, *http.Cookie) {
		t.Helper()
		now = now.Add(time.Minute)
		body, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(method, "/api/v1"+path, bytes.NewReader(body))
		if cookie != nil {
			r.AddCookie(cookie)
		}
		r.Header.Set("X-CSRF-Token", csrf)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: got %d, want %d", method, path, w.Code, want)
		}
		var result response
		if w.Code < 300 && w.Body.Len() > 0 {
			if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
		}
		cookies := w.Result().Cookies()
		if len(cookies) > 0 {
			return result, cookies[0]
		}
		return result, nil
	}
	codeFor := func(secret string) string {
		t.Helper()
		code, err := totp.GenerateCode(secret, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return code
	}
	const email, password = "totp-settings@example.test", "fixture-password-123"
	credentials := map[string]string{"email": email, "password": password}
	setup, _ := call("POST", "/setup", credentials, nil, "", 201)
	call("POST", "/auth/password", credentials, nil, "", 401)
	owner, current := call("POST", "/setup/verify", map[string]string{"code": codeFor(setup.Secret)}, nil, "", 200)
	if len(owner.Recovery) != 10 || current == nil {
		t.Fatal("setup should issue a session and recovery codes")
	}
	verified, cookie := call("POST", "/auth/password", credentials, nil, "", 200)
	if !verified.OTP || cookie != nil {
		t.Fatal("password step should require the second factor")
	}
	_, other := call("POST", "/auth/login", map[string]string{"email": email, "password": password, "code": codeFor(setup.Secret)}, nil, "", 200)
	verifyPasswordPath := "/settings/2fa/disable/password"
	call("POST", verifyPasswordPath, map[string]string{"password": password}, current, "", 403)
	call("POST", verifyPasswordPath, map[string]string{"password": "wrong"}, current, owner.CSRF, 422)
	call("POST", verifyPasswordPath, map[string]string{"password": password}, current, owner.CSRF, 204)
	statusAfterPassword, _ := call("GET", "/settings/2fa", nil, current, "", 200)
	if !statusAfterPassword.Enabled {
		t.Fatal("password check disabled 2FA")
	}
	call("GET", "/auth/session", nil, other, "", 200)
	disable := map[string]string{"password": password, "code": owner.Recovery[0]}
	call("POST", "/settings/2fa/disable", disable, current, "", 403)
	call("POST", "/settings/2fa/disable", map[string]string{"password": password, "code": "invalid"}, current, owner.CSRF, 422)
	call("POST", "/settings/2fa/disable", disable, current, owner.CSRF, 204)
	call("GET", "/auth/session", nil, other, "", 401)
	call("GET", "/auth/session", nil, current, "", 200)
	setupStatus, _ := call("GET", "/setup/status", nil, nil, "", 200)
	if !setupStatus.Configured {
		t.Fatal("disabling 2FA reopened initial setup")
	}
	call("POST", "/setup/verify", map[string]string{"code": codeFor(setup.Secret)}, nil, "", 409)
	status, _ := call("GET", "/settings/2fa", nil, current, "", 200)
	if status.Enabled {
		t.Fatal("2FA still enabled")
	}
	passwordSession, other := call("POST", "/auth/password", credentials, nil, "", 200)
	if passwordSession.OTP || passwordSession.CSRF == "" || other == nil {
		t.Fatal("password-only login should issue a session")
	}
	call("POST", "/settings/2fa/enrollment", map[string]string{"password": "wrong"}, current, owner.CSRF, 422)
	begin := map[string]string{"password": password}
	pending, _ := call("POST", "/settings/2fa/enrollment", begin, current, owner.CSRF, 201)
	payload, ok := strings.CutPrefix(pending.QRCode, "data:image/png;base64,")
	qrBytes, err := base64.StdEncoding.DecodeString(payload)
	if !ok || err != nil {
		t.Fatal("missing or invalid QR code data URL")
	}
	qr, err := png.Decode(bytes.NewReader(qrBytes))
	if err != nil || qr.Bounds().Dx() != 304 || qr.Bounds().Dy() != 304 {
		t.Fatal("invalid enrollment QR image")
	}
	confirmation := map[string]string{"enrollment_id": pending.Enrollment, "code": codeFor(pending.Secret)}
	call("POST", "/settings/2fa/enable", confirmation, other, passwordSession.CSRF, 409)
	if _, err := db.Exec(ctx, `UPDATE totp_enrollments SET expires_at=now()`); err != nil {
		t.Fatal(err)
	}
	call("POST", "/settings/2fa/enable", confirmation, current, owner.CSRF, 409)
	pending, _ = call("POST", "/settings/2fa/enrollment", begin, current, owner.CSRF, 201)
	confirmation["enrollment_id"] = pending.Enrollment
	confirmation["code"] = "invalid"
	call("POST", "/settings/2fa/enable", confirmation, current, owner.CSRF, 422)
	confirmation["code"] = codeFor(pending.Secret)
	enabled, _ := call("POST", "/settings/2fa/enable", confirmation, current, owner.CSRF, 200)
	if len(enabled.Recovery) != 10 {
		t.Fatal("enabling 2FA should issue new recovery codes")
	}
	call("POST", "/settings/2fa/enable", confirmation, current, owner.CSRF, 409)
	call("GET", "/auth/session", nil, other, "", 401)
	call("GET", "/auth/session", nil, current, "", 200)
	login := map[string]string{"email": email, "password": password, "code": owner.Recovery[1]}
	call("POST", "/auth/login", login, nil, "", 401)
	login["code"] = enabled.Recovery[0]
	_, other = call("POST", "/auth/login", login, nil, "", 200)
	call("POST", "/auth/login", login, nil, "", 401)

	const changePath = "/settings/password"
	const newPassword = "new-fixture-password-456"
	change := map[string]string{"current_password": password, "new_password": newPassword}
	call("POST", changePath, change, nil, "", 401)
	call("POST", changePath, change, current, "", 403)
	call("POST", changePath, map[string]string{"current_password": "wrong", "new_password": newPassword}, current, owner.CSRF, 422)
	call("POST", changePath, map[string]string{"current_password": password, "new_password": "short"}, current, owner.CSRF, 422)
	verified, cookie = call("POST", "/auth/password", credentials, nil, "", 200)
	if !verified.OTP || cookie != nil {
		t.Fatal("validation failures should leave the old login valid")
	}
	call("POST", changePath, change, current, owner.CSRF, 204)
	call("GET", "/auth/session", nil, other, "", 401)
	call("GET", "/auth/session", nil, current, "", 200)
	call("POST", "/auth/password", credentials, nil, "", 401)
	credentials["password"] = newPassword
	verified, cookie = call("POST", "/auth/password", credentials, nil, "", 200)
	if !verified.OTP || cookie != nil {
		t.Fatal("the new password should still require the second factor")
	}
	call("POST", "/auth/login", map[string]string{"email": email, "password": newPassword, "code": enabled.Recovery[1]}, nil, "", 200)
	call("POST", "/settings/2fa/disable", map[string]string{"password": newPassword, "code": codeFor(pending.Secret)}, current, owner.CSRF, 204)

	const passwordWithTOTPOff = "fixture-password-789"
	call("POST", changePath, map[string]string{"current_password": newPassword, "new_password": passwordWithTOTPOff}, current, owner.CSRF, 204)
	call("POST", "/auth/password", credentials, nil, "", 401)
	credentials["password"] = passwordWithTOTPOff
	result, cookie := call("POST", "/auth/password", credentials, nil, "", 200)
	if result.OTP || cookie == nil {
		t.Fatal("password-only login should work after changing the password")
	}
}
