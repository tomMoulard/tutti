#!/usr/bin/env bash
# Creates the folders, and .env with new secrets. It never changes a secret that
# exists. Usage: ./setup.sh DOMAIN [NETWORK]
#   NETWORK  the Docker network of Traefik. README.md explains it.
set -euo pipefail
cd "$(dirname "$0")"
umask 077

if [ -f .env ]; then
  network=$(sed -n "s/^TUTTI_TRAEFIK_NETWORK=//p" .env | tr -d "'\"")
else
  site=${1:?Usage: ./setup.sh DOMAIN NETWORK, for example ./setup.sh example.com traefik}
  network=${2:-}
fi
network=${network:-make-my-server_srv} # The start value of docker-compose.tutti.yml.
if ! docker network inspect "$network" > /dev/null; then
  echo "Tutti needs the Docker network of Traefik, and \"$network\" is not there. Give its name: ./setup.sh DOMAIN NETWORK, or TUTTI_TRAEFIK_NETWORK in .env" >&2
  exit 1
fi

mkdir -p data/hub data/postgres backups android mac state
chmod 755 mac state # The containers that read them have a different user.
if [ ! -f .env ]; then
  password=$(openssl rand -hex 16)
  {
    echo "COMPOSE_PROJECT_NAME=tutti"
    echo "COMPOSE_FILE=docker-compose.tutti.yml"
    echo "SITE=$site"
    echo "TUTTI_TRAEFIK_NETWORK=$network"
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
