#!/usr/bin/env sh
# Tests de mutation à la main : on casse exprès une règle, et au moins un test doit échouer. Une mutation
# qui « survit » montre un test qui manque.
# Travaille sur une COPIE du dépôt : le dépôt monté en lecture seule n'est jamais modifié.
# Lancer depuis la racine du dépôt (image Go épinglée, la même que pour les tests) :
#   docker run --rm -v "$PWD":/src:ro -e GOCACHE=/tmp/c golang:1.27.4-trixie@sha256:0265811751813d84b20ece57dc7af6c2f9832595c5e8dc3d138f05aca9f9bf28 sh /src/scripts/mutations.sh
# Règles (kit Freelance, méthode § 6) : chaque mutation compile, change un résultat, et son motif n'apparaît
# qu'une fois dans le fichier. Le code de sortie est le nombre de mutations qui survivent ou ne compilent pas.
set -u
cp -r /src /tmp/m && cd /tmp/m || exit 1
problemes=0

# muter NOM FICHIER ANCIEN NOUVEAU PAQUET
muter() {
  cp "$2" "$2.orig"
  n=$(grep -cF "$3" "$2")
  if [ "$n" != "1" ]; then echo "MOTIF INTROUVABLE ($n fois) : $1"; problemes=$((problemes + 1)); return; fi
  # Remplacement littéral, sans regex : les motifs passent par l'environnement (awk -v interpréterait les \).
  A="$3" B="$4" awk '{ a = ENVIRON["A"]; b = ENVIRON["B"]; i = index($0, a); if (i) $0 = substr($0, 1, i-1) b substr($0, i+length(a)); print }' "$2.orig" > "$2"
  if cmp -s "$2" "$2.orig"; then echo "PAS APPLIQUÉE : $1"; problemes=$((problemes + 1)); mv "$2.orig" "$2"; return; fi
  # Une mutation qui ne compile pas ne prouve rien : signalée, pas comptée comme détectée.
  if ! go test -count=1 -run '^$' "$5" >/dev/null 2>&1; then
    echo "NE COMPILE PAS : $1"; problemes=$((problemes + 1))
  elif go test -count=1 "$5" >/dev/null 2>&1; then
    echo "SURVIT     : $1"; problemes=$((problemes + 1))
  else
    echo "DÉTECTÉE   : $1"
  fi
  mv "$2.orig" "$2"
}

M=./internal/candidature/
F=internal/candidature/jour.go
muter "semaine qui commence le dimanche" $F '(int(d.temps().Weekday()) + 6) % 7' 'int(d.temps().Weekday())' $M
muter "jour lu en UTC, pas à Paris" $F 't.In(Paris).Date()' 't.UTC().Date()' $M
muter "année 0 acceptée" $F ' || t.Year() < 1' '' $M

F=internal/candidature/candidature.go
muter "pas de seconde relance" $F 'Relancee:  {Relancee, Entretien, Refus, Accepte},' 'Relancee:  {Entretien, Refus, Accepte},' $M
muter "refus sans envoi" $F 'AEnvoyer:  {Envoyee},' 'AEnvoyer:  {Envoyee, Refus},' $M
muter "passage daté avant le dernier contact" $F '!c.DernierContact.IsZero() && le.Avant(c.DernierContact)' 'false' $M
muter "relance sans nouveau contact" $F '		c.DernierContact = le' '		_ = le' $M
muter "relance un jour trop tard" $F 'return ok && !aujourdhui.Avant(le)' 'return ok && le.Avant(aujourdhui)' $M
muter "plus de relance après une relance" $F '(c.Statut != Envoyee && c.Statut != Relancee)' '(c.Statut != Envoyee)' $M
muter "semaine de 8 jours" $F 'dimanche := lundi.Plus(6)' 'dimanche := lundi.Plus(7)' $M
muter "lien javascript: accepté" $F '(u.Scheme != "http" && u.Scheme != "https")' '(u.Scheme == "")' $M
muter "caractère de contrôle dans les notes" $F 'if unicode.IsControl(r) && r != '"'"'\n'"'"' && r != '"'"'\r'"'"' && r != '"'"'\t'"'"' {' 'if unicode.IsControl(r) && false {' $M
muter "contact avant l'envoi accepté" $F '(c.EnvoyeeLe.IsZero() || c.DernierContact.Avant(c.EnvoyeeLe))' '(c.EnvoyeeLe.IsZero())' $M

M=./internal/base/
muter "clés étrangères coupées" internal/base/base.go '&_pragma=foreign_keys(1)' '' $M
muter "migration rejouée sur une base à jour" internal/base/base.go 'if m.numero <= v {' 'if m.numero < v {' $M
muter "base trop récente acceptée" internal/base/base.go 'if v > len(migrations) {' 'if false {' $M
muter "Creer sans Valider" internal/base/candidatures.go 'if err := cand.Valider(); err != nil {' 'if err := cand.Valider(); false && err != nil {' $M
muter "historique sans l'ancien statut" internal/base/candidatures.go 'id, string(avant.Statut), string(vers)' 'id, string(vers), string(vers)' $M
muter "statut écrit sans passer par Passer" internal/base/candidatures.go 'apres, err := avant.Passer(vers, le)' 'apres, err := avant, error(nil); apres.Statut = vers' $M

echo
echo "$problemes problème(s)."
exit "$problemes"
