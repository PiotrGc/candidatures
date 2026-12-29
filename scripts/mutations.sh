#!/usr/bin/env sh
# Tests de mutation à la main : on casse exprès une règle, et au moins un test doit échouer. Une mutation
# qui « survit » montre un test qui manque.
# Travaille sur une COPIE du dépôt : le dépôt monté en lecture seule n'est jamais modifié.
# Lancer depuis la racine du dépôt (image Go épinglée, la même que pour les tests) :
#   docker run --rm -v "$PWD":/src:ro -e GOCACHE=/tmp/c golang:1.27.5-trixie@sha256:9e90ede802d84ae4c908cea5ebd9751386bd5c925d94e51c45b38844341e4e50 sh /src/scripts/mutations.sh
# Plus vite, en parts qui tournent en même temps : ajouter « -e PART=1/3 » (puis 2/3 et 3/3) à trois commandes.
# Règles (kit Freelance, méthode § 6) : chaque mutation compile, change un résultat, et son motif n'apparaît
# qu'une fois dans le fichier. Le code de sortie est le nombre de mutations qui survivent ou ne compilent pas.
set -u
cp -r /src /tmp/m && cd /tmp/m || exit 1
problemes=0
numero=0
PART=${PART:-1/1}

# muter NOM FICHIER ANCIEN NOUVEAU PAQUET
muter() {
  numero=$((numero + 1))
  # Le témoin (la dernière) tourne dans chaque part : c'est lui qui prouve que le garde-fou marche.
  if [ $((numero % ${PART#*/})) -ne $((${PART%/*} - 1)) ] && [ "$1" != "témoin invalide" ]; then return; fi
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

# ---------- V0.1 : modifier, annuler, sessions, connexion, protections du site ----------
M=./internal/candidature/
F=internal/candidature/modifier.go
muter "annuler l'envoi garde les dates" $F 'c.EnvoyeeLe, c.DernierContact = Jour{}, Jour{}' '_ = Jour{}' $M
muter "annuler une relance garde son jour" $F 'c.DernierContact = contactAvant(historique[:len(historique)-1], c.EnvoyeeLe)' '_ = contactAvant(historique[:len(historique)-1], c.EnvoyeeLe)' $M
muter "contact d'avant = la relance annulée" $F 'contactAvant(historique[:len(historique)-1], c.EnvoyeeLe)' 'contactAvant(historique, c.EnvoyeeLe)' $M
muter "contact d'avant = toujours l'envoi" $F 'v == Envoyee || v == Relancee {' 'v == Envoyee {' $M
muter "annuler la création permis" $F 'if len(historique) < 2 {' 'if len(historique) < 1 {' $M
muter "historique incohérent accepté" $F 'if dernier.Vers != c.Statut || dernier.De == "" {' 'if dernier.De == "" {' $M
muter "Modifiee change aussi le statut" $F 'c.Lien, c.Lieu, c.Source, c.Notes = saisie.Lien, saisie.Lieu, saisie.Source, saisie.Notes' 'c.Lien, c.Lieu, c.Source, c.Notes, c.Statut = saisie.Lien, saisie.Lieu, saisie.Source, saisie.Notes, saisie.Statut' $M

M=./internal/base/
muter "annuler sans retirer la ligne d'historique" internal/base/candidatures.go 'DELETE FROM historique WHERE id =' 'DELETE FROM historique WHERE 0 AND id =' $M
muter "création déjà envoyée datée du jour de saisie" internal/base/candidatures.go '		le = cand.EnvoyeeLe' '		_ = cand.EnvoyeeLe' $M
muter "session encore valide à l'expiration" internal/base/sessions.go 'AND expire_le > ?' 'AND expire_le >= ?' $M
muter "la purge efface les sessions valides" internal/base/sessions.go 'WHERE expire_le <= ?' 'WHERE expire_le >= ?' $M

M=./internal/web/
F=internal/web/connexion.go
muter "blocage au 6e essai" $F 'if l.echecs >= maxEssais {' 'if l.echecs > maxEssais {' $M
muter "blocage sans durée" $F 'l.echecs, l.bloqueJusqua = 0, maintenant.Add(dureeBlocage)' 'l.echecs, l.bloqueJusqua = 0, maintenant' $M
muter "bon mot de passe accepté pendant le blocage" $F 'l.bloqueJusqua.Sub(maintenant); reste > 0 {' 'l.bloqueJusqua.Sub(maintenant); false && reste > 0 {' $M
muter "succès qui ne remet pas le compteur à zéro" $F '		l.echecs = 0' '		_ = 0' $M
muter "cookie lisible par JavaScript" $F 'HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode,' 'HttpOnly: false, Secure: true, SameSite: http.SameSiteStrictMode,' $M
muter "cookie envoyé en HTTP" $F 'HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode,' 'HttpOnly: true, Secure: false, SameSite: http.SameSiteStrictMode,' $M
muter "cookie SameSite=Lax" $F 'HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode,' 'HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode,' $M
muter "session de 31 jours" $F 'dureeSession = 30 * 24 * time.Hour' 'dureeSession = 31 * 24 * time.Hour' $M
muter "garde qui laisse passer sans session" $F 'if !a.sessionValide(r) {' 'if false && !a.sessionValide(r) {' $M
muter "déconnexion qui garde la session en base" $F 'if err := a.base.SupprimerSession(empreinteJeton(cookie.Value)); err != nil {' 'if err := error(nil); err != nil && cookie != nil {' $M
muter "mot de passe court accepté" $F 'utf8.RuneCountInString(mdp) < longueurMin' 'utf8.RuneCountInString(mdp) < 1' $M
F=internal/web/serveur.go
muter "pas de CrossOriginProtection" $F 'return entetesDeSecurite(limiterTaille(cop.Handler(mux)))' '_ = cop; return entetesDeSecurite(limiterTaille(mux))' $M
muter "CSP qui permet les scripts en ligne" $F "script-src 'self';" "script-src 'self' 'unsafe-inline';" $M
muter "pas de nosniff" $F 'h.Set("X-Content-Type-Options", "nosniff")' '_ = "nosniff"' $M
muter "corps de requête sans limite" $F 'r.Body = http.MaxBytesReader(w, r.Body, limite)' '_ = limite' $M
muter "serveur sans délai pour les en-têtes" $F 'ReadHeaderTimeout: 5 * time.Second,' 'ReadHeaderTimeout: 0,' $M
F=internal/web/pages.go
muter "modifier sans valider la saisie" $F 'err = cand.Modifiee(saisie).Valider()' 'err = nil' $M
muter "filtre de type ignoré" $F 'if typ != "" && cand.Type != typ {' 'if false && typ != "" {' $M

M=./cmd/candidatures/
muter "SIGTERM ignoré" cmd/candidatures/main.go 'os.Interrupt, syscall.SIGTERM)' 'os.Interrupt, syscall.SIGUSR1)' $M

# ---------- V0.2 : les pièces jointes ----------
M=./internal/pieces/
F=internal/pieces/pieces.go
muter "PDF sans vérifier sa signature" $F 'return bytes.HasPrefix(c, []byte("%PDF-"))' 'return len(c) > 0' $M
muter "DOCX : tout ZIP accepté" $F 'contient(z, "[Content_Types].xml") && contient(z, "word/document.xml")' 'len(z.File) > 0' $M
muter "ODT : tout type ODF accepté" $F 'lirePetit(z.File[0]) == "application/vnd.oasis.opendocument.text"' 'lirePetit(z.File[0]) != ""' $M
muter "texte avec un octet nul accepté" $F 'utf8.Valid(c) && !bytes.Contains(c, []byte{0})' 'utf8.Valid(c)' $M
muter "limite de taille doublée" $F 'case len(contenu) > TailleMax:' 'case len(contenu) > 2*TailleMax:' $M
muter "nom d'origine gardé avec son chemin" $F 'if i := strings.LastIndexAny(nom, `/\`); i >= 0 {' 'if i := strings.LastIndexAny(nom, `/\`); false && i >= 0 {' $M
muter "caractère de contrôle gardé dans le nom" $F '		if unicode.IsControl(r) {' '		if unicode.IsControl(r) && false {' $M
muter "nom rangé : longueur seule vérifiée" $F "if !(r >= 'A' && r <= 'Z' || r >= '2' && r <= '7') {" "if r == 0 {" $M
M=./internal/base/
F=internal/base/pieces.go
muter "pièce lue par une autre candidature" $F 'FROM pieces WHERE id = ? AND candidature_id = ?`,' 'FROM pieces WHERE id = ? AND ? > 0`,' $M
muter "pièce retirée par une autre candidature" $F 'DELETE FROM pieces WHERE id = ? AND candidature_id = ? RETURNING fichier' 'DELETE FROM pieces WHERE id = ? AND ? > 0 RETURNING fichier' $M
muter "Supprimer ne rend pas les fichiers" internal/base/candidatures.go 'fichiers = append(fichiers, p.Fichier)' '_ = p' $M
M=./internal/web/
muter "téléchargement ouvert dans la page" internal/web/pieces.go 'mime.FormatMediaType("attachment",' 'mime.FormatMediaType("inline",' $M
muter "fichiers jamais effacés du disque" internal/web/pieces.go 'if err := a.pieces.Effacer(f); err != nil {' 'if err := error(nil); err != nil && f != "" {' $M
muter "sorte non vérifiée" internal/web/pieces.go 'case errSorte != nil:' 'case false && errSorte != nil:' $M
muter "aucun fichier : message trompeur" internal/web/pieces.go 'case nom == "":' 'case false && nom == "":' $M
muter "envoi limité à 256 Kio" internal/web/serveur.go '		limite = tailleMaxEnvoi' '		limite = tailleMaxRequete' $M

# ---------- V0.3 : le bilan, l'accueil, l'import, l'heure d'entretien ----------
M=./internal/candidature/
F=internal/candidature/bilan.go
muter "réponse de la semaine : la dernière, pas la première" $F 'if premiere.IsZero() {' 'if true {' $M
muter "tous les entretiens comptés, pas ceux de la semaine" $F 'if p.Vers == Entretien && dansLaSemaine(p.Le) {' 'if p.Vers == Entretien {' $M
muter "fenêtre de 31 jours au lieu de 30" $F 'debut30 := j.Plus(-29)' 'debut30 := j.Plus(-30)' $M
muter "réponses futures comptées dans le taux" $F 'if !j.Avant(p.Le) {' 'if true || !j.Avant(p.Le) {' $M
muter "taux tronqué au lieu d'arrondi" $F 'return fmt.Sprintf("%d %%", (200*n+total)/(2*total))' 'return fmt.Sprintf("%d %%", 100*n/total)' $M
muter "entretien du jour oublié" $F 'd.Vers == Entretien && !d.Le.Avant(j)' 'd.Vers == Entretien && j.Avant(d.Le)' $M
muter "dernières réponses sur 30 jours" $F 'debut := j.Plus(-13)' 'debut := j.Plus(-30)' $M
muter "doublon sans le type" internal/candidature/import.go '+ "|" + string(c.Type)' '+ ""' $M
F=internal/candidature/import.go
muter "type de section ignoré" $F '			typ = typeDeSection(ligne)' '			typ = Stage; _ = ligne' $M
muter "barre échappée qui coupe la cellule" $F 'morceaux[k] = strings.TrimSpace(strings.ReplaceAll(m, remplacant, "|"))' 'morceaux[k] = strings.TrimSpace(m)' $M
muter "lien [offre](…) gardé tel quel" $F '		c.Lien = m[1]' '		_ = m' $M
muter "relancée : dernier contact = envoi" $F '			c.DernierContact = relance' '			_ = relance' $M
muter "doublon sensible aux majuscules" $F 'return strings.Join(strings.Fields(strings.ToLower(s)), " ")' 'return s' $M
muter "sous-domaine du site ignoré" $F 'hote == site || strings.HasSuffix(hote, "."+site)' 'hote == site' $M
M=./internal/base/
muter "heure acceptée hors entretien" internal/base/candidatures.go 'if heure != "" && vers != c.Entretien {' 'if false && heure != "" {' $M
muter "heure jamais écrite" internal/base/candidatures.go 'texteOuNULL(heure), maintenant' 'texteOuNULL(""), maintenant' $M
M=./internal/web/
muter "retour vers n'importe quelle adresse" internal/web/pages.go 'if r.PostFormValue("retour") == "/" {' 'if r.PostFormValue("retour") != "" {' $M
muter "heure gardée pour un autre statut" internal/web/pages.go 'if vers == c.Entretien {' 'if true {' $M
muter "pas cash le samedi" internal/web/accueil.go '	case 5: // samedi' '	case 7: // samedi' $M
muter "import qui recrée les doublons" internal/web/accueil.go '		if deja[c.Cle(cand)] {' '		if false && deja[c.Cle(cand)] {' $M

# V0.4 : les réglages, l'export et la restauration.
M=./internal/base/
F=internal/base/export.go
muter "restauration dans une base non vide" $F '	if n > 0 {' '	if n > 99 {' $M
muter "candidature restaurée sans Valider" $F '			err = cand.Valider()' '			_ = cand' $M
muter "statut de passage pas vérifié" $F '	vers, err := c.LireStatut(l.Vers)' '	vers, err := c.Statut(l.Vers), error(nil)' $M
muter "heure restaurée hors entretien" $F '		if vers != c.Entretien {' '		if vers != c.Entretien && false {' $M
muter "nom rangé pas vérifié" $F '	if !pieces.NomRangeValide(l.Fichier) {' '	if false {' $M
muter "pièce sans fichier restaurée" $F '		if !fichierPresent(l.Fichier) {' '		if false {' $M
muter "horodatage pas vérifié" $F 'time.Parse(time.RFC3339Nano, h); err != nil {' 'time.Parse(time.RFC3339Nano, h); err != nil && false {' $M
muter "identifiant 0 restauré" $F 'return 0, nil, fmt.Errorf("candidature : identifiant %d invalide", l.ID)' '_ = l.ID' $M
muter "historique incohérent restauré" $F '(len(h) == 0 || h[len(h)-1].Vers != cand.Statut)' '(len(h) == 0)' $M
muter "autre version acceptée" $F '|| e.Version < 1 || e.Version > VersionExport ||' '|| e.Version < 1 ||' $M
M=./internal/web/
F=internal/web/reglages.go
muter "valeur inconnue enregistrée" $F '	if !okM || !okT || !okA {' '	if !okM || !okT || (!okA && false) {' $M
muter "transparence toujours réduite" $F 'r.PostFormValue("transparence") == "reduite"' 'true' $M
muter "formule CSV pas neutralisée" $F 'strings.ContainsRune("=+-@\t\r", rune(s[0]))' 'strings.ContainsRune("=", rune(s[0]))' $M
muter "CSV sans BOM" $F '	tampon.WriteString("\uFEFF")' '' $M
muter "thème inconnu en base gardé" $F '	r.Theme, _ = parmi(themes, r.Theme)' '' $M
muter "restauration sans limite de 10 Mio" internal/web/serveur.go ' || r.URL.Path == "/reglages/restaurer" ||' ' ||' $M
muter "champs JSON inconnus acceptés" $F '	lecteur.DisallowUnknownFields()' '' $M
muter "texte après l'objet JSON accepté" $F 'err != nil || lecteur.More()' 'err != nil' $M

# V0.5 : la page /metrics, les types des fichiers statiques, l'option des métriques.
M=./internal/metriques/
F=internal/metriques/metriques.go
muter "adresse demandée au lieu du motif" $F '		route := r.Pattern' '		route := r.URL.Path' $M
muter "seaux non cumulés" $F '		cumul += m.seaux[i]' '		cumul = m.seaux[i]' $M
muter "tout le site sur le port des métriques" $F '	mux.HandleFunc("GET /metrics", func' '	mux.HandleFunc("/", func' $M
muter "base en panne : page vide en 200" $F '			http.Error(w, "base illisible", http.StatusInternalServerError)' '			_ = err' $M
M=./internal/web/
muter "police servie sans son type" internal/web/rendu.go '	".woff2":       "font/woff2",' '' $M
M=./cmd/candidatures/
muter "site non mesuré" cmd/candidatures/main.go '		site = m.Mesurer(site)' '		_ = m.Mesurer(site)' $M

# V0.6 : la copie de sauvegarde.
M=./internal/base/
muter "copie par-dessus un fichier" internal/base/base.go '	if _, err := os.Stat(chemin); err == nil {' '	if _, err := os.Stat(chemin); err == nil && false {' $M
M=./cmd/candidatures/
muter "copie d'une base absente" cmd/candidatures/main.go '	if _, err := os.Stat(chemin); err != nil {' '	if _, err := os.Stat(chemin); err != nil && false {' $M

# V1.1 : les pistes (SSRF, adresses), les brouillons, le plafond.
M=./internal/pistes/
F=internal/pistes/web.go
muter "adresses privées autorisées" $F ' || ip.IsPrivate() || ip.IsLoopback()' ' || ip.IsLoopback()' $M
muter "plage de Tailscale autorisée" $F '	netip.MustParsePrefix("100.64.0.0/10"),' '' $M
muter "autre port que 443 autorisé" $F 'return port == "443" && !AdresseInterdite(ip)' 'return !AdresseInterdite(ip)' $M
muter "redirection en http suivie" $F '				if req.URL.Scheme != "https" {' '				if false {' $M
muter "redirections sans limite" $F '				if len(via) > redirectsMax {' '				if len(via) > 50 {' $M
muter "page lue sans limite de taille" $F 'io.ReadAll(io.LimitReader(res.Body, tailleMax))' 'io.ReadAll(res.Body)' $M
F=internal/pistes/contact.go
muter "adresse nominative acceptée" $F '	return motifNominatif.MatchString(local)' '	return false' $M
muter "noreply et dpo acceptés" $F ' || commencePar(local, refuses) || estNominative(local) {' ' || estNominative(local) {' $M
muter "adresse d'un autre domaine acceptée" $F '	return DomaineRacine(dom) == domaine' '	return dom != ""' $M
muter "nom lu dans une adresse e-mail" $F 'texte := plat(motifAdresse.ReplaceAllString(html, " "))' 'texte := plat(html)' $M
muter "recrutement pas préféré" $F '	case commencePar(local, prioritaires):' '	case false:' $M
muter "redirection vers un autre site acceptée" internal/pistes/chercheur.go 'if err != nil || nomDuDomaine(site.Hostname()) != nomDuDomaine(domaine) ||' 'if err != nil ||' $M
muter "entreprise hors Île-de-France gardée" internal/pistes/api.go ' || !dansIDF(e.Siege.Departement) || ' ' || ' $M
M=./internal/brouillons/
F=internal/brouillons/brouillons.go
muter "en-tête injecté par l'objet" $F 'if strings.ContainsAny(objet, "\r\n") || strings.ContainsAny(de+a, "\r\n") {' 'if false {' $M
muter "dossier choisi sans \\Drafts" $F 'dossierMarque(dossiers, `\drafts`)' 'dossierMarque(dossiers, `\hasnochildren`)' $M
muter "erreur de LOGIN recopiée" $F 'return nil, errors.New("connexion IMAP refusée : vérifie l'"'"'adresse et le mot de passe d'"'"'application")' 'return nil, fmt.Errorf("connexion IMAP refusée : vérifie l'"'"'adresse et le mot de passe d'"'"'application : %w", err)' $M
M=./internal/base/
muter "brouillon proposé deux fois" internal/base/pistes.go 'WHERE p.brouillon_le IS NULL AND c.statut = '"'"'a_envoyer'"'"' ORDER' 'WHERE c.statut = '"'"'a_envoyer'"'"' ORDER' $M
muter "doublon de piste mal signalé" internal/base/candidatures.go '				return 0, ErrDoublon' '				return 0, err' $M
M=./internal/web/
F=internal/web/pistes.go
muter "plafond du jour ignoré" $F '	if restant <= 0 {' '	if restant < -99 {' $M
muter "plus de brouillons que le plafond" $F 'PistesSansBrouillon(restant); err != nil {' 'PistesSansBrouillon(1000); err != nil {' $M
muter "brouillon sans modèle ni Gmail" $F '	if len(a.manque(m)) > 0 {' '	if len(a.manque(m)) > 99 {' $M
muter "brouillon rangé deux fois" $F '		case !p.BrouillonLe.IsZero():' '		case false:' $M
muter "site relu pour une entreprise connue" $F '	if !connue {' '	if !connue || true {' $M

# ---------- V1.2 : les relances dans /metrics (l'alerte du homelab) ----------
muter "relances jamais comptées" cmd/candidatures/main.go '				n++' '				n += 0' ./cmd/candidatures/
muter "relances écrites à zéro" internal/metriques/metriques.go '"candidatures_a_relancer %d\n", aRelancer)' '"candidatures_a_relancer %d\n", 0)' ./internal/metriques/

# ---------- V1.3 : recherche rapide, 450 brouillons par jour, une seule connexion IMAP ----------
M=./internal/web/
F=internal/web/pistes.go
muter "sites lus sans limite" $F '		places <- struct{}{}' '		_ = places' $M
muter "plus de 20 pages par recherche" $F 'nombre < 1 || nombre > pagesMax {' 'nombre < 1 {' $M
muter "une boîte ouverte par brouillon" $F '	defer boite.Fermer()' '	boite.Fermer()' $M
muter "préparation lancée deux fois" $F '	if a.recherche.preparation {' '	if false {' $M
M=./internal/base/
muter "plafond au-delà de 450 accepté" internal/base/migrations/0007_plafond_450.sql 'BETWEEN 1 AND 450' 'BETWEEN 1 AND 4500' $M
M=./internal/brouillons/
muter "nouvelle identification à chaque brouillon" internal/brouillons/brouillons.go '`\drafts`); b.dossier == "" {' '`\drafts`); b.dossier == "x" {' $M
M=./internal/pistes/
muter "User-Agent d'un robot" internal/pistes/web.go '	req.Header.Set("User-Agent", Agent)' '	req.Header.Set("User-Agent", "robot")' $M
M=./internal/web/ # le témoin teste le paquet de pages.go

# ---------- V1.4 : La bonne alternance ----------
M=./internal/pistes/
F=internal/pistes/lba.go
muter "clé de LBA non envoyée" internal/pistes/web.go '		req.Header.Set("Authorization", "Bearer "+jeton)' '		_ = jeton' $M
muter "un seul métier interrogé" $F '	for _, rome := range romesLBA {' '	for _, rome := range romesLBA[:1] {' $M
muter "doublons de LBA gardés" $F 'strings.Trim(l.Siret, "0123456789") != "" || vus[l.Siret[:9]] {' 'strings.Trim(l.Siret, "0123456789") != "" {' $M
muter "recruteur hors d'Île-de-France gardé" $F '			if m == nil || !dansIDF(m[1][:2]) {' '			if m == nil {' $M
muter "clé refusée mal dite" $F '		case statut == http.StatusUnauthorized || statut == http.StatusForbidden:' '		case false:' $M
M=./internal/web/
# V1.6 : les deux sources en une recherche, La bonne alternance à la page 1 seulement.
muter "LBA relancée à chaque page" internal/web/pistes.go '	if premiere == 1 && a.cleLBA != "" {' '	if a.cleLBA != "" {' $M
muter "LBA appelée sans clé" internal/web/pistes.go '	if premiere == 1 && a.cleLBA != "" {' '	if premiere == 1 {' $M
muter "source notée Annuaire pour LBA" internal/web/pistes.go '!a.examiner(ctx, es, "La bonne alternance")' '!a.examiner(ctx, es, "Recherche d'"'"'entreprises")' $M
# V1.7.2 : la page reproposée après un arrêt, et le délai de 40 minutes.
muter "page non finie sautée" internal/web/pistes.go '!a.examiner(ctx, es, "Recherche d'"'"'entreprises") {' '!a.examiner(ctx, es, "Recherche d'"'"'entreprises") && false {' $M
muter "délai de la recherche changé" internal/web/pistes.go '40*time.Minute)' '41*time.Minute)' $M
M=./cmd/candidatures/
muter "clé avec des espaces acceptée" cmd/candidatures/main.go 'len(cle) > 4096 || strings.ContainsAny(cle, " \t\r\n") {' 'len(cle) > 4096 {' $M
M=./internal/web/ # le témoin teste le paquet de pages.go

# ---------- V1.5 : l'API de vigie ----------
M=./internal/web/
F=internal/web/api.go
muter "API ouverte sans jeton configuré" $F '	if a.empreinteVigie == ([32]byte{}) {' '	if false {' $M
# « if _ = x; … » : x reste utilisé (sinon Go refuse de compiler) mais n'est plus testé.
muter "jeton de vigie non vérifié" $F '	if !ok || subtle.ConstantTimeCompare(empreinte[:], a.empreinteVigie[:]) != 1 {' '	if _ = subtle.ConstantTimeCompare(empreinte[:], a.empreinteVigie[:]); !ok {' $M
muter "schéma Bearer non exigé" $F '	if !ok || subtle' '	if _ = ok; subtle' $M
muter "toutes les candidatures rendues" $F '		if cand.ARelancer(jour, c.DelaiRelance) {' '		if true {' $M
muter "liste vide écrite null" $F '	sortie := []relance{}' '	var sortie []relance' $M
muter "réponse gardée en cache" $F '	w.Header().Set("Cache-Control", "no-store")' '	w.Header().Set("Cache-Control", "max-age=60")' $M
muter "date du jour au lieu de la relance" $F 'Date: le.String()' 'Date: jour.String() + le.String()[:0]' $M
muter "plus récente d'abord" $F 'return aRelancer[i].DernierContact.Avant(aRelancer[k].DernierContact)' 'return aRelancer[k].DernierContact.Avant(aRelancer[i].DernierContact)' $M

# V1.8 : la version application.
F=internal/web/application.go
muter "service worker sans droit de demander les pages" $F '	w.Header().Set("Content-Security-Policy", politiqueServiceWorker)' '	_ = politiqueServiceWorker' ./internal/web/
muter "service worker gardé en cache" $F '	w.Header().Set("Cache-Control", "no-cache")' '	w.Header().Set("Cache-Control", "max-age=86400")' ./internal/web/
muter "version sans l'apparence" $F '	fmt.Fprintf(h, "%+v", a.apparence())' '	fmt.Fprintf(h, "%+v", "")' ./internal/web/
muter "page privée gardée sur l'appareil" internal/web/statique/sw.js "'/statique/icone.svg']" "'/candidatures']" ./internal/web/

# ---------- V1.9 : le suivi automatique des mails, en lecture seule ----------
M=./internal/brouillons/
F=internal/brouillons/suivi.go
muter "dossier ouvert en écriture" $F 's.commande("EXAMINE "' 's.commande("SELECT "' $M
muter "mails marqués comme lus" $F '"BODY.PEEK[HEADER.FIELDS ("' '"BODY[HEADER.FIELDS ("' $M
muter "accusé automatique pris pour une réponse" $F 'auto != "" && auto != "no" {' 'auto == "x" {' $M
muter "tout @gmail.com cherché" $F 'if domaineDans(adresse, fournisseurs) || ' 'if ' $M
muter "retard pris pour un échec" $F '"(Delay)") {' '"(jamais)") {' $M
muter "faux avis de non-distribution cru" $F 'len(de) != 1 || !strings.EqualFold(de[0], avisGmail) {' 'len(de) != 1 {' $M
muter "en-tête Bcc oublié" $F '[]string{"To", "Cc", "Bcc"}' '[]string{"To", "Cc"}' $M
muter "refus de Gmail recopié dans le journal" $F 'if errors.As(err, &refus) {' 'if errors.As(err, &refus) && false {' $M
muter "réponse d'Outlook perdue" $F '(&mail.AddressParser{WordDecoder: &decodeur})' '(&mail.AddressParser{})' $M
M=./internal/web/
F=internal/web/suivi.go
muter "« Annuler » refait par le suivi" $F 'return !le.After(s.EnvoisApres) })' 'return false })' $M
muter "envoi d'avant le brouillon compté" $F 'return !c.JourDe(le).Avant(s.Depuis) })' 'return true })' $M
muter "vieil échec gardé après un renvoi" $F '	if s.Echec && renvoye(s.VuJusquau) {' '	if false {' $M
muter "correction comptée comme relance" $F '	ecartRelance = 2' '	ecartRelance = 1' $M
muter "conversation comptée comme relance" $F 'premier != nil && !le.Before(premier.Le) {' 'premier != nil && false {' $M
muter "mail déjà vu signalé" $F 'r.Le.After(s.VuJusquau) && !(' '!(' $M
muter "statut d'avant la lecture de Gmail" $F '	if suivies, err = a.base.ASuivre(); err != nil {' '	if _, err = a.base.ASuivre(); err != nil {' $M
muter "une erreur arrête les autres" $F '			etat.Rates++' '			return etat, err' $M
muter "annulation pas notée" internal/base/candidatures.go '	if avant.Statut == c.Envoyee || avant.Statut == c.Relancee {' '	if false {' $M
muter "candidature refusée encore suivie" internal/base/courriers.go "IN ('envoyee', 'relancee') OR" "IN ('envoyee', 'relancee', 'refus') OR" $M
muter "mail vu encore signalé" internal/base/candidatures.go "AND sorte <> 'vu')" ')' $M
muter "relance malgré une réponse" internal/candidature/candidature.go ' || c.ReponseALire() {' ' {' $M
muter "« Recharger » vise une ancre" internal/web/gabarits/pistes.html 'sur {{.Recherche.APreparer}}. <a href="/pistes" data-recharger>' 'sur {{.Recherche.APreparer}}. <a href="/pistes#brouillons">' $M

# ---------- V1.10 : le texte d'une réponse, lu à l'ouverture de la fiche ----------
F=internal/brouillons/texte.go
muter "texte d'un autre mail affiché" $F ' && arrivee.Equal(le)' '' ./internal/brouillons/
muter "ouvrir la fiche marque le mail comme lu" $F '"BODY.PEEK[]<0.%d>"' '"BODY[]<0.%d>"' ./internal/brouillons/
muter "pièce jointe prise pour le mail" $F 'if jointe || genre' 'if jointe && false || genre' ./internal/brouillons/
muter "version HTML oubliée" $F 'strings.TrimSpace(simple) == ""; {' 'simple == ""; {' ./internal/brouillons/
muter "texte demandé pour une adresse invalide" internal/web/suivi.go 'if m == nil || m.Echec ||' 'if m == nil ||' $M

# ---------- V1.11 : suivre aussi une candidature saisie à la main ----------
M=./internal/web/
muter "deux candidatures, une adresse" internal/base/candidatures.go 'if err == nil && prise {' 'if err == nil && prise && false {' ./internal/base/
muter "sa propre adresse est prise" internal/base/candidatures.go 'COLLATE NOCASE AND id <> ?2)' 'COLLATE NOCASE AND id <> -?2)' ./internal/base/
muter "piste d'une entreprise déjà saisie" internal/base/candidatures.go 'if p != nil && adresseLibre(tx, p.Adresse, 0) != nil {' 'if false {' ./internal/base/
muter "annulations perdues par la migration" internal/base/migrations/0009_adresse.sql 'UPDATE candidatures SET suivi_apres = (SELECT suivi_apres' 'UPDATE candidatures SET suivi_apres = (SELECT NULL' ./internal/base/
muter "adresse perdue à la restauration" internal/base/export.go 'l.Notes, l.Adresse, l.Statut, l.EnvoyeeLe' 'l.Notes, "", l.Statut, l.EnvoyeeLe' ./internal/base/
muter "envoi d'avant la saisie compté" internal/base/courriers.go 's.Depuis = c.JourDe(saisie)' '_ = saisie' $M
muter "candidature sans adresse demandée" internal/base/courriers.go "coalesce(p.adresse, d.adresse) <> '' AND" '' $M
muter "plusieurs adresses acceptées" internal/candidature/candidature.go '!motifAdresse.MatchString(c.Adresse)' 'false' ./internal/candidature/
muter "adresse redemandée pour une piste" internal/web/pages.go 'fe.Piste = aPiste' 'fe.Piste = false' $M

# ---------- V1.12 : une réponse venue d'un autre domaine ----------
F=internal/brouillons/suivi.go
muter "conversation pas cherchée" $F '		criteres = append(criteres, "X-GM-THRID "+fil)' '		_ = fil' ./internal/brouillons/
muter "conversation cherchée mais pas comptée" $F 'attribuer(parDomaine[domaine], fils[m.fil])' 'attribuer(parDomaine[domaine], nil)' ./internal/brouillons/
muter "deux entreprises possibles, la première gagne" $F 'if len(possibles) != 1 {' 'if len(possibles) == 0 {' ./internal/brouillons/
muter "la conversation ne départage pas un domaine" $F '} else if len(conversation) > 0 {' '} else if false {' ./internal/brouillons/
muter "mail ambigu passé sous silence" $F '			r.Ambigus++' '			_ = a' ./internal/brouillons/
muter "ami ajouté pris pour l'entreprise" $F 'return e.a == de || d != "" && d == domaine' 'return false' ./internal/brouillons/
muter "cabinet à qui j'ai répondu perdu" $F ' || !e.le.Before(premier[cle]) {' ' {' ./internal/brouillons/
muter "transferts pas relus" $F 'if critere := "X-GM-THRID " + m.fil; len(fils[m.fil]) > 0' 'if critere := "X-GM-THRID " + m.fil; false && len(fils[m.fil]) > 0' ./internal/brouillons/
muter "collègue d'une entreprise écartée pris pour l'autre" $F 'return e.a == de || d != "" && d == domaine' 'return e.a == de' ./internal/brouillons/
muter "mon autre adresse prise pour une réponse" $F '			moi[strings.ToLower(a)] = true' '			_ = a' ./internal/brouillons/
muter "collègue du cabinet perdu" $F 'cmp.Or(domaine, de)' 'cmp.Or(de, domaine)' ./internal/brouillons/
muter "réponse à l'autre destinataire prise pour l'entreprise" $F '				autre = true' '				autre = false' ./internal/brouillons/
muter "moi en copie compté comme quelqu'un d'autre" $F ' || moi[e.a] || ' ' || ' ./internal/brouillons/
muter "collègue de l'entreprise en copie compté comme quelqu'un d'autre" $F ' || d != "" && d == domainePropre(a)' '' ./internal/brouillons/
muter "retard de Gmail pris pour une réponse" $F ' || strings.EqualFold(de[0], avisGmail) || automatique(h) {' ' || automatique(h) {' ./internal/brouillons/
muter "absence sans en-tête prise pour une réponse" $F 'strings.HasPrefix(objet, debut)' 'strings.HasPrefix(objet, "x"+debut)' ./internal/brouillons/
muter "X-Autoreply ignoré" $F 'h.Get("X-Autoreply") != "" || ' '' ./internal/brouillons/
muter "Precedence ignoré" $F ' || strings.EqualFold(strings.TrimSpace(h.Get("Precedence")), "auto_reply")' '' ./internal/brouillons/
muter "adresse d'un logiciel crue seule" $F 'ok && !domaineDans(de, logiciels) {' 'ok {' ./internal/brouillons/
muter "recherche sans réponse acceptée" $F '	if !repondu {' '	if !repondu && false {' ./internal/brouillons/
muter "lecture sans réponse acceptée" $F '		if lus == 0 {' '		if false {' ./internal/brouillons/
muter "mail trouvé deux fois compté deux fois" $F 'slices.Chunk(slices.Compact(uids), parLecture)' 'slices.Chunk(uids, parLecture)' ./internal/brouillons/
muter "conversations absentes passées sous silence" $F 'r.SansConversation = len(r.Envoyes) > 0 && len(fils) == 0' 'r.SansConversation = false' ./internal/brouillons/
muter "mails ambigus pas affichés" internal/web/suivi.go 'etat.Ambigus, etat.SansConversation = releve.Ambigus, releve.SansConversation' '' ./internal/web/

# Le témoin : une mutation invalide exprès. Elle doit sortir « NE COMPILE PAS » ; sinon le garde-fou est cassé.
echo "(témoin, attendu : NE COMPILE PAS)"
avant=$problemes
muter "témoin invalide" internal/web/pages.go 'func (a *App) aujourdhui() c.Jour {' 'func (a *App) aujourdhui() c.Jour { ce n est pas du Go' $M
if [ "$problemes" -eq "$((avant + 1))" ]; then problemes=$avant; else echo "LE GARDE-FOU NE MARCHE PAS"; problemes=$((problemes + 1)); fi

echo
echo "$problemes problème(s)."
exit "$problemes"
