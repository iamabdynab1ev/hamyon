-- +goose Up
-- +goose StatementBegin

-- Обсуждение конкретной операции. Главный спрашивает прямо в записи — «что это
-- за расход?» — а тот, кто её завёл, отвечает там же.
--
-- transaction_pk — ключ операции в базе приложения. Внешним ключом его не
-- сделать: сами операции живут в SQLite на устройствах, сервер их не хранит и
-- внутрь файлов синхронизации не заглядывает.
CREATE TABLE transaction_comments (
    id             UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    family_id      UUID        NOT NULL REFERENCES families (id) ON DELETE CASCADE,
    transaction_pk TEXT        NOT NULL,
    author_id      UUID        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    body           TEXT        NOT NULL,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Список обсуждения одной операции и подсчёт непрочитанного идут по этим полям.
CREATE INDEX transaction_comments_lookup_idx
    ON transaction_comments (family_id, transaction_pk, created_at);

-- Кто какое сообщение уже видел. Непрочитанное — это сообщения своей семьи,
-- написанные не мной, для которых здесь нет строки.
CREATE TABLE comment_reads (
    user_id    UUID        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    comment_id UUID        NOT NULL REFERENCES transaction_comments (id) ON DELETE CASCADE,
    read_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, comment_id)
);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS comment_reads;
DROP TABLE IF EXISTS transaction_comments;
-- +goose StatementEnd
