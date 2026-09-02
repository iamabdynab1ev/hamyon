#!/usr/bin/env bash
# Поднимает всё, что нужно для работы: базу, сервер и само приложение.
# Запускать откуда угодно:  ./scripts/start.sh
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$root"

if [ ! -f server/.env ]; then
  echo "Нет server/.env — скопируй server/.env.example и заполни пароли." >&2
  exit 1
fi
set -a; . server/.env; set +a

: "${HTTP_PORT:=8090}"
: "${PGADMIN_PORT:=5050}"
db_port=55433
web_port=8000
server_url="http://127.0.0.1:${HTTP_PORT}"

# Журнал держим в проекте, а не в /tmp: /tmp вычищается при перезагрузке, и
# разбираться с тем, что случилось ночью, оказывалось не по чему. Прежний
# сдвигаем в сторону при каждом запуске — иначе он растёт без предела и однажды
# заполнит диск молча.
log_dir="$root/server/logs"
log="$log_dir/server.log"
mkdir -p "$log_dir"
if [ -f "$log" ]; then
  mv "$log" "$log.$(date +%Y%m%d-%H%M%S)"
  # Держим пять последних: больше для разбора всё равно не открывают.
  ls -1t "$log".* 2>/dev/null | tail -n +6 | xargs -r rm -f
fi

# Набор проверок заводит по нескольку семей за прогон, а на рабочем сервере
# потолок — двадцать в час с адреса. У себя на машине это упирается в защиту
# после третьего прогона подряд, и тесты падают не по делу. Поднимаем.
: "${REGISTER_LIMIT_PER_HOUR:=1000}"
: "${SIGN_IN_LIMIT_PER_5MIN:=1000}"

# Флаттер стоит рядом с проектом, в PATH его обычно нет.
export PATH="$HOME/development/flutter-3.19.6/bin:/usr/local/go/bin:$PATH"

# Контейнер может существовать, но лежать — тогда его достаточно поднять.
ensure_container() {
  local name="$1"; shift
  case "$(docker inspect -f '{{.State.Status}}' "$name" 2>/dev/null || echo нет)" in
    running) echo "  $name уже работает" ;;
    нет)     docker run -d --name "$name" "$@" >/dev/null && echo "  $name создан" ;;
    *)       docker start "$name" >/dev/null && echo "  $name поднят" ;;
  esac
}

echo "База"
docker network create hamyon >/dev/null 2>&1 || true
docker volume create hamyon-db-data >/dev/null 2>&1 || true
ensure_container hamyon-db --network hamyon \
  -e POSTGRES_DB="$POSTGRES_DB" \
  -e POSTGRES_USER="$POSTGRES_USER" \
  -e POSTGRES_PASSWORD="$POSTGRES_PASSWORD" \
  -v hamyon-db-data:/var/lib/postgresql/data \
  -p "${db_port}:5432" --restart unless-stopped \
  postgres:16-alpine

# Сервер без готовой базы падает на первой же миграции.
printf "  жду базу"
for _ in $(seq 30); do
  if docker exec hamyon-db pg_isready -U "$POSTGRES_USER" -d "$POSTGRES_DB" >/dev/null 2>&1; then
    echo " — готова"; break
  fi
  printf "."; sleep 1
done

echo "Просмотр базы"
ensure_container hamyon-pgadmin --network hamyon \
  -e PGADMIN_DEFAULT_EMAIL="$PGADMIN_EMAIL" \
  -e PGADMIN_DEFAULT_PASSWORD="$PGADMIN_PASSWORD" \
  -e PGADMIN_CONFIG_MASTER_PASSWORD_REQUIRED=False \
  -p "${PGADMIN_PORT}:80" --restart unless-stopped \
  dpage/pgadmin4:8

echo "Сервер"
# Работающий сервер — это старый двоичный файл. Не пересобери мы его, правки в
# коде и новые миграции просто не применились бы, а скрипт сказал бы «уже
# работает», и искать причину пришлось бы долго.
binary=/tmp/hamyon-server
stale_server=$(find server -name '*.go' -newer "$binary" -print -quit 2>/dev/null || true)
if [ -z "$stale_server" ]; then
  stale_server=$(find server/migrations server/go.mod -newer "$binary" -print -quit 2>/dev/null || true)
