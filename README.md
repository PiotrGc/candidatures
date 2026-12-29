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
- Tester ce que voit l'utilisateur. Playwright fait 24 tests, PC et téléphone, en sombre et en clair, dans la CI.
- Livrer une image `scratch` de 20 Mo, et sauvegarder la base sans arrêter l'app (`VACUUM INTO`).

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
- [x] **V1.0** : la livraison : mes vraies candidatures importées, le « + » en haut à droite sur téléphone, des tests de bout en bout (Playwright) sur PC et téléphone, en sombre et en clair
- [x] **V1.1** : chercher des entreprises (l'API officielle `recherche-entreprises.api.gouv.fr`) et préparer des brouillons Gmail, que j'envoie moi-même : l'app n'envoie jamais de mail (testée le 18/12/2026)
- [x] **V1.2** : le nombre de candidatures à relancer dans `/metrics`, pour que le homelab m'envoie une notification sur le téléphone (Alertmanager et ntfy) (testée le 18/12/2026)
- [x] **V1.3** : une recherche 20 fois plus rapide, jusqu'à 450 brouillons par jour préparés en arrière-plan, un vrai menu de Réglages et un onglet « Chercher » (testée le 18/12/2026)
- [x] **V1.4** : une seconde source, La bonne alternance : les entreprises repérées par l'État comme susceptibles de recruter en alternance (testée le 18/12/2026)
- [x] **V1.5** : `GET /api/relances`, les relances du jour en JSON pour [vigie](https://github.com/PiotrGc/vigie), le tableau de bord du terminal ; protégée par un jeton (`-jeton-vigie`), sans session
- [x] **V1.6** : une seule recherche dans les deux sources : La bonne alternance d'abord (à la page 1), puis l'annuaire ; chaque candidature garde sa source (testée le 18/12/2026)
- [x] **V1.7** : Go 1.27.5, qui corrige les 6 failles de Go 1.27.4 atteintes par le code (govulncheck v1.11.0 : aucune faille restante) ; publiée en v1.7.1 (la v1.7.0 part d’avant la V1.5 : ne pas la déployer) (déployée dans le homelab V1.12 le 20/12/2026)
- [x] **V1.7.2** : après une panne de l'annuaire ou un arrêt au bout de 40 minutes, la page Pistes repropose la page qui n'a pas été finie (avant : la page 1 ou la suivante) ; les 17 derniers faux positifs de Semgrep annotés, avec la raison (déployée dans le homelab V1.16 le 24/12/2026)
- [x] **V1.8** : la version application : le site s'installe sur l'iPhone et sur le PC, avec son icône et sans la barre du navigateur ; une page claire quand le homelab ne répond pas, sans garder une seule candidature sur l'appareil (déployée dans le homelab V1.18 le 24/12/2026)

- [x] **V1.9** : le suivi automatique des mails : l'app voit dans Gmail, en lecture seule, les candidatures envoyées, les relances, les réponses et les adresses invalides ; et le lien « Recharger » des brouillons, qui recharge vraiment (déployée dans le homelab le 25/12/2026)
- [ ] **V1.10** : le texte d'une réponse s'affiche sur la fiche, lu dans Gmail à l'ouverture et jamais gardé, avec trois boutons : « Oui, un entretien », « Non », « Relance »
- [ ] **V1.11** : le suivi des mails voit aussi les candidatures saisies à la main, avec un champ « E-mail du recruteur »
- [ ] **V1.12** : une réponse envoyée depuis un autre domaine (un cabinet, un logiciel de recrutement) est reconnue, si elle est dans la même conversation Gmail

## Lancer l'app en local
Le mot de passe se lit dans un fichier (en production, un secret Docker). 12 caractères au moins :

```sh
umask 077; openssl rand -hex 16 > mdp.secret; umask 022
docker run --rm -p 127.0.0.1:8080:8080 -v "$PWD":/src -w /src -e GOCACHE=/tmp/c golang:1.27.5-trixie@sha256:9e90ede802d84ae4c908cea5ebd9751386bd5c925d94e51c45b38844341e4e50 \
  go run ./cmd/candidatures -db candidatures.db -mot-de-passe mdp.secret -adresse 0.0.0.0:8080
```

Les pièces jointes vont dans un dossier `fichiers` à côté de la base (option `-fichiers` pour en choisir un autre). Puis http://localhost:8080 dans Chrome ou Firefox. Le cookie de session est `Secure` et préfixé `__Host-` : hors HTTPS, seuls les navigateurs qui traitent `localhost` comme sûr l'acceptent (Safari, non). `mdp.secret`, la base et le dossier `fichiers` ne vont jamais dans le dépôt.

## L'image Docker
Publiée sur GHCR à chaque tag `v*` par la CI : `ghcr.io/piotrgc/candidatures`. Elle part de `scratch` : le binaire, et le dossier `/data` (la base et les pièces jointes), à nobody. Le mot de passe est un secret Docker, lu dans `/run/secrets/mot_de_passe` :

```sh
docker run -d -p 127.0.0.1:8080:8080 --read-only --cap-drop ALL --security-opt no-new-privileges \
  -v candidatures-data:/data -v "$PWD/mdp.secret:/run/secrets/mot_de_passe:ro" ghcr.io/piotrgc/candidatures:v0.5.0
```

Le fichier du secret doit être lisible par nobody dans le conteneur (`chmod 644`, dans un dossier à soi seul). La page `/metrics` (Prometheus) ne s'ouvre qu'avec `-adresse-metriques` : sur son propre port, sans mot de passe, donc jamais publiée hors du réseau de Prometheus. Elle compte les requêtes par route (le motif, comme `GET /candidatures/{id}` : jamais un identifiant ni un nom d'entreprise), leur durée, le nombre de candidatures, et depuis la V1.2 celui des candidatures à relancer aujourd'hui (`candidatures_a_relancer`, pour l'alerte du homelab). Tests de l'image : `docker build -t candidatures:test . && bash scripts/test-image.sh candidatures:test`.

## Lancer les tests
Sous Linux, avec Docker, sans rien installer d'autre :

```sh
docker run --rm -v "$PWD":/src -w /src -e GOCACHE=/tmp/c golang:1.27.5-trixie@sha256:9e90ede802d84ae4c908cea5ebd9751386bd5c925d94e51c45b38844341e4e50 \
  sh -c 'go vet ./... && go test -race ./...'
```

Les tests par mutation (on casse exprès une règle, un test doit échouer), même image :

```sh
docker run --rm -v "$PWD":/src:ro -e GOCACHE=/tmp/c golang:1.27.5-trixie@sha256:9e90ede802d84ae4c908cea5ebd9751386bd5c925d94e51c45b38844341e4e50 sh /src/scripts/mutations.sh
```

Plus vite, en trois parts lancées en même temps : ajouter `-e PART=1/3`, `-e PART=2/3` et `-e PART=3/3`.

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
| `internal/pistes` | la recherche d'entreprises (V1.1) : l'annuaire officiel et La bonne alternance (V1.4, `lba.go`), le site deviné, l'adresse générique, un client HTTP protégé contre le SSRF |
| `internal/brouillons` | le mail de candidature (texte et CV) et son dépôt dans les Brouillons Gmail par IMAP ; le suivi des mails en lecture seule (V1.9, `suivi.go`) ; aucun envoi |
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

## Chercher des entreprises et préparer des brouillons (V1.1)
- **Les pistes** : l'app interroge l'API officielle des entreprises (le numérique, en Île-de-France, 3 salariés et plus, actives), devine le site de chacune à partir de son nom ou de son sigle, puis cherche une adresse générique sur ses pages contact, carrières et mentions légales. Une adresse de recrutement est préférée à une adresse de contact ; une adresse nominative (`prenom.nom`), noreply, dpo, presse ou commerciale n'est jamais gardée ; une adresse cachée aux robots (Cloudflare) n'est jamais décodée. Pas de doublon (SIREN, adresse).
- **Prudente sur le réseau** (SSRF) : HTTPS seulement, port 443, l'adresse IP vérifiée au moment de la connexion (après la résolution DNS et à chaque redirection : jamais une adresse privée, de bouclage ou de Tailscale), 3 redirections, 8 s et 1 Mio au plus par page.
- **Rapide, comme mon ancien script** (V1.3, mon choix) : 20 sites lus en même temps, un User-Agent de navigateur (Chrome), et `robots.txt` n'est plus lu. Seule l'API de l'État garde sa pause (7 appels par seconde). Une page de 25 entreprises prend moins d'une minute, et une recherche peut aller jusqu'à 20 pages.
- **Les brouillons** : un modèle de mail (objet et texte, `{entreprise}` remplacé) et un CV en PDF, réglés dans l'app (dans la base et le volume, jamais dans ce dépôt). L'app range chaque mail dans les Brouillons d'une adresse Gmail dédiée, par IMAP (`APPEND`, le dossier trouvé par son attribut `\Drafts`), avec un mot de passe d'application lu dans un secret Docker. **Elle n'envoie jamais de mail** : aucun code SMTP, et un test le vérifie. Au plus 20 brouillons par jour par défaut, réglable jusqu'à 450 (V1.3). Ils sont préparés en arrière-plan, sur une seule connexion IMAP (une seule identification, même pour 450 brouillons), et la page des pistes montre l'avancement.

## Le suivi automatique des mails (V1.9)
Éteint par défaut ; l'option `-suivre-mails` l'allume, avec le compte Gmail des brouillons (`-gmail-adresse` et son secret). Au démarrage, toutes les 15 minutes, ou par le bouton « Vérifier maintenant » de l'onglet « Chercher » :

| Ce que Gmail contient | Ce que l'app fait |
|---|---|
| un mail envoyé à l'adresse de la piste, le jour du brouillon ou après (saisie à la main : à son adresse, le jour de la saisie ou après) | la candidature passe « envoyée », au vrai jour de l'envoi |
| un autre envoi, 2 jours plus tard ou plus, sans réponse entre-temps | une relance, à son vrai jour |
| un mail reçu de cette adresse, de son domaine, ou de quelqu'un d'autre dans la même conversation (V1.12) | « Réponses à lire » sur l'accueil, l'expéditeur et l'objet sur la fiche ; la relance s'arrête |
| un avis de non-distribution | « Adresse invalide » sur la fiche ; la relance s'arrête, jusqu'à un nouvel envoi |

- **Le statut ne va jamais plus loin tout seul** : je lis le mail et je choisis « Entretien » ou « Refus ». « Relance » veut dire que le mail ne décide rien : la relance à J+10 reprend. Et « Annuler » tient : le suivi ne refait pas ce que j'annule.
- **Une seule entreprise par mail, ou aucune** (V1.12) : si un mail peut venir de deux entreprises (un envoi groupé, deux candidatures dans la même entreprise, un cabinet partagé), l'app ne le note nulle part et la page des pistes dit combien il y en a. Une réponse d'absence, ou celle d'un ami à qui j'ai transféré ma candidature, ne compte pas. L'adresse d'un logiciel de recrutement ne suffit pas : il faut la conversation.
- **Lecture seule** : les dossiers sont ouverts par `EXAMINE`, les en-têtes lus par `BODY.PEEK` (un mail non lu le reste). Un test vérifie qu'aucune autre commande ne part.
- **Le moins possible** : Gmail cherche lui-même, par adresse, par domaine ou par conversation (`X-GM-THRID`), et seulement pour les candidatures qui attendent quelque chose. L'app reçoit l'expéditeur, le destinataire, la date, l'objet et la marque « réponse automatique », **pas le texte**. Elle garde en base le dernier mail reçu par candidature. Le journal ne contient ni adresse ni objet.
- **Le texte d'une réponse** (V1.10, mon choix du 25/12/2026) : lu seulement quand j'ouvre la fiche, pour ce seul mail, retrouvé par son expéditeur et son instant d'arrivée. Il n'est gardé nulle part (ni base, ni sauvegarde, ni journal) et le mail reste « non lu » dans Gmail. Si Gmail ne répond pas en 10 secondes, la fiche s'affiche sans lui, avec les mêmes boutons.

## L'API de vigie (V1.5)
[vigie](https://github.com/PiotrGc/vigie) affiche les relances du jour dans le terminal. Il les lit ici :

- `GET /api/relances` rend `[{"entreprise":"…","date":"AAAA-MM-JJ"}]` : les candidatures à relancer aujourd'hui (la même règle que l'accueil), la plus ancienne d'abord. **Rien d'autre ne sort** : ni le poste, ni les notes, ni les contacts.
- Protégée par un jeton, envoyé dans l'en-tête `Authorization: Bearer …`, et lu dans un secret Docker (`-jeton-vigie`). Comparé en temps constant, par son empreinte SHA-256. Sans le bon jeton : 401. Sans `-jeton-vigie` : la route n'existe pas (404).
- Le jeton n'ouvre aucune autre page, et la session n'ouvre pas l'API : chacun son accès.
- Un jeton se tire au hasard : `openssl rand -hex 32` (64 caractères), rangé dans le coffre.

## La bonne alternance (V1.4)
- **Les deux sources en une recherche** (V1.6, à ma demande) : à la page 1, La bonne alternance d'abord (elle rend tout le département d'un coup), puis l'annuaire page après page. Une entreprise présente dans les deux n'est examinée qu'une fois (son SIREN), et chaque candidature garde la source qui l'a trouvée.
- **Une seconde source** : les « recruteurs » de [La bonne alternance](https://labonnealternance.apprentissage.beta.gouv.fr), des entreprises repérées par l'État comme susceptibles de recruter en alternance sans avoir publié d'offre. Une candidature spontanée y a de meilleures chances.
- **Par son API publique** (`GET /api/job/v1/search`), avec une clé gratuite (compte sur `api.apprentissage.beta.gouv.fr`, clé « production »), lue dans un secret Docker (`-lba-cle`). Un appel par métier de l'informatique (codes ROME M1805, M1806, M1810, M1802, M1801), une pause d'une seconde entre deux appels (la limite est de 60 par minute).
- **Ses recruteurs n'ont ni site ni e-mail** : ils passent par le même chemin que l'annuaire (le site deviné d'après le nom, puis une adresse générique). Essai du 17/12/2026 dans les Hauts-de-Seine : 263 entreprises, 69 pistes en une minute, plus d'une sur quatre (l'annuaire : environ une sur dix).

## Les Réglages et la navigation (V1.3)
- **Un menu** (`/reglages`), avec une page par section : Apparence, Mail de candidature (modèle, CV, brouillons par jour), Tes données (export, restauration, import de la note Obsidian).
- **Un 4e onglet, « Chercher »**, mène à la recherche d'entreprises et aux brouillons.

## La version application (V1.8)
Le même site, installable (une « PWA », Progressive Web App) : pas de second code, pas de boutique d'applications.
- **iPhone** : dans Safari, Partager, puis « Sur l'écran d'accueil ». L'app installée a sa propre session : s'y connecter une fois.
- **PC** : dans Chrome ou Edge, l'icône d'installation à droite de la barre d'adresse. Le mode d'emploi est aussi dans Réglages, « L'application ».

**Comment ça marche.** `statique/app.webmanifest` donne le nom, l'icône et l'adresse de départ. `statique/sw.js`, le service worker, ne sert qu'à montrer la page `/hors-ligne` quand le homelab ne répond pas (PC éteint, Tailscale coupé, ou erreur 502 à 504 de Caddy).

**Rien de privé sur l'appareil.** Le service worker ne garde que quatre adresses publiques : la page hors ligne, le CSS, le script et l'icône. Les tests le vérifient deux fois : ces adresses doivent s'ouvrir sans session (`application_test.go`), et le cache d'un vrai navigateur ne doit contenir qu'elles (`e2e/application.spec.js`). Les formulaires ne passent pas par lui : envoyés hors ligne, ils donnent l'erreur habituelle du navigateur.

## Limites connues
- **Le texte d'une réponse est affiché sans mise en page ni images ni pièces jointes** (V1.10) : pour un lien ou un document, ouvrir le mail dans Gmail. Un mail supprimé de Gmail ne s'affiche plus.
- **Le suivi des mails ne voit pas tout** (V1.9) : une candidature saisie à la main n'est suivie que si elle a une adresse e-mail (V1.11), et une adresse ne sert qu'à une candidature ; une réponse envoyée depuis un autre domaine n'est vue que si Gmail la range dans la même conversation (V1.12), donc pas un mail neuf d'un cabinet, ni un mail de plus de 120 jours. Une lettre d'information de l'entreprise passe, elle, pour une réponse : « Relance » la fait taire. À l'inverse, la réponse de quelqu'un que j'avais mis moi-même en copie, hors de l'entreprise, n'est pas vue.
- **Une restauration depuis l'export JSON oublie les « Relance » et les « Annuler »** du suivi : il les signalera de nouveau. La sauvegarde du homelab, elle, garde tout.
- **L'app installée n'a été testée que dans Chromium.** Les tests automatiques ne peuvent pas ouvrir de session dans WebKit, le moteur de Safari (voir `e2e/playwright.config.js`).
- **450 brouillons par jour depuis ma boîte personnelle** : l'app ne fait que les ranger, mais en envoyer des centaines par jour peut faire prendre ma boîte pour un spammeur par Google. C'est moi qui règle le plafond, et moi qui envoie.
- **Les sites ne savent pas qu'un robot les lit** (User-Agent de Chrome, `robots.txt` ignoré), mon choix du 17/12/2026.
- **Un seul utilisateur.** Le blocage après 5 mauvais mots de passe vaut pour tout le monde (voir plus haut).
- **Les pièces jointes ne sont pas dans l'export JSON**, seulement leur liste : elles sont dans la sauvegarde du volume.
- **Le CSV ne se réimporte pas** : il est fait pour être lu. Le JSON, lui, se restaure, dans une app vide.
- **Safari n'est pas dans les tests automatiques** : WebKit refuse le cookie de session (`Secure`) en HTTP, même sur `localhost`. Le « téléphone » des tests est Chromium à la taille d'un iPhone ; le vrai Safari est testé à la main, par Tailscale (HTTPS).
- **Le cookie de session est aussi envoyé aux autres ports du même hôte** (un port sépare les origines, pas les cookies) : dans le homelab, Caddy le retire avant serveur-http et Grafana.
- **L'import d'un statut au-delà d'« envoyée »** date sa réponse du jour d'envoi : la note Obsidian n'a pas cette date.
- **La recherche de pistes devine le site** à partir du nom de l'entreprise : environ une entreprise sur dix donne une adresse (beaucoup n'ont qu'un formulaire de contact, ou un nom de domaine impossible à deviner). Chaque brouillon est relu avant l'envoi.
- **Le mot de passe d'application** est déconseillé par Google en général (il préfère OAuth) : c'est le seul moyen simple pour un robot sans navigateur, et il ne sert qu'à une adresse dédiée.
