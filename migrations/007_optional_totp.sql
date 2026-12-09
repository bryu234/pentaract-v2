ALTER TABLE users ADD COLUMN setup_completed boolean NOT NULL DEFAULT false;
UPDATE users SET setup_completed = true WHERE totp_enabled;

CREATE TABLE totp_enrollments (
    user_id uuid PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    session_id uuid NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    id uuid NOT NULL,
    secret_enc bytea NOT NULL,
    expires_at timestamptz NOT NULL
);
