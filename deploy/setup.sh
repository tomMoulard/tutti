#!/usr/bin/env bash
# Creates the folders, and .env with new secrets. It never changes a secret that
# exists. Usage: ./setup.sh DOMAIN
set -euo pipefail
cd "$(dirname "$0")"
umask 077

mkdir -p data/hub data/postgres backups android mac
chmod 755 mac # The web server of the landing page has a different user.
if [ ! -f .env ]; then
  site=${1:?Usage: ./setup.sh DOMAIN, for example ./setup.sh example.com}
  password=$(openssl rand -hex 16)
  {
    echo "COMPOSE_PROJECT_NAME=tutti"
    echo "COMPOSE_FILE=docker-compose.tutti.yml"
    echo "SITE=$site"
    echo "TUTTI_VERSION=none"
    echo "TUTTI_POSTGRES_PASSWORD=$(openssl rand -hex 24)"
    echo "# The temporary login of app.tutti: the name is tutti, and this is the password."
    echo "TUTTI_GATE_PASSWORD=$password"
    echo "TUTTI_GATE_USERS='tutti:$(openssl passwd -apr1 -stdin <<< "$password")'"
    echo "TUTTI_GATE_KEY=$(openssl rand -hex 24)"
  } > .env
  echo "Created $PWD/.env"
fi
chmod 600 .env
