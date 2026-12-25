// Les écrans de la V0.3 : l'accueil (« Aujourd'hui »), le bilan de la semaine et l'import du tableau Obsidian.
// Utilisé par : serveur.go (les routes /, /bilan, /importer). Les calculs sont dans internal/candidature
// (FaireBilan, EntretiensAVenir, LireTableau…) ; ici, on les met en mots et en pages.
package web

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	c "github.com/PiotrGc/candidatures/internal/candidature"
)

// ---------- Les mots ----------

var nomsJours = [...]string{"lundi", "mardi", "mercredi", "jeudi", "vendredi", "samedi", "dimanche"}

// enLettres : les petits nombres en toutes lettres, au féminin (« une candidature »).
var enLettres = [...]string{"zéro", "une", "deux", "trois", "quatre", "cinq"}

// dateJour : « mardi 8 décembre » (sans l'année : pour ce qui arrive dans les jours qui viennent).
func dateJour(j c.Jour) string {
	_, m, d := j.Date()
	jour := fmt.Sprint(d)
	if d == 1 {
		jour = "1er"
	}
	return fmt.Sprintf("%s %s %s", nomsJours[j.RangSemaine()], jour, nomsMois[m-1])
}

// heureLisible : « , 14 h 30 » à ajouter après une date, ou rien s'il n'y a pas d'heure. « 09:00 » donne « 9 h ».
func heureLisible(h string) string {
	t, err := time.Parse("15:04", h)
	if err != nil { // vide (pas d'heure) ou illisible
		return ""
	}
	if t.Minute() == 0 {
		return fmt.Sprintf(", %d h", t.Hour())
	}
	return fmt.Sprintf(", %d h %02d", t.Hour(), t.Minute())
}

// semaineLisible : « du 30 novembre au 6 décembre 2026 », ou « du 7 au 13 décembre 2026 » dans le même mois.
func semaineLisible(lundi, dimanche c.Jour) string {
	_, m1, d1 := lundi.Date()
	a, m2, d2 := dimanche.Date()
	if m1 == m2 {
		return fmt.Sprintf("du %d au %d %s %d", d1, d2, nomsMois[m2-1], a)
	}
	return fmt.Sprintf("du %d %s au %d %s %d", d1, nomsMois[m1-1], d2, nomsMois[m2-1], a)
}

// joursDepuis : le nombre de jours de a jusqu'à b (b après a). Midi UTC : aucun changement d'heure en route.
func joursDepuis(a, b c.Jour) int {
	ya, ma, da := a.Date()
	yb, mb, db := b.Date()
	return int(time.Date(yb, mb, db, 12, 0, 0, 0, time.UTC).Sub(time.Date(ya, ma, da, 12, 0, 0, 0, time.UTC)).Hours() / 24)
}

// ilYA : « aujourd'hui », « hier », « il y a 12 jours ».
func ilYA(n int) string {
	switch n {
	case 0:
		return "aujourd'hui"
	case 1:
		return "hier"
	}
	return fmt.Sprintf("il y a %d jours", n)
}

// phraseSemaine : le ton de la DA de Piotr. Motivant en semaine ; cash le week-end si l'objectif n'est pas
// tenu (« 3 sur 5. Il te reste deux candidatures à envoyer avant dimanche : tu te l'es promis. »).
func phraseSemaine(envoyees int, j c.Jour) string {
	if envoyees >= c.ObjectifSemaine {
		return fmt.Sprintf("%d envoyées cette semaine. Garde ce rythme.", envoyees) // le titre dit déjà « Objectif tenu »
	}
	reste := enLettres[c.ObjectifSemaine-envoyees]
	switch j.RangSemaine() {
	case 5: // samedi
		return fmt.Sprintf("Il t'en reste %s à envoyer avant dimanche soir. Tu te l'es promis.", reste)
	case 6: // dimanche
		return fmt.Sprintf("Il t'en reste %s à envoyer avant ce soir. Tu te l'es promis.", reste)
	}
	return fmt.Sprintf("Encore %s d'ici dimanche.", reste)
}

// ---------- L'accueil ----------

// ligneAccueil : une candidature dans une liste de l'accueil.
type ligneAccueil struct {
	ID                      int64
	Entreprise, Poste, Quoi string // Quoi : « envoyée il y a 12 jours », « mardi 8 décembre, 14 h 30 », « hier »
	Statut                  c.Statut
	StatutLibelle           string
}

