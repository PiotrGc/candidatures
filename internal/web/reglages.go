// Les réglages (V0.4) : l'apparence (mode, thème, accent, « réduire la transparence »), l'export des données
// en JSON et en CSV, et la restauration d'un export dans une app vide.
// Utilisé par : serveur.go (les routes /reglages, /export.json, /export.csv), rendu.go (a.apparence, posée
// sur chaque page). Les données sont lues et écrites par internal/base (reglages.go, export.go).
package web

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"

	"github.com/PiotrGc/candidatures/internal/base"
	c "github.com/PiotrGc/candidatures/internal/candidature"
	"github.com/PiotrGc/candidatures/internal/pieces"
)

// Les choix proposés. Chaque thème et chaque accent a son bloc de couleurs dans statique/app.css, vérifié en
// AA par scripts/contraste.py, croisé avec tous les autres ; TestThemesDansLeCSS vérifie que les deux listes
// (ici et dans le CSS) sont les mêmes. Le premier de chaque liste est le défaut.
var (
	modes   = []choix{{"appareil", "Appareil", false}, {"sombre", "Sombre", false}, {"clair", "Clair", false}}
	themes  = []choix{{"nuit", "Nuit", false}, {"ardoise", "Ardoise", false}, {"sable", "Sable", false}}
	accents = []choix{{"bleu", "Bleu Nuit", false}, {"petrole", "Pétrole", false}, {"prune", "Prune", false}, {"cuivre", "Cuivre", false}}
)

// parmi rend v s'il est dans la liste, sinon le premier choix (le défaut).
func parmi(liste []choix, v string) (string, bool) {
	for _, ch := range liste {
		if ch.Valeur == v {
			return v, true
		}
	}
	return liste[0].Valeur, false
}

// cocher rend une copie de la liste, avec v coché.
func cocher(liste []choix, v string) []choix {
	copie := make([]choix, len(liste))
	for i, ch := range liste {
		copie[i] = choix{ch.Valeur, ch.Libelle, ch.Valeur == v}
	}
	return copie
}

// apparence rend les réglages à poser sur la page. Une valeur que l'app ne connaît plus (un thème retiré
// dans une version suivante) revient au défaut. Si la base ne répond pas, les défauts : une page d'erreur
// doit pouvoir s'afficher même quand la base est en panne.
func (a *App) apparence() base.Reglages {
	r, err := a.base.LireReglages()
	if err != nil {
		log.Printf("lecture des réglages : %v", err)
	}
	r.Mode, _ = parmi(modes, r.Mode)
	r.Theme, _ = parmi(themes, r.Theme)
	r.Accent, _ = parmi(accents, r.Accent)
	return r
}

// pageReglages : les données de la page Réglages.
type pageReglages struct {
	Titre                       string
	Section                     string // V1.3 : "" (le menu), "apparence", "mail" ou "donnees"
	Modes, Themes, Accents      []choix
	TransparenceReduite         bool
	Message, ErreurRestauration string
	// Le modèle de mail (V1.1) : son texte, le plafond, le nom du CV, l'adresse Gmail (affichée seulement).
	Modele       base.Modele
	GmailAdresse string
	ErreurModele string
}

func (a *App) donneesReglages() pageReglages {
	r := a.apparence()
	m, err := a.base.LireModele()
	if err != nil {
		log.Printf("lecture du modèle de mail : %v", err)
	}
	return pageReglages{Titre: "Réglages", Modes: cocher(modes, r.Mode), Themes: cocher(themes, r.Theme),
		Accents: cocher(accents, r.Accent), TransparenceReduite: r.TransparenceReduite, Modele: m, GmailAdresse: a.gmail.Adresse}
}

// sections : les pages des Réglages (V1.3) et leur titre.
var sections = map[string]string{"apparence": "Apparence", "mail": "Mail de candidature", "donnees": "Tes données", "application": "L'application"}

// reglagesDe : les données de la page d'une section ("" : le menu).
func (a *App) reglagesDe(section string) pageReglages {
	p := a.donneesReglages()
	p.Section = section
	if t, ok := sections[section]; ok {
		p.Titre = t
	}
	return p
}

// pageDesReglages : GET /reglages, le menu.
func (a *App) pageDesReglages(w http.ResponseWriter, r *http.Request) {
	a.rendre(w, http.StatusOK, "reglages", a.reglagesDe(""))
}

