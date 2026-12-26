-- Google's own ID for the account someone signs in with. Unlike an email
-- address it never changes and is never given to someone else.
ALTER TABLE users ADD COLUMN google_id VARCHAR(255) CONSTRAINT users_google_id_key UNIQUE;