// pageAccueil : les données de gabarits/aujourdhui.html.
type pageAccueil struct {
	Titre, Date, Aujourdhui string
	Semaine, Objectif       int
	Tenu                    bool
	Arc                     string // l'anneau : « rempli total » pour stroke-dasharray (voir aujourdhui.html)
	Phrase                  string
	ARelancer, Entretiens   []ligneAccueil
	Reponses                []ligneAccueil
	ALire                   []ligneAccueil // V1.9 : les mails reçus, trouvés par le suivi
}

// circonference : le tour de l'anneau du compteur, de rayon 27 (2πr), dans l'unité du dessin SVG.
const circonference = 169.65

// accueil : GET /, ce qu'il y a à faire aujourd'hui (tâche principale de la DA : le voir en 2 secondes).
func (a *App) accueil(w http.ResponseWriter, r *http.Request) {
	cs, err := a.base.Lister()
	if err != nil {
		a.erreurInterne(w, err)
		return
	}
	hist, err := a.base.HistoriqueComplet()
	if err != nil {
		a.erreurInterne(w, err)
		return
	}
	jour := a.aujourdhui()
	n := c.EnvoyeesDansLaSemaine(cs, jour)
	date := dateJour(jour)
	p := pageAccueil{Titre: "Aujourd'hui", Date: strings.ToUpper(date[:1]) + date[1:], Aujourdhui: jour.String(),
		Semaine: n, Objectif: c.ObjectifSemaine, Tenu: n >= c.ObjectifSemaine, Phrase: phraseSemaine(n, jour),
		Arc: fmt.Sprintf("%.1f %.1f", circonference*float64(min(n, c.ObjectifSemaine))/float64(c.ObjectifSemaine), circonference)}

	parID := map[int64]c.Candidature{}
	for _, cand := range cs {
		parID[cand.ID] = cand
	}
	for _, cand := range relancesDuJour(cs, jour) {
		p.ARelancer = append(p.ARelancer, ligneAccueil{ID: cand.ID, Entreprise: cand.Entreprise, Poste: cand.Poste,
			Quoi: strings.ToLower(cand.Statut.Libelle()) + " " + ilYA(joursDepuis(cand.DernierContact, jour))})
	}
	for _, cand := range cs {
		if cand.ReponseALire() {
			k, _, err := a.base.CourrierDe(cand.ID)
			if err != nil {
				a.erreurInterne(w, err)
				return
			}
			quoi := "mail reçu "
			if k.Echec {
				quoi = "adresse invalide, signalée "
			}
			p.ALire = append(p.ALire, ligneAccueil{ID: cand.ID, Entreprise: cand.Entreprise, Poste: cand.Poste,
				Quoi: quoi + ilYA(joursDepuis(cand.ReponseLe, jour))})
		}
	}
	for _, rdv := range c.EntretiensAVenir(cs, hist, jour) {
		cand := parID[rdv.ID]
		quand := dateJour(rdv.Le)
		if rdv.Le == jour {
			quand = "aujourd'hui"
		}
		p.Entretiens = append(p.Entretiens, ligneAccueil{ID: cand.ID, Entreprise: cand.Entreprise, Poste: cand.Poste,
			Quoi: quand + heureLisible(rdv.Heure)})
	}
	for _, rep := range c.DernieresReponses(cs, hist, jour) {
		cand := parID[rep.ID]
		p.Reponses = append(p.Reponses, ligneAccueil{ID: cand.ID, Entreprise: cand.Entreprise, Poste: cand.Poste,
			Quoi: ilYA(joursDepuis(rep.Le, jour)), Statut: rep.Statut, StatutLibelle: rep.Statut.Libelle()})
	}
	a.rendre(w, http.StatusOK, "aujourdhui", p)
}

// ---------- Le bilan ----------

// pageBilan : les données de gabarits/bilan.html.
type pageBilan struct {
	Titre, Semaine       string // Semaine : « Du 30 novembre au 6 décembre 2026 »
	B                    c.Bilan
	Objectif             int
	Phrase               string
	Precedente, Suivante string // les adresses des semaines voisines ; Suivante vide pour la semaine en cours
	Markdown             string
}

