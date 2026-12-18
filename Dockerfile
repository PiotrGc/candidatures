# Image Docker de l'app Candidatures (V0.5), en deux étapes, comme serveur-http et kv-go :
#   1. « build » : l'image officielle de Go compile un binaire statique ;
#   2. l'image finale part de « scratch » (vide) : le binaire, et le dossier des données. Rien d'autre :
#      ni shell, ni gestionnaire de paquets, ni utilisateur root à qui donner la main.
# Construite, testée (scripts/test-image.sh) et publiée par la CI (.github/workflows/ci.yml).
# À la main : docker build -t candidatures .

# Go épinglé par version ET par empreinte (digest) : le même Dockerfile donne la même image dans six mois.
FROM golang:1.27.4-alpine3.24@sha256:70bd7ddea8b6cbe5d6943cde279d6b67feb10cc924fb9100d1d8757c1575b280 AS build
WORKDIR /src
# Les modules d'abord, seuls : tant que go.mod et go.sum ne changent pas, Docker garde cette étape en cache.
COPY go.mod go.sum ./
RUN go mod download && go mod verify
COPY . .
# CGO_ENABLED=0 : un binaire statique, sans la libc (le pilote SQLite est en Go pur). -trimpath retire les
# chemins de la machine de build ; -s -w, les infos de débogage.
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/candidatures ./cmd/candidatures
# Le dossier des données, vide : « scratch » n'a pas de shell pour faire un mkdir.
RUN mkdir /out/data

FROM scratch
COPY --from=build /out/candidatures /candidatures
# Les autorités de certification (V1.1) : l'app ouvre des connexions HTTPS (l'API des entreprises, les sites,
# l'IMAP de Gmail) et doit pouvoir vérifier leurs certificats. « scratch » n'en a aucune : on reprend celles
# de l'image de construction (Alpine, paquet ca-certificates), épinglée par digest comme elle.
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
# /data appartient à nobody (65534) : un volume neuf monté dessus prend ce propriétaire, et l'app peut y
# écrire sa base et ses pièces jointes, tout le reste restant en lecture seule (--read-only).
COPY --from=build --chown=65534:65534 /out/data /data
# 65534 = « nobody », sans aucun droit. En nombre : « scratch » n'a pas de /etc/passwd.
USER 65534:65534
VOLUME ["/data"]
# Documentation seulement : c'est Compose (V0.6) qui relie le port, jamais en dehors de 127.0.0.1.
EXPOSE 8080
ENTRYPOINT ["/candidatures"]
# Le mot de passe est un secret Docker (/run/secrets/…), lisible par nobody. 0.0.0.0 : les interfaces DU
# conteneur. Les métriques ne sont pas servies par défaut : -adresse-metriques les ouvre sur un second port.
CMD ["-db", "/data/candidatures.db", "-fichiers", "/data/fichiers", "-mot-de-passe", "/run/secrets/mot_de_passe", "-adresse", "0.0.0.0:8080"]
