#!/usr/bin/env bash
# Removes the temporary password of app.tutti and api.tutti, or sets it again.
# Usage: ./gate.sh open | close
set -euo pipefail
cd "$(dirname "$0")"

files=docker-compose.tutti.yml
case "${1:-}" in
  open)
    # Without an account, the next visitor becomes the administrator.
    ready=$(docker compose exec -T tutti-db psql -U tutti -Atc \
      "SELECT count(*) FROM owner WHERE id = 'me' AND password_hash IS NOT NULL")
    if [ "$ready" != 1 ]; then
      echo "Tutti has no account yet. Open the app and create the first account, then run this again." >&2
      exit 1
    fi
    files=$files:compose.open.yml
    ;;
  close) ;;
  *)
    echo "Usage: ./gate.sh open | close" >&2
    exit 2
    ;;
esac
sed -i "s/^COMPOSE_FILE=.*/COMPOSE_FILE=$files/" .env
docker compose up -d --no-build --wait tutti
