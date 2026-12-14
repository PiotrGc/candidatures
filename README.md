# candidatures

[![CI](https://github.com/PiotrGc/candidatures/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/PiotrGc/candidatures/actions/workflows/ci.yml)

L'app web avec laquelle je suis mes candidatures de stage et d'alternance. Elle est écrite en Go avec SQLite et des pages rendues par le serveur, dans un style inspiré du Liquid Glass d'Apple. Elle tourne dans mon homelab et Playwright la teste sur PC et sur téléphone.

<p>
  <img src="docs/liste.png" alt="La liste des candidatures sur PC, en mode sombre" width="68%">
  <img src="docs/telephone.png" alt="L'accueil sur téléphone : le compteur de la semaine et les relances" width="28%">
</p>

Les captures montrent des données fictives : `docs/demo-fictive.md`, importé dans une app vide.

```mermaid
flowchart LR
    nav["Navigateur (PC, iPhone)"] -- "HTTPS par Tailscale" --> caddy["Caddy (homelab)"]
    caddy --> web["internal/web<br/>routes, gabarits, CSP"]
    web --> regles["internal/candidature<br/>statuts, relance à J+10"]
    web --> pieces["internal/pieces<br/>pièces jointes"]
    web --> base["internal/base"]
    base --> sqlite[("SQLite")]
    prom["Prometheus"] -- "2e port" --> metriques["internal/metriques"]
```

## Ce que j'ai appris
- Écrire des règles métier (statuts, passages permis, relance à J+10, des jours lus à l'heure de Paris) et les faire défendre aussi par la base, avec des tables `STRICT` et des contraintes `CHECK`.
- Sécuriser une app web sans framework : une CSP stricte, la protection CSRF, un cookie `__Host-`, et des pièces jointes vérifiées sur leurs premiers octets, d'après la fiche OWASP.
- Tester ce que voit l'utilisateur. Playwright fait 12 tests sur 12, PC et téléphone, en sombre et en clair, dans la CI.
- Livrer une image `scratch` de 20 Mo, et sauvegarder la base sans arrêter l'app (`VACUUM INTO`).

L'app web dont je me sers pour suivre mes candidatures de stage et d'alternance : Go, SQLite, pages rendues par le serveur, style Liquid Glass, testée de bout en bout et hébergée dans mon homelab.

[![ci](https://github.com/PiotrGc/candidatures/actions/workflows/ci.yml/badge.svg)](https://github.com/PiotrGc/candidatures/actions/workflows/ci.yml)

```mermaid
flowchart LR
  N["Navigateur<br/>PC, téléphone"] -->|HTTPS par Tailscale| C["Caddy du homelab"]
  C --> W["internal/web<br/>routes, connexion, écrans"]
  W --> R["internal/candidature<br/>règles : statuts, relance J+10"]
  W --> PJ["internal/pieces<br/>pièces jointes vérifiées"]
  W --> B[("internal/base<br/>SQLite, WAL, migrations")]
  M["internal/metriques<br/>/metrics"] --> P["Prometheus"]
```

**Ce que j'ai appris**
- Garder les règles métier à part (sans base ni HTTP) pour les tester seules.
- SQLite en vrai : WAL, migrations numérotées, copie cohérente avec `VACUUM INTO` pour la sauvegarde.
- Protéger une connexion : cookie `__Host-` sécurisé, blocage après 5 essais, fichiers vérifiés sur leur contenu.
- Les tests de bout en bout avec Playwright, sur PC et téléphone, en sombre et en clair, dans la CI.

---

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
- [x] **V0.2** : les pièces jointes (CV, lettre, offre, autre) : PDF, DOCX, ODT, TXT, MD, 10 Mo au plus, vérifiées sur leur contenu, téléchargées en pièce jointe
- [x] **V0.3** : l'accueil (compteur de la semaine, à relancer, entretiens à venir), le bilan du samedi avec son export Markdown, l'import du tableau Obsidian
- [x] **V0.4** : les réglages (mode clair ou sombre, 3 thèmes, 4 accents, « réduire la transparence »), l'export de toutes les données en JSON et en CSV, la restauration d'un export dans une app vide
- [x] **V0.5** : l'image Docker (`scratch`, nobody, lecture seule, 20 Mo), la CI (tests, image testée, publication sur GHCR à chaque tag) et la page `/metrics` sur un second port
- [x] **V0.6** : dans le homelab (dépôt `homelab`, V1.2) : son propre site par Tailscale (port 8443), ses métriques dans Prometheus, et la copie cohérente de la base pour la sauvegarde (`-copie-vers`, un `VACUUM INTO`, sans arrêter l'app)
- [ ] **V1.0** : livraison

## Lancer l'app en local
Le mot de passe se lit dans un fichier (en production, un secret Docker). 12 caractères au moins :

```sh
umask 077; openssl rand -hex 16 > mdp.secret; umask 022
docker run --rm -p 127.0.0.1:8080:8080 -v "$PWD":/src -w /src -e GOCACHE=/tmp/c golang:1.27.4-trixie@sha256:0265811751813d84b20ece57dc7af6c2f9832595c5e8dc3d138f05aca9f9bf28 \
  go run ./cmd/candidatures -db candidatures.db -mot-de-passe mdp.secret -adresse 0.0.0.0:8080
```

Les pièces jointes vont dans un dossier `fichiers` à côté de la base (option `-fichiers` pour en choisir un autre). Puis http://localhost:8080 dans Chrome ou Firefox. Le cookie de session est `Secure` et préfixé `__Host-` : hors HTTPS, seuls les navigateurs qui traitent `localhost` comme sûr l'acceptent (Safari, non). `mdp.secret`, la base et le dossier `fichiers` ne vont jamais dans le dépôt.

## L'image Docker
Publiée sur GHCR à chaque tag `v*` par la CI : `ghcr.io/piotrgc/candidatures`. Elle part de `scratch` : le binaire, et le dossier `/data` (la base et les pièces jointes), à nobody. Le mot de passe est un secret Docker, lu dans `/run/secrets/mot_de_passe` :

```sh
docker run -d -p 127.0.0.1:8080:8080 --read-only --cap-drop ALL --security-opt no-new-privileges \
  -v candidatures-data:/data -v "$PWD/mdp.secret:/run/secrets/mot_de_passe:ro" ghcr.io/piotrgc/candidatures:v0.5.0
```

Le fichier du secret doit être lisible par nobody dans le conteneur (`chmod 644`, dans un dossier à soi seul). La page `/metrics` (Prometheus) ne s'ouvre qu'avec `-adresse-metriques` : sur son propre port, sans mot de passe, donc jamais publiée hors du réseau de Prometheus. Elle compte les requêtes par route (le motif, comme `GET /candidatures/{id}` : jamais un identifiant ni un nom d'entreprise), leur durée, et le nombre de candidatures. Tests de l'image : `docker build -t candidatures:test . && bash scripts/test-image.sh candidatures:test`.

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

Les tests de bout en bout (V1.0) : Playwright parcourt l'app dans un vrai navigateur, sur PC et sur téléphone, en sombre et en clair (se connecter, ajouter par le « + », envoyer, joindre un PDF et le retélécharger, exporter, supprimer, changer l'apparence). L'app tourne depuis son image, Playwright depuis la sienne, épinglée par digest :

```sh
docker build -t candidatures:test . && bash scripts/e2e.sh candidatures:test
```

## Dans le homelab : installation et sauvegarde
L'app tourne dans mon [homelab](https://github.com/PiotrGc/homelab) (sa V1.2), qui décrit tout : le service durci dans `compose.yaml`, son secret, ses deux réseaux internes (le site avec Caddy, les métriques avec Prometheus), le site à part dans Caddy, et le relais `tailscale serve --https=8443` (une origine séparée, sur le tailnet seulement). La section 7 de son README en est la marche à suivre.

La sauvegarde (`scripts/sauvegarder.sh` du homelab) ne l'arrête pas : l'app écrit elle-même une copie cohérente de sa base (`-copie-vers`, un `VACUUM INTO`), puis un conteneur jetable archive cette copie et les pièces jointes. `scripts/restaurer.sh` les remet.

## Organisation
| Dossier | Rôle |
|---|---|
| `cmd/candidatures` | le programme : options, base, mot de passe, serveur, arrêt propre sur SIGTERM |
| `internal/candidature` | les règles, sans base ni HTTP : `Jour` (une date sans heure, lue à Paris), statuts, relance, semaine |
| `internal/base` | SQLite : réglages, migrations numérotées, candidatures et historique, sessions, pièces jointes |
| `internal/pieces` | les pièces jointes : types acceptés (extension et premiers octets), nom affiché, rangement sur le disque |
| `internal/metriques` | la page `/metrics`, au format de Prometheus, écrite à la main |
| `internal/web` | le site : routes, connexion, écrans (`gabarits/`), CSS et JS (`statique/`), tout embarqué dans le binaire |
| `design/planche.html` | la planche de design validée (trois maquettes, sombre et clair) |
| `scripts/` | contrastes, mutations, tests de l'image (`test-image.sh`) |
| `e2e/` | les tests de bout en bout (Playwright, version exacte dans `package-lock.json`), lancés par `scripts/e2e.sh` |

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
- **Les pièces jointes** (V0.2), d'après la fiche OWASP sur l'envoi de fichiers :
  - une liste blanche d'extensions, et les premiers octets vérifiés en plus : un `.exe` renommé en `.pdf` est refusé ;
  - le type envoyé par le navigateur est ignoré ; celui du téléchargement est fixé par l'app ;
  - chaque fichier est rangé sous un nom aléatoire (le nom d'origine n'est qu'une étiquette), dans un dossier en 0700 ;
  - le téléchargement part toujours en pièce jointe, jamais affiché comme une page de l'app ;
  - l'envoi est lu en flux, sans fichier temporaire (l'image `scratch` n'en a pas).
- **Les données ne sont jamais enfermées** (V0.4) : `/export.json` garde chaque ligne telle qu'en base, et se restaure dans une app vide (tout ou rien, chaque ligne vérifiée par la base puis par les règles du code). `/export.csv` s'ouvre dans un tableur : point-virgule, BOM UTF-8, et les cellules qui commencent par `=`, `+`, `-` ou `@` sont neutralisées (injection de formule). Le contenu des pièces jointes n'est pas dans l'export : il est dans la sauvegarde du volume.
- **Les réglages d'apparence** (V0.4) sont gardés en base et posés par le serveur sur `<html>` (`data-theme`, `data-accent`…) : aucun JavaScript, et chaque thème croisé avec chaque accent passe AA (`scripts/contraste.py`).

## Limites connues
- **Un seul utilisateur.** Le blocage après 5 mauvais mots de passe vaut pour tout le monde (voir plus haut).
- **Les pièces jointes ne sont pas dans l'export JSON**, seulement leur liste : elles sont dans la sauvegarde du volume.
- **Le CSV ne se réimporte pas** : il est fait pour être lu. Le JSON, lui, se restaure, dans une app vide.
- **Safari n'est pas dans les tests automatiques** : WebKit refuse le cookie de session (`Secure`) en HTTP, même sur `localhost`. Le « téléphone » des tests est Chromium à la taille d'un iPhone ; le vrai Safari est testé à la main, par Tailscale (HTTPS).
- **Le cookie de session est aussi envoyé aux autres ports du même hôte** (un port sépare les origines, pas les cookies) : dans le homelab, Caddy le retire avant serveur-http et Grafana.
- **L'import d'un statut au-delà d'« envoyée »** date sa réponse du jour d'envoi : la note Obsidian n'a pas cette date.