// bilan : GET /bilan?semaine=AAAA-MM-JJ (n'importe quel jour de la semaine voulue ; sans, faux ou futur : la
// semaine en cours). Le taux sur 30 jours s'arrête à aujourd'hui pour la semaine en cours, au dimanche sinon.
func (a *App) bilan(w http.ResponseWriter, r *http.Request) {
	cs, err := a.base.Lister()
	if err != nil {
		a.erreurInterne(w, err)
		return
	}
	hist, err := a.base.HistoriqueComplet()
	if err != nil {
		a.erreurInterne(w, err)
		return
	}
	aujourdhui := a.aujourdhui()
	jour, err := c.LireJour(r.URL.Query().Get("semaine"))
	enCours := err != nil || !jour.Lundi().Avant(aujourdhui.Lundi())
	if enCours {
		jour = aujourdhui
	} else {
		jour = jour.Lundi().Plus(6) // une semaine passée : jusqu'à son dimanche
	}
	b := c.FaireBilan(cs, hist, jour)
	semaine := semaineLisible(b.Lundi, b.Dimanche)
	p := pageBilan{Titre: "Bilan", Semaine: strings.ToUpper(semaine[:1]) + semaine[1:], B: b, Objectif: c.ObjectifSemaine,
		Precedente: "/bilan?semaine=" + b.Lundi.Plus(-7).String(), Markdown: bilanMarkdown(b, semaine)}
	if enCours {
		p.Phrase = phraseSemaine(b.Envoyees, aujourdhui)
	} else {
		p.Suivante = "/bilan?semaine=" + b.Lundi.Plus(7).String()
		p.Phrase = fmt.Sprintf("%d sur %d cette semaine-là.", b.Envoyees, c.ObjectifSemaine)
	}
	a.rendre(w, http.StatusOK, "bilan", p)
}

// bilanMarkdown : le bilan à coller dans « 04 Retours » du projet Alternance, dans Obsidian.
func bilanMarkdown(b c.Bilan, semaine string) string {
	var s strings.Builder
	fmt.Fprintf(&s, "## Bilan de la semaine %s\n\n", semaine)
	fmt.Fprintf(&s, "- Envoyées : %d sur %d\n- Réponses : %d\n- Entretiens : %d\n", b.Envoyees, c.ObjectifSemaine, b.Reponses, b.Entretiens)
	fmt.Fprintf(&s, "- Taux de réponse sur 30 jours : %s (%d sur %d)\n", b.Taux30(), b.Reponses30, b.Envoyees30)
	if len(b.Sources) > 0 {
		s.WriteString("\n| Source | Envoyées | Réponses | Taux |\n|---|---|---|---|\n")
		for _, l := range b.Sources {
			// Une barre verticale dans le nom d'une source casserait le tableau : Markdown l'écrit « \| ».
			fmt.Fprintf(&s, "| %s | %d | %d | %s |\n", strings.ReplaceAll(l.Source, "|", `\|`), l.Envoyees, l.Reponses, l.Taux())
		}
	}
	return s.String()
}

// ---------- L'import ----------

// pageImport : les données de gabarits/importer.html.
type pageImport struct {
	Titre               string
	Fait                bool // un import vient d'avoir lieu : on affiche son résultat
	Importees, Doublons int
	Erreurs             []c.ErreurImport
}

// pageImporter : GET /importer, le formulaire.
func (a *App) pageImporter(w http.ResponseWriter, r *http.Request) {
	a.rendre(w, http.StatusOK, "importer", pageImport{Titre: "Importer"})
}

// importer : POST /importer, avec « texte » (la note Obsidian collée). Chaque ligne valide qui n'est pas déjà
// dans l'app (même entreprise et même poste, candidature.Cle) est créée ; les autres sont comptées ou dites.
// Rien n'est jamais modifié ni supprimé : un import ne peut qu'ajouter.
func (a *App) importer(w http.ResponseWriter, r *http.Request) {
	if !a.lirePost(w, r) {
		return
	}
	lues, erreurs := c.LireTableau(r.PostFormValue("texte"))
	existantes, err := a.base.Lister()
	if err != nil {
		a.erreurInterne(w, err)
		return
	}
	deja := map[string]bool{}
	for _, cand := range existantes {
		deja[c.Cle(cand)] = true
	}
	p := pageImport{Titre: "Importer", Fait: true, Erreurs: erreurs}
	for _, cand := range lues {
		if deja[c.Cle(cand)] {
			p.Doublons++
			continue
		}
		if _, err := a.base.Creer(cand); err != nil {
			a.erreurInterne(w, err)
			return
		}
		deja[c.Cle(cand)] = true // deux fois la même ligne dans le texte : une seule candidature
		p.Importees++
	}
	a.rendre(w, http.StatusOK, "importer", p)
}
