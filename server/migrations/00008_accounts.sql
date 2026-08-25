-- +goose Up
-- +goose StatementBegin

-- Счёт бизнеса. Руководитель открывает его на каждое своё дело, и у счёта
-- появляется собственный код приглашения: работник вводит его при регистрации
-- и сразу оказывается закреплён за этим счётом. Дальше всё, что он заводит,
-- ложится сюда само — выбирать ему нечего, и ошибиться негде.
--
-- Внутри своего счёта работник заводит подсчета сам (касса, карта, поставщик);
-- те живут только в приложении и в общий счёт складываются там же. Сюда
-- попадает лишь главный счёт — тот, у которого есть код.
--
-- id приходит из приложения: это walletPk счёта в его базе. Своего
-- идентификатора сервер не выдумывает, иначе стороны говорили бы об одном
-- счёте разными именами и связать их было бы нечем.
--
-- Ключ составной, из семьи и id. Отдельно id не годится: у счёта, заведённого
-- по умолчанию при первом запуске, walletPk равен "0" у всех и сразу, и
-- глобально уникальным он быть не может.
CREATE TABLE accounts (
    family_id  UUID        NOT NULL REFERENCES families (id) ON DELETE CASCADE,
    id         TEXT        NOT NULL,
    name       TEXT        NOT NULL,
    join_code  TEXT        NOT NULL UNIQUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),

    PRIMARY KEY (family_id, id)
);

-- К какому счёту прикреплён работник. Пусто у руководителя и у того, кого
-- позвали общим кодом семьи: они видят всё, а не один бизнес.
ALTER TABLE users ADD COLUMN account_id TEXT;

-- Закрыли дело — человек остаётся в семье, но без счёта: выгонять работника
-- из-за закрытого бизнеса нельзя, руководитель даст ему другой.
--
-- Колонка указана явно. Без списка Postgres обнулил бы обе колонки ключа,
-- включая family_id, а она обязательная — и удаление счёта падало бы вместо
-- того, чтобы просто снять привязку.
ALTER TABLE users ADD CONSTRAINT users_account_fk
    FOREIGN KEY (family_id, account_id) REFERENCES accounts (family_id, id)
    ON DELETE SET NULL (account_id);

-- Работников одного счёта руководитель смотрит списком, когда решает, кому
-- открыть доступ.
CREATE INDEX users_account_idx ON users (family_id, account_id)
    WHERE account_id IS NOT NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS users_account_idx;
ALTER TABLE users DROP CONSTRAINT IF EXISTS users_account_fk;
ALTER TABLE users DROP COLUMN IF EXISTS account_id;
DROP TABLE IF EXISTS accounts;
-- +goose StatementEnd