// sectionDesReglages : GET /reglages/{section}.
func (a *App) sectionDesReglages(w http.ResponseWriter, r *http.Request) {
	section := r.PathValue("section")
	if _, ok := sections[section]; !ok {
		a.introuvable(w, r)
		return
	}
	a.rendre(w, http.StatusOK, "reglages", a.reglagesDe(section))
}

// enregistrerReglages : POST /reglages. Une valeur inconnue (formulaire bricolé) est refusée, pas remplacée
// en silence par le défaut.
func (a *App) enregistrerReglages(w http.ResponseWriter, r *http.Request) {
	mode, okM := parmi(modes, r.PostFormValue("mode"))
	theme, okT := parmi(themes, r.PostFormValue("theme"))
	accent, okA := parmi(accents, r.PostFormValue("accent"))
	if !okM || !okT || !okA {
		a.erreur(w, http.StatusBadRequest, "Réglage inconnu", "Ce choix n'existe pas. Recharge la page Réglages et recommence.")
		return
	}
	reglages := base.Reglages{Mode: mode, Theme: theme, Accent: accent,
		TransparenceReduite: r.PostFormValue("transparence") == "reduite"}
	if err := a.base.EnregistrerReglages(reglages); err != nil {
		a.erreurInterne(w, err)
		return
	}
	http.Redirect(w, r, "/reglages/apparence", http.StatusSeeOther)
}

// nomExport : « candidatures-2026-12-08.json ». Le jour de Paris, comme partout dans l'app.
func (a *App) nomExport(extension string) string {
	return fmt.Sprintf("candidatures-%s.%s", c.JourDe(a.maintenant()), extension)
}

// envoyerFichier envoie contenu en téléchargement, avec le type fixé par l'app.
func envoyerFichier(w http.ResponseWriter, nom, typ string, contenu []byte) {
	w.Header().Set("Content-Type", typ)
	w.Header().Set("Content-Disposition", `attachment; filename="`+nom+`"`) // nom fait par l'app : ASCII sûr
	w.Header().Set("Cache-Control", "no-store")                             // des données perso : pas de copie en cache
	// nosemgrep: go.lang.security.audit.xss.no-direct-write-to-responsewriter.no-direct-write-to-responsewriter -- téléchargement (attachment), type fixé par l'app
	w.Write(contenu)
}

// exporterJSON : GET /export.json. Tout, ligne par ligne, tel qu'en base (base.Export).
func (a *App) exporterJSON(w http.ResponseWriter, r *http.Request) {
	e, err := a.base.Exporter()
	if err != nil {
		a.erreurInterne(w, err)
		return
	}
	contenu, err := json.MarshalIndent(e, "", "  ")
	if err != nil {
		a.erreurInterne(w, err)
		return
	}
	envoyerFichier(w, a.nomExport("json"), "application/json; charset=utf-8", append(contenu, '\n'))
}

// colonnesCSV : une ligne par candidature, son état d'aujourd'hui. L'historique et les pièces sont dans le JSON.
var colonnesCSV = []string{"id", "entreprise", "poste", "type", "statut", "envoyee_le", "dernier_contact_le",
	"relance_le", "source", "lieu", "lien", "notes"}

// exporterCSV : GET /export.csv, pour un tableur. Point-virgule comme séparateur et une marque UTF-8 (BOM) au
// début : c'est ce qu'attend Excel en français pour couper les colonnes et lire les accents ; LibreOffice
// les comprend aussi.
func (a *App) exporterCSV(w http.ResponseWriter, r *http.Request) {
	cs, err := a.base.Lister()
	if err != nil {
		a.erreurInterne(w, err)
		return
	}
	var tampon bytes.Buffer
	tampon.WriteString("\uFEFF")
	ecrivain := csv.NewWriter(&tampon)
	ecrivain.Comma = ';'
	ecrivain.Write(colonnesCSV)
	for _, cand := range cs {
		relance := ""
		if j, ok := cand.RelanceLe(c.DelaiRelance); ok {
			relance = j.String()
		}
		ligne := []string{fmt.Sprint(cand.ID), cand.Entreprise, cand.Poste, string(cand.Type), cand.Statut.Libelle(),
			jourOuVide(cand.EnvoyeeLe), jourOuVide(cand.DernierContact), relance, cand.Source, cand.Lieu, cand.Lien, cand.Notes}
		for i := range ligne {
			ligne[i] = celluleSure(ligne[i])
		}
		ecrivain.Write(ligne)
	}
	ecrivain.Flush()
	if err := ecrivain.Error(); err != nil {
		a.erreurInterne(w, err)
		return
	}
	envoyerFichier(w, a.nomExport("csv"), "text/csv; charset=utf-8", tampon.Bytes())
}

