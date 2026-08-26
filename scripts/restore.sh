#!/usr/bin/env bash
# Восстановление из резервной копии.
#
# Действие разрушительное: нынешние записи семьи заменяются теми, что в копии.
# Поэтому спрашиваем прямо и требуем набрать слово — согласие нажатием «да»
# человек даёт не глядя, а тут терять нечего второй раз.
#
# Восстанавливается и база, и файлы: копия только базы оставила бы записи со
# ссылками на исчезнувшие фотографии.
#
# Запуск:  ./scripts/restore.sh backups/hamyon-20260826-205213.tar.gz
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$root"

archive="${1:-}"
if [ -z "$archive" ]; then
  echo "Укажи копию:  ./scripts/restore.sh backups/hamyon-ГГГГММДД-ЧЧММСС.tar.gz" >&2
  echo >&2
  echo "Что есть:" >&2
  ls -1t backups/hamyon-*.tar.gz 2>/dev/null | head -14 >&2 || echo "  копий нет" >&2
  exit 1
fi
if [ ! -f "$archive" ]; then
  echo "Нет такой копии: $archive" >&2
  exit 1
fi

if [ ! -f server/.env ]; then
  echo "Нет server/.env — непонятно, в какую базу восстанавливать." >&2
  exit 1
fi
set -a; . server/.env; set +a

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
tar -xzf "$archive" -C "$work"
if [ ! -f "$work/db.sql" ]; then
  echo "В копии нет db.sql — это не наша копия." >&2
  exit 1
fi

echo "Копия:        $archive"
echo "Снята:        $(date -r "$archive" '+%d.%m.%Y %H:%M')"
echo "Людей в базе сейчас: $(docker exec hamyon-db psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -tAc 'SELECT count(*) FROM users' 2>/dev/null || echo '—')"
echo
echo "Нынешние записи будут заменены теми, что в копии. Вернуть их будет нечем."
printf 'Наберите  восстановить  для продолжения: '
read -r answer
if [ "$answer" != "восстановить" ]; then
  echo "Отменено, ничего не тронуто."
  exit 1
fi

# Сервер держит соединения и продолжит писать поверх восстановленного. Гасим.
echo
echo "Останавливаю сервер"
pkill -f '^/tmp/hamyon-server$' 2>/dev/null && echo "  остановлен" || echo "  и так не работал"

echo "База"
docker exec -i hamyon-db psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -q -v ON_ERROR_STOP=1 \
  < "$work/db.sql" >/dev/null
echo "  людей после восстановления: $(docker exec hamyon-db psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -tAc 'SELECT count(*) FROM users')"

echo "Файлы"
if [ -s "$work/files.tar.gz" ]; then
  # Прежние файлы уносим целиком, а не поверх: оставшееся от новее копии
  # выглядело бы восстановленным, хотя записи о нём в базе уже нет.
  rm -rf server/files
  tar -xzf "$work/files.tar.gz" -C server
  echo "  восстановлены: $(du -sh server/files 2>/dev/null | cut -f1)"
else
  echo "  в копии файлов не было"
fi

cat <<EOF

Готово. Поднять обратно:  ./scripts/start.sh
EOF
