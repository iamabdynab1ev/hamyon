-- +goose Up
-- +goose StatementBegin

-- Код восстановления. Клиенту забытый пароль задаёт главный, а главному —
-- некому: над ним никого нет. Почты у человека может не быть, отправлять
-- письма неоткуда, поэтому код выдаётся один раз при регистрации и человек
-- хранит его сам.
--
-- Храним хеш, а не сам код: утечка базы иначе означала бы, что чужие записи
-- можно забрать, зная только логин.
ALTER TABLE users ADD COLUMN recovery_code_hash TEXT;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE users DROP COLUMN IF EXISTS recovery_code_hash;
-- +goose StatementEnd
