# Как поднять у себя

Настройки лежат в `.env` — он в git не попадает. Если его нет, скопируй
`.env.example` и заполни: пароль базы и `JWT_SECRET` длиной не меньше 32
символов.

Самый короткий путь — `../scripts/start.sh` из корня проекта: он поднимает базу,
собирает и запускает сервер, собирает приложение и открывает его в браузере.
Пересборку он делает сам, когда код или адрес сервера изменились.

## Если есть docker compose

```bash
docker compose up -d db server
docker compose --profile tools up -d pgadmin   # только когда нужно посмотреть базу
```

## Резервные копии

Данные лежат в двух местах, и копия только одного из них бесполезна: база — это
записи, люди и коды приглашения, а `server/files` — вложения к операциям и файлы
обмена. Снимок базы без файлов оставит записи со ссылками на исчезнувшие
фотографии.

```bash
./scripts/backup.sh                       # снять копию в backups/
./scripts/restore.sh backups/hamyon-*.tar.gz   # восстановить из копии
```

Копия проверяется сразу после снятия: поднимается во временную базу и сверяется
по числу записей. Не поднялась — снятие падает с ошибкой. Копия, из которой ни
разу не поднимались, копией не является, и узнавать об этом в день поломки
поздно.

Хранятся последние 14, старые убираются сами. В git копии не попадают — это
записи людей.

Восстановление разрушительно: нынешние записи заменяются теми, что в копии.
Скрипт гасит сервер, просит набрать слово целиком и уносит прежние файлы
целиком, а не кладёт поверх.

**Снимать по расписанию.** Раз в сутки ночью:

```
0 3 * * *  cd /путь/к/проекту && ./scripts/backup.sh >> /var/log/hamyon-backup.log 2>&1
```

И держать копии не только на этой машине: диск, на котором лежит и база, и её
копия, умирает вместе с обеими.

### Где лежат файлы

Записи всегда в базе, она общая для всех способов запуска. А вот вложения и
файлы обмена — нет:

| Как запущен сервер | Где его файлы |
| --- | --- |
| `docker compose` | том Docker `server_sync-files` |
| `scripts/start.sh` | каталог `server/files` |

Это два разных хранилища, и так сделано не случайно: в контейнере сервер
работает под отдельным пользователем и в каталог хоста писать не может.
Практический вывод — выбери один способ и держись его. Иначе после
переключения записи останутся на месте, а вложения из прежнего запуска не
найдутся.

## Если compose не установлен

Так поднято сейчас. Всё живёт в своей сети `hamyon`, поэтому контейнеры находят
друг друга по имени, а не по адресу, который меняется при пересоздании.

```bash
set -a && . ./.env && set +a

docker network create hamyon
docker volume create hamyon-db-data

# База. Том обязателен: без него данные исчезают вместе с контейнером.
docker run -d --name hamyon-db --network hamyon \
  -e POSTGRES_DB="$POSTGRES_DB" \
  -e POSTGRES_USER="$POSTGRES_USER" \
  -e POSTGRES_PASSWORD="$POSTGRES_PASSWORD" \
  -v hamyon-db-data:/var/lib/postgresql/data \
  -p 55433:5432 --restart unless-stopped \
  postgres:16-alpine

# Просмотр базы через браузер, на http://localhost:5050
docker run -d --name hamyon-pgadmin --network hamyon \
  -e PGADMIN_DEFAULT_EMAIL="$PGADMIN_EMAIL" \
  -e PGADMIN_DEFAULT_PASSWORD="$PGADMIN_PASSWORD" \
  -e PGADMIN_CONFIG_MASTER_PASSWORD_REQUIRED=False \
  -p "${PGADMIN_PORT}:80" --restart unless-stopped \
  dpage/pgadmin4:8

# Сам сервер. Миграции применяются при запуске сами.
go build -o /tmp/hamyon-server ./cmd/server
DATABASE_URL="postgres://${POSTGRES_USER}:${POSTGRES_PASSWORD}@127.0.0.1:55433/${POSTGRES_DB}?sslmode=disable" \
JWT_SECRET="$JWT_SECRET" HTTP_ADDR=":${HTTP_PORT}" STORAGE_DIR=/tmp/hamyon-files \
PUBLIC_URL="$PUBLIC_URL" CORS_ORIGINS="$CORS_ORIGINS" GOOGLE_CLIENT_IDS="$GOOGLE_CLIENT_IDS" \
  /tmp/hamyon-server
```

## Подключить базу в pgAdmin

Servers → Register → Server

| Поле | Значение |
| --- | --- |
| Host | `hamyon-db` |
| Port | `5432` |
| Database | `hamyon` |
| Username | `hamyon` |
| Password | из `.env` |

Имя `hamyon-db` работает потому, что pgAdmin и база в одной сети. Адрес вида
`172.17.0.x` подставлять не надо: он меняется при пересоздании контейнера.

## Приложение

```bash
cd ../budget
flutter build web --no-tree-shake-icons --dart-define=SERVER_URL=http://127.0.0.1:8090
```

Адрес сервера вшивается при сборке, чтобы человеку не приходилось вводить то,
чего он не знает.
