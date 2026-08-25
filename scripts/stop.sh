#!/usr/bin/env bash
# Гасит всё, что поднял start.sh. База остаётся в томе hamyon-db-data.
set -uo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

pkill -f '^/tmp/hamyon-server$' 2>/dev/null && echo "сервер остановлен"
pkill -f 'http\.server 8000 --bind 127\.0\.0\.1' 2>/dev/null && echo "приложение закрыто"
docker stop hamyon-pgadmin hamyon-db >/dev/null 2>&1 && echo "база остановлена"

echo "Записи сохранены. Поднять обратно:  $root/scripts/start.sh"
