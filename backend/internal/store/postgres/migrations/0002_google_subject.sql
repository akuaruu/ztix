ALTER TABLE users ADD COLUMN google_subject text NOT NULL DEFAULT '';
CREATE UNIQUE INDEX users_google_subject_uq ON users (google_subject) WHERE google_subject <> '';
