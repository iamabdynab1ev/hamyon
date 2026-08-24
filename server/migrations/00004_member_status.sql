-- +goose Up
-- +goose StatementBegin

-- У участника стало три состояния вместо двух. Раньше был только признак
-- «включён», и им нельзя было отличить того, кто ещё ждёт согласия главного,
-- от того, кого главный отключил.
--
-- pending  — зарегистрировался по коду, ждёт, пока главный подтвердит;
-- active   — работает;
-- disabled — главный закрыл доступ.
CREATE TYPE member_status AS ENUM ('pending', 'active', 'disabled');

ALTER TABLE users ADD COLUMN status member_status NOT NULL DEFAULT 'active';

UPDATE users SET status = (CASE WHEN is_active THEN 'active' ELSE 'disabled' END)::member_status;

ALTER TABLE users DROP COLUMN is_active;

-- Главный открывает список ожидающих часто, пока кого-то зовёт.
CREATE INDEX users_pending_idx ON users (family_id) WHERE status = 'pending';

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE users ADD COLUMN is_active BOOLEAN NOT NULL DEFAULT TRUE;
UPDATE users SET is_active = (status = 'active');
DROP INDEX IF EXISTS users_pending_idx;
ALTER TABLE users DROP COLUMN status;
DROP TYPE IF EXISTS member_status;
-- +goose StatementEnd