func jourOuVide(j c.Jour) string {
	if j.IsZero() {
		return ""
	}
	return j.String()
}

// celluleSure : une cellule qui commence par = + - @ (ou une tabulation, un retour) serait lue comme une
// FORMULE par le tableur : « =HYPERLINK(…) » dans un nom d'entreprise copié d'une offre piégée s'exécuterait
// à l'ouverture (« injection CSV », OWASP). Une apostrophe devant en fait du texte.
func celluleSure(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// restaurer : POST /reglages/restaurer (multipart/form-data, le fichier JSON dans « fichier »). Seulement
// dans une app vide (base.Restaurer). Le corps a droit à 10 Mio, comme une pièce jointe (limiterTaille).
func (a *App) restaurer(w http.ResponseWriter, r *http.Request) {
	allongerDelais(w, delaiEnvoi)
	_, nom, contenu, err := lireEnvoi(r)
	var tropGros *http.MaxBytesError
	refus := func(statut int, message string) {
		p := a.reglagesDe("donnees")
		p.ErreurRestauration = message
		a.rendre(w, statut, "reglages", p)
	}
	switch {
	case errors.As(err, &tropGros) || len(contenu) > pieces.TailleMax:
		refus(http.StatusRequestEntityTooLarge, "Ce fichier dépasse 10 Mo : ce n'est pas un export de l'app.")
		return
	case err != nil:
		refus(http.StatusBadRequest, "Le fichier n'est pas arrivé en entier. Réessaie.")
		return
	case nom == "":
		refus(http.StatusUnprocessableEntity, "Choisis le fichier .json d'un export.")
		return
	}
	var e base.Export
	lecteur := json.NewDecoder(bytes.NewReader(contenu))
	lecteur.DisallowUnknownFields() // un champ inconnu : ce n'est pas notre format, ou il a été modifié
	// More() après le premier objet : du texte en plus (un fichier collé à un autre) est refusé aussi.
	if err := lecteur.Decode(&e); err != nil || lecteur.More() {
		refus(http.StatusUnprocessableEntity, "Ce fichier n'est pas un export JSON de l'app.")
		return
	}
	n, sansFichier, err := a.base.Restaurer(e, a.fichierPresent)
	switch {
	case errors.Is(err, base.ErrPasUnExport), errors.Is(err, base.ErrBaseNonVide):
		refus(http.StatusUnprocessableEntity, phrase(err))
		return
	case err != nil:
		// Une ligne refusée par les règles : le détail aide à corriger le fichier, et ne dit rien de la machine.
		log.Printf("restauration refusée : %v", err)
		refus(http.StatusUnprocessableEntity, "Rien n'a été restauré : une ligne du fichier est invalide ("+raccourcir(err.Error(), 200)+").")
		return
	}
	p := a.reglagesDe("donnees")
	p.Message = fmt.Sprintf("%d candidature(s) restaurée(s).", n)
	if len(sansFichier) > 0 {
		p.Message += fmt.Sprintf(" %d pièce(s) jointe(s) laissée(s) de côté, leur fichier n'étant pas sur le disque : %s.",
			len(sansFichier), raccourcir(strings.Join(sansFichier, ", "), 500))
	}
	a.rendre(w, http.StatusOK, "reglages", p)
}

// raccourcir coupe s à n caractères au plus (une valeur venue du fichier peut être très longue).
func raccourcir(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// fichierPresent : le fichier rangé nom est-il sur le disque ? (Le nom a déjà été vérifié par base.Restaurer.)
func (a *App) fichierPresent(nom string) bool {
	f, err := a.pieces.Ouvrir(nom)
	if err != nil {
		return false
	}
	f.Close()
	return true
}
