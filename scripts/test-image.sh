#!/usr/bin/env bash
# Tests de l'image Docker de l'app (V0.5) : elle est petite et durcie, elle tourne en nobody sur un système
# de fichiers en lecture seule, elle sert le site et sa page /metrics, elle s'arrête proprement sur
# `docker stop`, et ses données survivent dans le volume.
# Lancé par la CI après la construction de l'image, et à la main sous Linux avec Docker :
#   docker build -t candidatures:test . && bash scripts/test-image.sh candidatures:test
# Chaque test affiche OK ou ÉCHEC. Le code de sortie est le nombre d'échecs : 0 veut dire que tout passe.
# Toutes les données sont fictives ; le mot de passe est tiré au hasard à chaque lancement.
set -u

image=${1:-candidatures:test}
port=${PORT:-18080}   # pas 8080 : ne pas gêner une app déjà lancée sur la machine
mport=${MPORT:-19090} # le port des métriques, publié pour le test seulement (jamais dans le homelab)
# promtool, l'outil de Prometheus qui vérifie une page de métriques. Épinglé par digest, comme dans kv-go.
prom=prom/prometheus:v3.16.0@sha256:e04987641b57704f408e31f6373ba4138ecf27cb4a165d24aabb6c38fddd0f06
nom=test-candidatures
volume=test-candidatures-data
site="http://localhost:$port" # localhost, pas 127.0.0.1 : curl n'envoie le cookie Secure qu'à localhost en HTTP
echecs=0

# verifier NOM CODE : affiche le résultat d'un test (CODE = le $? du test, 0 = réussi) et compte les échecs.
# Attention : aucun $(…) dans les arguments, il remettrait $? à 0 avant qu'on le lise.
verifier() {
  if [ "$2" = "0" ]; then echo "OK     $1"; else echo "ÉCHEC  $1"; echecs=$((echecs + 1)); fi
}

nettoyer() { docker rm -f "$nom" >/dev/null 2>&1; docker volume rm -f "$volume" >/dev/null 2>&1; rm -rf "${tmp:-}"; }
trap nettoyer EXIT
nettoyer
tmp=$(mktemp -d) # APRÈS le premier nettoyage, qui le supprimerait
# Le secret : lisible par nobody dans le conteneur (comme un secret Compose), dans un dossier à moi seul.
head -c 24 /dev/urandom | base64 | tr -d '/+=' > "$tmp/mot_de_passe"
chmod 644 "$tmp/mot_de_passe"

# lancer : le démarrage durci, celui que reprendra Compose (V0.6). Les options après l'image remplacent le
# CMD : ce sont les mêmes, plus -adresse-metriques.
lancer() {
  docker run -d --name "$nom" -p "127.0.0.1:$port:8080" -p "127.0.0.1:$mport:9090" --read-only --cap-drop ALL \
    --security-opt no-new-privileges --memory 256m -v "$volume:/data" \
    -v "$tmp/mot_de_passe:/run/secrets/mot_de_passe:ro" "$image" \
    -db /data/candidatures.db -fichiers /data/fichiers -mot-de-passe /run/secrets/mot_de_passe \
    -adresse 0.0.0.0:8080 -adresse-metriques 0.0.0.0:9090 >/dev/null
  for _ in $(seq 50); do # attendre au plus 5 s qu'il réponde
    curl -s -o /dev/null --max-time 1 "$site/connexion" && return
    sleep 0.1
  done
}

# requete ARG… : curl avec le cookie de session de ce test ; affiche le code HTTP.
requete() { curl -s -o "$tmp/corps" -w '%{http_code}' --max-time 5 -b "$tmp/cookies" -c "$tmp/cookies" -H "Origin: $site" "$@"; }

# 1. Une image « scratch » avec un binaire Go et SQLite en Go pur : quelques Mo.
taille=$(docker image inspect --format '{{.Size}}' "$image")
[ "$taille" -lt 30000000 ]
verifier "image de moins de 30 Mo ($((taille / 1000000)) Mo)" $?

# 2. L'image tourne avec « nobody », jamais root.
utilisateur=$(docker image inspect --format '{{.Config.User}}' "$image")
[ "$utilisateur" = "65534:65534" ]
verifier "utilisateur de l'image : 65534:65534 (trouvé : $utilisateur)" $?

# 2 bis. Les autorités de certification (V1.1), pour les connexions HTTPS de l'app vers l'extérieur.
docker create --name "$nom-certs" "$image" >/dev/null && docker export "$nom-certs" | tar -t 2>/dev/null | grep -qx "etc/ssl/certs/ca-certificates.crt"
verifier "autorités de certification dans l'image (/etc/ssl/certs/ca-certificates.crt)" $?
docker rm "$nom-certs" >/dev/null

lancer

