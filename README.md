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
- [ ] **V0.1** : connexion et écrans
- [ ] **V0.2** : pièces jointes
- [ ] **V0.3** : relances et bilan du samedi
- [ ] **V0.4** : thèmes et transparence réduite
- [ ] **V0.5** : image Docker et CI
- [ ] **V0.6** : dans le homelab
- [ ] **V1.0** : livraison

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

Les contrastes de la planche de design (WCAG AA) : `python3 scripts/contraste.py`.

## Organisation
| Dossier | Rôle |
|---|---|
| `cmd/candidatures` | le programme (en V0.0 : ouvre la base et affiche où on en est) |
| `internal/candidature` | les règles, sans base ni HTTP : `Jour` (une date sans heure, lue à Paris), statuts, relance, semaine |
| `internal/base` | SQLite : réglages, migrations numérotées, candidatures et historique |
| `design/planche.html` | la planche de design validée (trois maquettes, sombre et clair) |
| `scripts/` | contrastes et mutations |

## Choix
- **Des jours, pas des instants** : une candidature est envoyée un jour, pas à une heure. « Envoi + 10 jours » ne peut donc pas glisser d'un jour en traversant un changement d'heure, et « aujourd'hui » se lit toujours à Paris, même dans un conteneur en UTC.
- **SQLite en Go pur** (`modernc.org/sqlite`) : pas de cgo, donc un binaire statique pour une image `scratch`. 8 modules entrent dans le binaire, tous tirés par ce pilote.
- **La base se défend elle-même** : tables `STRICT` et contraintes `CHECK` qui répètent les règles du code, clés étrangères actives.
- **Une seule connexion** à la base : un seul utilisateur, et SQLite n'écrit qu'une chose à la fois. Aucune erreur « base verrouillée » possible.
- **Une base créée par une version plus récente est refusée**, plutôt qu'abîmée par une ancienne.
