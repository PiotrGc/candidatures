# candidatures

Une app web à moi, hébergée dans mon [homelab](https://github.com/PiotrGc/homelab), pour suivre mes candidatures de stage, d'alternance puis d'emploi :
- les statuts ;
- la relance au bout de 10 jours sans réponse ;
- les pièces jointes (CV, lettre, offre) ;
- le compteur de la semaine et le bilan du samedi.

Écrite en Go, avec SQLite, des pages rendues par le serveur et un style inspiré du Liquid Glass d'Apple.

**Ce dépôt ne contient que le code.** Mes candidatures vivent dans un volume Docker du homelab, jamais ici. Les données de `design/planche.html` sont fictives.

## État
- [x] **V0.0** : les règles (statuts et passages permis, relance à J+10, semaine du lundi au dimanche à l'heure de Paris) et la base SQLite (WAL, migrations, historique des statuts), sans écran
- [x] **V0.1** : la connexion (mot de passe, session de 30 jours, blocage après 5 essais) et les écrans : liste filtrée, fiche, ajouter, modifier, changer de statut, annuler le dernier changement, supprimer
- [ ] **V0.2** : pièces jointes
- [ ] **V0.3** : relances et bilan du samedi
- [ ] **V0.4** : thèmes et transparence réduite
- [ ] **V0.5** : image Docker et CI
- [ ] **V0.6** : dans le homelab
- [ ] **V1.0** : livraison

## Lancer l'app en local
Le mot de passe se lit dans un fichier (en production, un secret Docker). 12 caractères au moins :

```sh
umask 077; openssl rand -hex 16 > mdp.secret; umask 022
docker run --rm -p 127.0.0.1:8080:8080 -v "$PWD":/src -w /src -e GOCACHE=/tmp/c golang:1.27.4-trixie@sha256:0265811751813d84b20ece57dc7af6c2f9832595c5e8dc3d138f05aca9f9bf28 \
  go run ./cmd/candidatures -db candidatures.db -mot-de-passe mdp.secret -adresse 0.0.0.0:8080
```

Puis http://localhost:8080 dans Chrome ou Firefox. Le cookie de session est `Secure` et préfixé `__Host-` : hors HTTPS, seuls les navigateurs qui traitent `localhost` comme sûr l'acceptent (Safari, non). `mdp.secret` et la base ne vont jamais dans le dépôt.

## Lancer les tests
Sous Linux, avec Docker, sans rien installer d'autre :

```sh
docker run --rm -v "$PWD":/src -w /src -e GOCACHE=/tmp/c golang:1.27.4-trixie@sha256:0265811751813d84b20ece57dc7af6c2f9832595c5e8dc3d138f05aca9f9bf28 \
  sh -c 'go vet ./... && go test -race ./...'
```

Les tests par mutation (on casse exprès une règle, un test doit échouer), même image :

```sh
docker run --rm -v "$PWD":/src:ro -e GOCACHE=/tmp/c golang:1.27.4-trixie@sha256:0265811751813d84b20ece57dc7af6c2f9832595c5e8dc3d138f05aca9f9bf28 sh /src/scripts/mutations.sh
```

Les contrastes de la planche et du CSS de l'app (WCAG AA, thèmes clair et sombre) : `python3 scripts/contraste.py`.

## Organisation
| Dossier | Rôle |
|---|---|
| `cmd/candidatures` | le programme : options, base, mot de passe, serveur, arrêt propre sur SIGTERM |
| `internal/candidature` | les règles, sans base ni HTTP : `Jour` (une date sans heure, lue à Paris), statuts, relance, semaine |
| `internal/base` | SQLite : réglages, migrations numérotées, candidatures et historique, sessions |
| `internal/web` | le site : routes, connexion, écrans (`gabarits/`), CSS et JS (`statique/`), tout embarqué dans le binaire |
| `design/planche.html` | la planche de design validée (trois maquettes, sombre et clair) |
| `scripts/` | contrastes et mutations |

## Choix
- **Des jours, pas des instants** : une candidature est envoyée un jour, pas à une heure. « Envoi + 10 jours » ne peut donc pas glisser d'un jour en traversant un changement d'heure, et « aujourd'hui » se lit toujours à Paris, même dans un conteneur en UTC.
- **SQLite en Go pur** (`modernc.org/sqlite`) : pas de cgo, donc un binaire statique pour une image `scratch`. 8 modules entrent dans le binaire, tous tirés par ce pilote.
- **La base se défend elle-même** : tables `STRICT` et contraintes `CHECK` qui répètent les règles du code, clés étrangères actives.
- **Une seule connexion** à la base : un seul utilisateur, et SQLite n'écrit qu'une chose à la fois. Aucune erreur « base verrouillée » possible.
- **Une base créée par une version plus récente est refusée**, plutôt qu'abîmée par une ancienne.
- **Sécurité du site** (V0.1) :
  - `html/template` échappe tout ;
  - une CSP stricte, sans aucun script ni style écrit dans la page ;
  - `http.CrossOriginProtection` contre le CSRF ;
  - un cookie `HttpOnly`, `Secure`, `SameSite=Strict` ;
  - la base ne garde que l'empreinte SHA-256 du jeton de session ;
  - le mot de passe est comparé à temps constant ;
  - des délais et une limite de 256 Kio sur chaque requête.
- **Le blocage après 5 essais est global** (un seul utilisateur, et derrière Caddy toutes les requêtes viennent de la même adresse) : quelqu'un qui joint la page de connexion peut donc bloquer la connexion pendant 15 minutes. L'app n'est joignable que par Tailscale ; une limite par adresse réelle est possible une fois derrière Caddy (V0.6).
- **Le statut ne se modifie pas à la main** : il change par des passages permis, chacun écrit dans l'historique. Une erreur se corrige en annulant le dernier passage, et les dates sont alors recalculées depuis l'historique.