# 3. Le durcissement est bien appliqué, et les ports n'écoutent que sur 127.0.0.1.
[ "$(docker inspect --format '{{.HostConfig.ReadonlyRootfs}}' "$nom")" = "true" ]
verifier "système de fichiers en lecture seule" $?
docker inspect --format '{{.HostConfig.CapDrop}}' "$nom" | grep -qw ALL
verifier "toutes les capacités Linux retirées" $?
[ "$(docker port "$nom" 8080/tcp)" = "127.0.0.1:$port" ] && [ "$(docker port "$nom" 9090/tcp)" = "127.0.0.1:$mport" ]
verifier "ports publiés sur 127.0.0.1 seulement" $?

# 4. Le site répond, avec ses en-têtes de sécurité ; sans session, tout renvoie vers la connexion.
curl -s -D "$tmp/entetes" -o /dev/null --max-time 2 "$site/connexion"
grep -qi "^content-security-policy: default-src 'none'" "$tmp/entetes" && grep -qi '^x-content-type-options: nosniff' "$tmp/entetes"
verifier "page de connexion avec sa CSP" $?
[ "$(curl -s -o /dev/null -w '%{http_code} %{redirect_url}' --max-time 2 "$site/export.json")" = "303 $site/connexion" ]
verifier "sans session : /export.json renvoie vers la connexion" $?

# 5. Se connecter, ajouter une candidature (fictive), la retrouver dans l'export : la base est bien écrite
#    dans /data malgré --read-only, par nobody.
[ "$(requete --data-urlencode "mot_de_passe=$(cat "$tmp/mot_de_passe")" "$site/connexion")" = "303" ]
verifier "connexion" $?
code=$(requete --data-urlencode "entreprise=Atelier Témoin" -d poste=Développeur -d type=alternance -d etat=envoyee \
  -d envoyee_le=2026-12-01 -d source=Indeed "$site/candidatures")
[ "$code" = "303" ] && [ "$(requete "$site/export.json")" = "200" ] && grep -q '"entreprise": "Atelier Témoin"' "$tmp/corps"
verifier "ajout d'une candidature, puis export JSON" $?

# 5 bis. La copie de sauvegarde (V0.6) : un second conteneur, sans réseau, copie la base pendant que l'app
#    tourne (VACUUM INTO), dans le volume, comme le fera la sauvegarde du homelab.
docker run --rm --network none --read-only --cap-drop ALL --security-opt no-new-privileges -v "$volume:/data" \
  "$image" -db /data/candidatures.db -copie-vers /data/sauvegarde.db 2>&1 | grep -q "écrite dans /data/sauvegarde.db (1 candidatures"
verifier "copie cohérente de la base pendant que l'app tourne (-copie-vers)" $?

# 6. Les métriques : la route est comptée sous son motif, sans nom d'entreprise ; promtool accepte la page ;
#    le second port ne sert que /metrics.
curl -s --max-time 2 "http://127.0.0.1:$mport/metrics" > "$tmp/metrics"
grep -q '^candidatures_http_requests_total{route="POST /candidatures",code="303"} 1$' "$tmp/metrics" \
  && grep -q '^candidatures_candidatures 1$' "$tmp/metrics" && ! grep -q 'Témoin' "$tmp/metrics"
verifier "page /metrics : POST /candidatures compté, 1 candidature, aucun nom" $?
docker run --rm -i --network none --entrypoint promtool "$prom" check metrics < "$tmp/metrics" >/dev/null 2>&1
verifier "promtool check metrics : page valide" $?
code=$(curl -s -o /dev/null --max-time 2 -w '%{http_code}' "http://127.0.0.1:$mport/")
[ "$code" = "404" ]
verifier "port des métriques : rien d'autre que /metrics (reçu : $code)" $?
code=$(curl -s -o /dev/null --max-time 2 -w '%{http_code}' "$site/metrics")
[ "$code" = "303" ]
verifier "le port du site ne sert pas /metrics (sans session : connexion, reçu : $code)" $?

# 7. docker stop envoie SIGTERM : l'app s'arrête proprement, et vite (Docker tue au bout de 10 s).
debut=$(date +%s%N)
docker stop "$nom" >/dev/null
duree_ms=$((($(date +%s%N) - debut) / 1000000))
[ "$duree_ms" -lt 5000 ] && docker logs "$nom" 2>&1 | grep -q "arrêt propre"
verifier "docker stop : arrêt propre en ${duree_ms} ms" $?

# 8. Un conteneur NEUF sur le même volume retrouve la candidature.
docker rm "$nom" >/dev/null
lancer
docker logs "$nom" 2>&1 | grep -q "1 candidatures"
verifier "nouveau conteneur, même volume : la candidature est toujours là" $?

echo
echo "$echecs échec(s)."
exit "$echecs"
