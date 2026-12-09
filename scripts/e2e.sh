#!/usr/bin/env bash
# Les tests de bout en bout (V1.0) : l'app est lancée depuis son image Docker (durcie, comme dans le homelab),
# avec un mot de passe tiré au hasard et une base vide, puis Playwright la parcourt dans un vrai navigateur :
# PC et téléphone, sombre et clair (e2e/playwright.config.js).
# Lancé par la CI après test-image.sh, et à la main sous Linux avec Docker :
#   docker build -t candidatures:test . && bash scripts/e2e.sh candidatures:test
# Le code de sortie est celui de Playwright : 0 veut dire que tout passe.
set -u
cd "$(dirname "$0")/.." || exit 1

image=${1:-candidatures:test}
# L'image officielle de Playwright, à la version exacte de e2e/package.json, épinglée par digest : les
# navigateurs qu'elle contient sont ceux que cette version attend.
pw=mcr.microsoft.com/playwright:v1.65.2-noble@sha256:d25b33f3d4d72b7cdc149823ebe8ced8df5d9cd2ceb543cfc92e1bfac071d2e5
nom=e2e-candidatures
volume=e2e-candidatures-data

nettoyer() { docker rm -f "$nom" >/dev/null 2>&1; docker volume rm -f "$volume" >/dev/null 2>&1; rm -rf "${tmp:-}"; }
trap nettoyer EXIT
nettoyer
tmp=$(mktemp -d)
head -c 24 /dev/urandom | base64 | tr -d '/+=' > "$tmp/mot_de_passe"
chmod 644 "$tmp/mot_de_passe" # lu par nobody dans le conteneur de l'app, et par les tests

docker run -d --name "$nom" --read-only --cap-drop ALL --security-opt no-new-privileges -v "$volume:/data" \
  -v "$tmp/mot_de_passe:/run/secrets/mot_de_passe:ro" "$image" >/dev/null || exit 1
for _ in $(seq 50); do docker logs "$nom" 2>&1 | grep -q "prêt sur" && break; sleep 0.1; done

# Playwright partage le réseau de l'app (--network container:…) : il la joint sur localhost, la seule adresse
# où un navigateur accepte le cookie Secure de la session en HTTP. Les tests sont montés en lecture seule et
# copiés dans le /tmp du conteneur : npm ci y installe la version exacte du fichier de verrouillage
# (package-lock.json), sans lancer de script d'installation, et rien n'est écrit dans le dépôt (ni
# node_modules, ni résultats). Ça marche aussi en CI, où Docker n'est pas rootless.
docker run --rm --network "container:$nom" --ipc=host --cap-drop ALL --security-opt no-new-privileges \
  -v "$PWD/e2e:/e2e:ro" -v "$tmp/mot_de_passe:/secret:ro" -e BASE=http://localhost:8080 -e SECRET=/secret \
  -e npm_config_cache=/tmp/npm -e HOME=/tmp \
  "$pw" sh -c 'cp -r /e2e /tmp/e2e && cd /tmp/e2e && npm ci --ignore-scripts --no-audit --no-fund --loglevel=error && npx playwright test'