fi

if [ -x "$binary" ] && [ -n "$stale_server" ]; then
  echo "  код изменился, пересобираю"
  (cd server && go build -o "$binary" ./cmd/server)
  pkill -f "^${binary}\$" 2>/dev/null && echo "  прежний остановлен"
  # Порт освобождается не мгновенно, а следом мы на него встаём.
  for _ in $(seq 10); do
    curl -sf -m 1 "$server_url/health" >/dev/null 2>&1 || break
    sleep 1
  done
fi

if curl -sf -m 2 "$server_url/health" >/dev/null 2>&1; then
  echo "  уже работает"
else
  (cd server && go build -o "$binary" ./cmd/server)
  DATABASE_URL="postgres://${POSTGRES_USER}:${POSTGRES_PASSWORD}@127.0.0.1:${db_port}/${POSTGRES_DB}?sslmode=disable" \
  JWT_SECRET="$JWT_SECRET" \
  HTTP_ADDR=":${HTTP_PORT}" \
  MIGRATIONS_DIR="$root/server/migrations" \
  REGISTER_LIMIT_PER_HOUR="${REGISTER_LIMIT_PER_HOUR:-1000}" \
  SIGN_IN_LIMIT_PER_5MIN="${SIGN_IN_LIMIT_PER_5MIN:-1000}" \
  STORAGE_DIR="$root/server/files" \
  PUBLIC_URL="${PUBLIC_URL:-$server_url}" \
  CORS_ORIGINS="${CORS_ORIGINS:-}" \
  GOOGLE_CLIENT_IDS="${GOOGLE_CLIENT_IDS:-}" \
    setsid "$binary" > "$log" 2>&1 < /dev/null &
  printf "  запускаю"
  for _ in $(seq 20); do
    if curl -sf -m 2 "$server_url/health" >/dev/null 2>&1; then echo " — готов"; break; fi
    printf "."; sleep 1
  done
  curl -sf -m 2 "$server_url/health" >/dev/null || {
    echo; echo "  не поднялся, смотри $log" >&2
    tail -5 "$log" >&2; exit 1; }
fi

echo "Приложение"
# Собранная веб-версия устаревает по двум причинам, и обе молчаливые: правки в
# коде в неё не попадают, а адрес сервера зашит внутрь на момент сборки, и
# смена HTTP_PORT оставляет сборку смотреть на старый порт. Поэтому рядом со
# сборкой держим отпечаток: адрес и время самого свежего исходника.
built="budget/build/web/main.dart.js"
stamp="budget/build/web/.build-stamp"

newest_source=$(find budget/lib budget/assets budget/pubspec.yaml \
  -newer "$built" -print -quit 2>/dev/null || true)
want_stamp="$server_url"
have_stamp=$(cat "$stamp" 2>/dev/null || true)

if [ ! -f "$built" ]; then
  reason="первый раз это долго"
elif [ "$want_stamp" != "$have_stamp" ]; then
  reason="адрес сервера изменился"
elif [ -n "$newest_source" ]; then
  reason="код изменился"
else
  reason=""
fi

if [ -n "$reason" ]; then
  echo "  собираю ($reason)"
  (cd budget && LC_ALL=C.UTF-8 flutter build web --no-tree-shake-icons \
     --dart-define=SERVER_URL="$server_url" >/dev/null)
  printf '%s' "$want_stamp" > "$stamp"
else
  echo "  сборка свежая"
fi
if ss -ltn 2>/dev/null | grep -q "127.0.0.1:${web_port}"; then
  echo "  уже открыто"
else
  (cd budget/build/web && setsid python3 -m http.server "$web_port" --bind 127.0.0.1 \
     > /tmp/hamyon-web.log 2>&1 < /dev/null &)
  sleep 1; echo "  открыто"
fi

cat <<EOF

Готово.

  Приложение   http://127.0.0.1:${web_port}
  Сервер       ${server_url}
  База         http://127.0.0.1:${PGADMIN_PORT}   вход ${PGADMIN_EMAIL}
  Журнал       ${log}

Остановить всё:  ./scripts/stop.sh
Снять копию:     ./scripts/backup.sh
EOF
