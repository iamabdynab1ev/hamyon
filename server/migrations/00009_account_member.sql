-- +goose Up
-- +goose StatementBegin

-- Работника заводит руководитель, а не работник сам.
--
-- Раньше человек приходил по коду и регистрировался: придумывал логин, пароль и
-- вписывал своё имя. Для администратора кафе это лишний обряд — он и так стоит
-- рядом с руководителем, который его нанял. Теперь руководитель, открывая дело,
-- сразу пишет, кто в нём работает, а человеку остаётся ввести код.
ALTER TABLE accounts ADD COLUMN member_name TEXT NOT NULL DEFAULT '';

-- Когда по коду вошли. Код работает один раз: он ходит по рукам — его
-- диктуют, пересылают, фотографируют, — и вечный код был бы вечным паролем от
-- кабинета. После первого входа код гаснет, а понадобится новый — руководитель
-- выдаст, эта кнопка уже есть.
ALTER TABLE accounts ADD COLUMN code_used_at TIMESTAMPTZ;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE accounts DROP COLUMN code_used_at;
ALTER TABLE accounts DROP COLUMN member_name;
-- +goose StatementEnd
