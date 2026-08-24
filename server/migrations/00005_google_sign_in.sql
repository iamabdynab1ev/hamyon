-- +goose Up
-- +goose StatementBegin

-- Вход двумя способами: пароль или учётная запись Google. У одного человека
-- могут быть оба — заходит как удобнее, попадает в ту же запись.
--
-- google_sub — постоянный идентификатор человека у Google. Именно по нему
-- узнаём своего: почту человек может сменить, sub остаётся.
ALTER TABLE users ADD COLUMN google_sub TEXT UNIQUE;
ALTER TABLE users ADD COLUMN email      TEXT;

-- У того, кто завёлся через Google, пароля нет вовсе.
ALTER TABLE users ALTER COLUMN password_hash DROP NOT NULL;

-- Одна и та же почта не должна оказаться у двух человек: по ней связывается
-- прежняя запись с паролем и вход через Google.
CREATE UNIQUE INDEX users_email_idx ON users (lower(email)) WHERE email IS NOT NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS users_email_idx;
ALTER TABLE users DROP COLUMN IF EXISTS email;
ALTER TABLE users DROP COLUMN IF EXISTS google_sub;
-- +goose StatementEnd
