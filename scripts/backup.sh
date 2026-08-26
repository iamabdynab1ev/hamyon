#!/usr/bin/env bash
# Резервная копия всего, что нельзя восстановить из исходников.
#
# Данные лежат в двух местах, и копия только одного из них бесполезна:
#   база       — записи, люди, счета, коды приглашения;
#   server/files — вложения к операциям и файлы обмена между устройствами.
# Снимок базы без файлов оставит записи со ссылками на исчезнувшие фотографии.
#
# Копия проверяется сразу после снятия: она поднимается во временную базу и
# сверяется по числу записей. Копия, из которой ни разу не поднимались, копией
# не является — узнать об этом в день поломки поздно.
#
# Запуск:  ./scripts/backup.sh [каталог]
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$root"

if [ ! -f server/.env ]; then
  echo "Нет server/.env — непонятно, к какой базе идти." >&2
  exit 1
fi
set -a; . server/.env; set +a

out_dir="${1:-$root/backups}"
keep=14
stamp="$(date +%Y%m%d-%H%M%S)"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

mkdir -p "$out_dir"

echo "База"
if ! docker exec hamyon-db pg_isready -U "$POSTGRES_USER" -d "$POSTGRES_DB" >/dev/null 2>&1; then
  echo "  база не отвечает — снимать копию не с чего" >&2
  exit 1
fi
# --clean --if-exists, чтобы восстановление ложилось поверх существующей базы,
# а не падало на первой же занятой таблице.
docker exec hamyon-db pg_dump -U "$POSTGRES_USER" --clean --if-exists "$POSTGRES_DB" > "$work/db.sql"
echo "  снято: $(du -h "$work/db.sql" | cut -f1)"

echo "Файлы"
if [ -d server/files ]; then
  tar -czf "$work/files.tar.gz" -C server files
  echo "  снято: $(du -h "$work/files.tar.gz" | cut -f1)"
else
  # Пустой архив, чтобы восстановление не гадало, потерялись файлы или их не было.
  tar -czf "$work/files.tar.gz" -T /dev/null
  echo "  каталога server/files нет — записан пустой архив"
fi

# Тома compose это отдельное хранилище: поднимал сервер в контейнере — файлы
# лежат там, и этой копией они не охвачены.
if docker volume ls --format '{{.Name}}' | grep -q '^server_sync-files$'; then
  echo "  ВНИМАНИЕ: есть том server_sync-files от docker compose." >&2
  echo "  Файлы из него в эту копию не попали. Смотри server/START.md." >&2
fi

echo "Проверка копии"
check_db="hamyon_backup_check_$$"
docker exec hamyon-db psql -U "$POSTGRES_USER" -d postgres -q \
  -v ON_ERROR_STOP=1 -c "SET client_min_messages TO WARNING" \
  -c "DROP DATABASE IF EXISTS $check_db" -c "CREATE DATABASE $check_db"
restore_failed=0
docker exec -i hamyon-db psql -U "$POSTGRES_USER" -d "$check_db" -q -v ON_ERROR_STOP=1 \
  < "$work/db.sql" >/dev/null 2>&1 || restore_failed=1

if [ "$restore_failed" -ne 0 ]; then
  docker exec hamyon-db psql -U "$POSTGRES_USER" -d postgres -q -c "DROP DATABASE IF EXISTS $check_db" || true
  echo "  копия не поднимается — она бесполезна, разбирайся до следующего раза" >&2
  exit 1
fi

count_in() {
  docker exec hamyon-db psql -U "$POSTGRES_USER" -d "$1" -tAc \
    "SELECT count(*) FROM users" 2>/dev/null || echo "нет"
}
live="$(count_in "$POSTGRES_DB")"
copy="$(count_in "$check_db")"
docker exec hamyon-db psql -U "$POSTGRES_USER" -d postgres -q -c "DROP DATABASE IF EXISTS $check_db" >/dev/null

if [ "$live" != "$copy" ]; then
  echo "  в базе $live записей людей, в копии $copy — копия неполная" >&2
  exit 1
fi
echo "  поднимается, людей в копии: $copy"

archive="$out_dir/hamyon-$stamp.tar.gz"
tar -czf "$archive" -C "$work" db.sql files.tar.gz
echo
echo "Готово: $archive ($(du -h "$archive" | cut -f1))"

# Старые копии убираем, иначе диск заполнится молча и снятие однажды упадёт.
extra="$(ls -1t "$out_dir"/hamyon-*.tar.gz 2>/dev/null | tail -n +$((keep + 1)) || true)"
if [ -n "$extra" ]; then
  echo "$extra" | xargs rm -f
  echo "Убрано старых копий: $(echo "$extra" | wc -l), оставлено $keep"
fi
