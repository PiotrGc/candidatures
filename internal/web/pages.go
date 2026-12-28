// Les écrans des candidatures : la liste (avec ses filtres), la fiche, ajouter, modifier, changer de
// statut, annuler le dernier changement, supprimer.
// Utilisé par : serveur.go (les routes). Chaque page passe d'abord par le garde « prive » (connexion.go).
// Après chaque écriture réussie, la réponse est une redirection 303 vers une page à lire (motif
// « Post/Redirect/Get ») : recharger la page ne renvoie pas le formulaire une seconde fois.
package web

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/PiotrGc/candidatures/internal/base"
	c "github.com/PiotrGc/candidatures/internal/candidature"
)

// aujourdhui : le jour qu'il est à Paris (voir candidature.JourDe).
func (a *App) aujourdhui() c.Jour { return c.JourDe(a.maintenant()) }

// ---------- La liste ----------

// filtre : un lien de filtre (type ou statut), avec l'adresse qui garde les autres filtres.
type filtre struct {
	Libelle, URL string
	Actif        bool
}

// ligne : une candidature dans la liste, déjà mise en forme.
type ligne struct {
	ID                            int64
	Entreprise, Poste, Type, Lien string
	EnvoyeeLe, Relance            string
	ARelancer                     bool
	Statut                        c.Statut
	StatutLibelle                 string
}

// pageListe : les données de gabarits/liste.html.
type pageListe struct {
	Titre                 string // vide : l'onglet dit seulement « Candidatures »
	Types, Statuts        []filtre
	Type, Statut, Cherche string // les filtres en cours, pour les garder dans la recherche
	Lignes                []ligne
	Total                 int // toutes les candidatures, filtres ou pas : 0 = l'app est vide
	Semaine, Objectif     int
	ARelancer             int
	Feuille               *feuille // la fenêtre d'ajout, ouverte sur /candidatures/nouvelle
}

// lireFiltres lit les filtres de l'adresse (?type=stage&statut=envoyee&q=nord). Une valeur inconnue est
// ignorée (= pas de filtre) ; la recherche est coupée à 200 caractères.
func lireFiltres(q url.Values) (typ c.Type, statut c.Statut, cherche string) {
	typ, _ = c.LireType(q.Get("type"))
	statut, _ = c.LireStatut(q.Get("statut"))
	cherche = strings.TrimSpace(q.Get("q"))
	if r := []rune(cherche); len(r) > 200 {
		cherche = string(r[:200])
	}
	return typ, statut, cherche
}

// adresseListe construit l'adresse de la liste avec ces filtres (les vides sont omis).
func adresseListe(typ c.Type, statut c.Statut, cherche string) string {
	q := url.Values{}
	if typ != "" {
		q.Set("type", string(typ))
	}
	if statut != "" {
		q.Set("statut", string(statut))
	}
	if cherche != "" {
		q.Set("q", cherche)
	}
	if len(q) == 0 {
		return "/candidatures"
	}
	return "/candidatures?" + q.Encode()
}

// garder dit si la candidature passe les filtres. La recherche ignore les majuscules et porte sur
// l'entreprise et le poste.
func garder(cand c.Candidature, typ c.Type, statut c.Statut, cherche string) bool {
	if typ != "" && cand.Type != typ {
		return false
	}
	if statut != "" && cand.Statut != statut {
		return false
	}
	if cherche != "" {
		texte := strings.ToLower(cand.Entreprise + " " + cand.Poste)
		return strings.Contains(texte, strings.ToLower(cherche))
	}
	return true
}

// liste : GET /candidatures.
func (a *App) liste(w http.ResponseWriter, r *http.Request) {
	a.afficherListe(w, r, http.StatusOK, nil)
}

// nouvelle : GET /candidatures/nouvelle, la liste avec la fenêtre d'ajout ouverte par-dessus. Sans
// JavaScript, la fenêtre s'affiche quand même (attribut open) ; avec, elle devient modale (app.js).
func (a *App) nouvelle(w http.ResponseWriter, r *http.Request) {
	f := formulaire{EnvoyeeLe: a.aujourdhui().String()}
	a.afficherListe(w, r, http.StatusOK, nouvelleFeuille("Nouvelle candidature", "/candidatures", "/candidatures", f, true))
}

// afficherListe rend la liste filtrée, la plus récente en haut, et le résumé de la semaine.
func (a *App) afficherListe(w http.ResponseWriter, r *http.Request, statutHTTP int, fe *feuille) {
	toutes, err := a.base.Lister()
	if err != nil {
		a.erreurInterne(w, err)
		return
	}
	typ, statut, cherche := lireFiltres(r.URL.Query())
	jour := a.aujourdhui()
	p := pageListe{Type: string(typ), Statut: string(statut), Cherche: cherche,
		Total: len(toutes), Objectif: c.ObjectifSemaine, Semaine: c.EnvoyeesDansLaSemaine(toutes, jour), Feuille: fe}

	p.Types = append(p.Types, filtre{"Toutes", adresseListe("", statut, cherche), typ == ""})
	for _, t := range c.Types() {
		p.Types = append(p.Types, filtre{libellesTypes[t], adresseListe(t, statut, cherche), typ == t})
	}
	p.Statuts = append(p.Statuts, filtre{"Tous les statuts", adresseListe(typ, "", cherche), statut == ""})
	for _, s := range c.Statuts() {
		p.Statuts = append(p.Statuts, filtre{s.Libelle(), adresseListe(typ, s, cherche), statut == s})
	}

	// Lister rend de la plus ancienne à la plus récente : on parcourt à l'envers.
	for _, cand := range slices.Backward(toutes) {
		aRelancer := cand.ARelancer(jour, c.DelaiRelance)
		if aRelancer {
			p.ARelancer++
		}
		if !garder(cand, typ, statut, cherche) {
			continue
		}
		relance := "—"
		if le, ok := cand.RelanceLe(c.DelaiRelance); ok {
			relance = dateCourte(le)
		}
		p.Lignes = append(p.Lignes, ligne{ID: cand.ID, Entreprise: cand.Entreprise, Poste: cand.Poste,
			Type: libellesTypes[cand.Type], Lien: cand.Lien, EnvoyeeLe: dateCourte(cand.EnvoyeeLe), Relance: relance,
			ARelancer: aRelancer, Statut: cand.Statut, StatutLibelle: cand.Statut.Libelle()})
	}
	a.rendre(w, statutHTTP, "liste", p)
}

// creer : POST /candidatures. Valide : la candidature est créée, retour à la liste. Sinon : 422 et la
// fenêtre rouverte avec le message et ce que Piotr avait tapé.
func (a *App) creer(w http.ResponseWriter, r *http.Request) {
	if !a.lirePost(w, r) {
		return
	}
	f := lireFormulaire(r)
	cand, err := f.creation()
	if err != nil {
		fe := nouvelleFeuille("Nouvelle candidature", "/candidatures", "/candidatures", f, true)
		fe.Erreur = phrase(err)
		a.afficherListe(w, r, http.StatusUnprocessableEntity, fe)
		return
	}
	if _, err := a.base.Creer(cand); errors.Is(err, base.ErrAdressePrise) {
		fe := nouvelleFeuille("Nouvelle candidature", "/candidatures", "/candidatures", f, true)
		fe.Erreur = phrase(err)
		a.afficherListe(w, r, http.StatusUnprocessableEntity, fe)
		return
	} else if err != nil {
		a.erreurInterne(w, err)
		return
	}
	http.Redirect(w, r, "/candidatures", http.StatusSeeOther)
}

// ---------- La fiche ----------

// bouton : un passage de statut possible, sur la fiche.
type bouton struct {
	Vers, Libelle string
	Principal     bool
}

// lignePassage : une ligne de l'historique, mise en forme.
type lignePassage struct{ Libelle, Le, Iso string }

// pageFiche : les données de gabarits/fiche.html.
type pageFiche struct {
	Titre                                    string
	ID                                       int64
	Entreprise, Poste, Type, Lien, LienCourt string
	Lieu, Source, Notes                      string
	Statut                                   c.Statut
	StatutLibelle                            string
	EnvoyeeLe, DernierContact, RelanceLe     string
	ARelancer                                bool
	Passages                                 []bouton
	Aujourdhui                               string // AAAA-MM-JJ, la valeur par défaut du champ date
	Erreur                                   string
	Historique                               []lignePassage
	Annulable                                string // le libellé du dernier passage, s'il peut être annulé
	Feuille                                  *feuille
	Pieces                                   []lignePiece // les pièces jointes, rangées par sorte (pieces.go)
	Sortes                                   []choix      // les boutons de sorte du formulaire d'envoi
	ErreurPiece                              string       // le refus d'un envoi (mauvais type, trop gros…)
	// V1.1 : la piste (trouvée par la recherche d'entreprises), et le refus d'un brouillon.
	Piste       *lignePiste
	ErreurPiste string
	Adresse     string     // V1.11 : l'e-mail d'une candidature saisie à la main
	SuiviMails  bool       // V1.9 : l'envoi se note tout seul
	Mail        *ligneMail // V1.9 : le mail reçu, pas encore traité (suivi.go)
}

// lignePiste : la piste d'une candidature, sur sa fiche.
type lignePiste struct {
	Siren, Adresse, Page, BrouillonLe string
	APreparer                         bool // « à envoyer » et pas encore de brouillon
}

// libellesPassages : le texte du bouton qui mène à chaque statut.
var libellesPassages = map[c.Statut]string{c.Envoyee: "Envoyée", c.Relancee: "Relancée", c.Entretien: "Entretien",
	c.Refus: "Refus", c.Accepte: "Acceptée"}

// principal : le passage le plus probable, en bouton plein (un seul par écran). Après un entretien, aucun :
// l'app ne parie pas sur la réponse.
var principal = map[c.Statut]c.Statut{c.AEnvoyer: c.Envoyee, c.Envoyee: c.Relancee, c.Relancee: c.Relancee}

// lireID lit {id} dans l'adresse. Rend false (et une 404) si ce n'est pas un entier positif.
func (a *App) lireID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		a.introuvable(w, r)
		return 0, false
	}
	return id, true
}

// charger lit la candidature de l'adresse. Rend false si une réponse d'erreur est déjà partie (404, 500).
func (a *App) charger(w http.ResponseWriter, r *http.Request) (c.Candidature, bool) {
	id, ok := a.lireID(w, r)
	if !ok {
		return c.Candidature{}, false
	}
	cand, err := a.base.Obtenir(id)
	if errors.Is(err, base.ErrIntrouvable) {
		a.introuvable(w, r)
		return cand, false
	} else if err != nil {
		a.erreurInterne(w, err)
		return cand, false
	}
	return cand, true
}

// fiche : GET /candidatures/{id}.
func (a *App) fiche(w http.ResponseWriter, r *http.Request) {
	cand, ok := a.charger(w, r)
	if !ok {
		return
	}
	p, err := a.pageDeFiche(cand, "", nil)
	if err != nil {
		a.erreurInterne(w, err)
		return
	}
	a.ajouterTexte(r.Context(), cand.ID, p.Mail) // ici seulement : les autres pages de la fiche n'attendent pas Gmail
	a.rendre(w, http.StatusOK, "fiche", p)
}

// afficherFiche rend la fiche, avec un message d'erreur ou la fenêtre de modification si besoin.
func (a *App) afficherFiche(w http.ResponseWriter, statutHTTP int, cand c.Candidature, erreur string, fe *feuille) {
	p, err := a.pageDeFiche(cand, erreur, fe)
	if err != nil {
		a.erreurInterne(w, err)
		return
	}
	a.rendre(w, statutHTTP, "fiche", p)
}

// pageDeFiche prépare les données de la fiche : la candidature, ses passages possibles, son historique et ses
// pièces jointes. Séparée du rendu pour que l'envoi d'une pièce puisse y ajouter son propre message.
func (a *App) pageDeFiche(cand c.Candidature, erreur string, fe *feuille) (pageFiche, error) {
	hist, err := a.base.Historique(cand.ID)
	if err != nil {
		return pageFiche{}, err
	}
	ps, err := a.base.Pieces(cand.ID)
	if err != nil {
		return pageFiche{}, err
	}
	jour := a.aujourdhui()
	piste, aPiste, err := a.base.PisteDe(cand.ID)
	if err != nil {
		return pageFiche{}, err
	}
	p := pageFiche{Titre: cand.Entreprise, ID: cand.ID, Entreprise: cand.Entreprise, Poste: cand.Poste,
		Type: libellesTypes[cand.Type], Lien: cand.Lien, LienCourt: lienCourt(cand.Lien), Lieu: cand.Lieu,
		Source: cand.Source, Notes: cand.Notes, Adresse: cand.Adresse, Statut: cand.Statut, StatutLibelle: cand.Statut.Libelle(),
		EnvoyeeLe: dateLongue(cand.EnvoyeeLe), DernierContact: dateLongue(cand.DernierContact), RelanceLe: "—",
		ARelancer: cand.ARelancer(jour, c.DelaiRelance), Aujourdhui: jour.String(), Erreur: erreur, Feuille: fe,
		SuiviMails: a.suivi.relever != nil}
	if le, ok := cand.RelanceLe(c.DelaiRelance); ok {
		p.RelanceLe = dateLongue(le)
	}
	if fe != nil {
		fe.Piste = aPiste
	}
	if aPiste {
		p.Piste = &lignePiste{Siren: piste.Siren, Adresse: piste.Adresse, Page: piste.Page,
			APreparer: piste.BrouillonLe.IsZero() && cand.Statut == c.AEnvoyer}
		if !piste.BrouillonLe.IsZero() {
			p.Piste.BrouillonLe = dateLongue(piste.BrouillonLe)
		}
	}
	if cand.ReponseALire() {
		k, ok, err := a.base.CourrierDe(cand.ID)
		if err != nil {
			return pageFiche{}, err
		}
		if ok {
			p.Mail = &ligneMail{De: k.De, Objet: k.Objet, Le: dateLongue(c.JourDe(k.Le)), Echec: k.Echec, Instant: k.Le}
		}
	}
	for _, s := range c.Statuts() {
		if c.PeutPasser(cand.Statut, s) {
			p.Passages = append(p.Passages, bouton{string(s), libellesPassages[s], principal[cand.Statut] == s && p.Mail == nil}) // avec un mail, le bouton plein est « Oui »
		}
	}
	for _, h := range hist {
		libelle := h.Vers.Libelle()
		if h.De == "" {
			libelle = "Ajoutée : " + strings.ToLower(libelle)
		}
		p.Historique = append(p.Historique, lignePassage{libelle, dateLongue(h.Le) + heureLisible(h.Heure), h.Le.String()})
	}
	if len(hist) > 1 {
		p.Annulable = hist[len(hist)-1].Vers.Libelle()
	}
	p.Pieces, p.Sortes = lignesPieces(cand.ID, ps)
	return p, nil
}

// lienCourt : le nom du site de l'offre (« exemple.fr »), plus lisible que l'adresse entière.
func lienCourt(lien string) string {
	u, err := url.Parse(lien)
	if err != nil || u.Host == "" {
		return lien
	}
	return strings.TrimPrefix(u.Hostname(), "www.")
}

// changerStatut : POST /candidatures/{id}/statut, avec « vers » (le nouveau statut) et « le » (le jour).
// Le passage est d'abord essayé sur la candidature lue (Passer, Valider) pour un message clair ;
// base.ChangerStatut le refait dans sa transaction, au cas où la candidature aurait changé entre-temps.
func (a *App) changerStatut(w http.ResponseWriter, r *http.Request) {
	if !a.lirePost(w, r) {
		return
	}
	cand, ok := a.charger(w, r)
	if !ok {
		return
	}
	vers, errStatut := c.LireStatut(r.PostFormValue("vers"))
	le, errJour := c.LireJour(r.PostFormValue("le"))
	// L'heure ne compte que pour un entretien : tapée puis un autre bouton choisi, elle est ignorée.
	heure := ""
	if vers == c.Entretien {
		heure = r.PostFormValue("heure")
	}
	_, errHeure := c.LireHeure(heure)
	var err error
	switch {
	case errStatut != nil:
		err = errors.New("statut inconnu")
	case errJour != nil:
		err = errors.New("donne la date du changement (jour, mois, année)")
	case errHeure != nil:
		err = errHeure
	default:
		var apres c.Candidature
		if apres, err = cand.Passer(vers, le); err == nil {
			err = apres.Valider()
		}
	}
	if err == nil {
		_, err = a.base.ChangerStatutHeure(cand.ID, vers, le, heure)
		if errors.Is(err, base.ErrIntrouvable) { // supprimée entre-temps (dans un autre onglet)
			a.introuvable(w, r)
			return
		}
		if err != nil && !errors.Is(err, c.ErrPassageInterdit) {
			a.erreurInterne(w, err)
			return
		}
	}
	if err != nil {
		a.afficherFiche(w, http.StatusUnprocessableEntity, cand, phrase(err), nil)
		return
	}
	// Le bouton « Relancé » de l'accueil demande à y revenir. Seule l'adresse « / » est acceptée, jamais une
	// adresse prise telle quelle dans la requête : sinon un lien piégé pourrait renvoyer ailleurs (S19).
	if r.PostFormValue("retour") == "/" {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/candidatures/%d", cand.ID), http.StatusSeeOther)
}

// annuler : POST /candidatures/{id}/annuler, défait le dernier changement de statut.
func (a *App) annuler(w http.ResponseWriter, r *http.Request) {
	cand, ok := a.charger(w, r)
	if !ok {
		return
	}
	_, err := a.base.AnnulerDernierPassage(cand.ID)
	if errors.Is(err, base.ErrIntrouvable) { // supprimée entre-temps
		a.introuvable(w, r)
		return
	}
	if errors.Is(err, c.ErrRienAAnnuler) {
		a.afficherFiche(w, http.StatusUnprocessableEntity, cand, "Il n'y a aucun changement de statut à annuler.", nil)
		return
	} else if err != nil {
		a.erreurInterne(w, err)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/candidatures/%d", cand.ID), http.StatusSeeOther)
}

// ---------- Modifier ----------

// pageModifier : GET /candidatures/{id}/modifier, la fiche avec la fenêtre de modification ouverte.
func (a *App) pageModifier(w http.ResponseWriter, r *http.Request) {
	if cand, ok := a.charger(w, r); ok {
		a.afficherFiche(w, http.StatusOK, cand, "", a.feuilleModifier(cand, depuisCandidature(cand)))
	}
}

func (a *App) feuilleModifier(cand c.Candidature, f formulaire) *feuille {
	adresse := fmt.Sprintf("/candidatures/%d", cand.ID)
	return nouvelleFeuille("Modifier", adresse+"/modifier", adresse, f, false)
}

// modifier : POST /candidatures/{id}/modifier. Seuls les champs écrits à la main changent (voir
// candidature.Modifiee) ; un statut ou des dates glissés dans la requête sont ignorés.
func (a *App) modifier(w http.ResponseWriter, r *http.Request) {
	if !a.lirePost(w, r) {
		return
	}
	cand, ok := a.charger(w, r)
	if !ok {
		return
	}
	f := lireFormulaire(r)
	saisie, err := f.champs()
	if err == nil {
		err = cand.Modifiee(saisie).Valider()
	}
	if err != nil {
		fe := a.feuilleModifier(cand, f)
		fe.Erreur = phrase(err)
		a.afficherFiche(w, http.StatusUnprocessableEntity, cand, "", fe)
		return
	}
	if _, err := a.base.Modifier(cand.ID, saisie); errors.Is(err, base.ErrIntrouvable) { // supprimée entre-temps
		a.introuvable(w, r)
		return
	} else if errors.Is(err, base.ErrAdressePrise) {
		fe := a.feuilleModifier(cand, f)
		fe.Erreur = phrase(err)
		a.afficherFiche(w, http.StatusUnprocessableEntity, cand, "", fe)
		return
	} else if err != nil {
		a.erreurInterne(w, err)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/candidatures/%d", cand.ID), http.StatusSeeOther)
}

// ---------- Supprimer ----------

// pageSupprimer : GET /candidatures/{id}/supprimer, la confirmation. Une suppression ne se défait pas :
// elle demande toujours un second clic, sur une page à part.
func (a *App) pageSupprimer(w http.ResponseWriter, r *http.Request) {
	if cand, ok := a.charger(w, r); ok {
		adresse := fmt.Sprintf("/candidatures/%d", cand.ID)
		a.rendre(w, http.StatusOK, "confirmer", pageConfirmer{Titre: "Supprimer " + cand.Entreprise,
			Question: "Supprimer " + cand.Entreprise + " ?", Bouton: "Supprimer",
			Explication: "La candidature, tout son historique et ses pièces jointes seront effacés. Ça ne se défait pas.",
			Action:      adresse + "/supprimer", Retour: adresse})
	}
}

// pageConfirmer : les données de gabarits/confirmer.html, la page qui demande un second clic avant d'effacer.
type pageConfirmer struct{ Titre, Question, Explication, Bouton, Action, Retour string }

// supprimer : POST /candidatures/{id}/supprimer. La candidature, son historique et ses pièces partent
// (ON DELETE CASCADE), puis les fichiers des pièces sont effacés du disque.
func (a *App) supprimer(w http.ResponseWriter, r *http.Request) {
	id, ok := a.lireID(w, r)
	if !ok {
		return
	}
	fichiers, err := a.base.Supprimer(id)
	if errors.Is(err, base.ErrIntrouvable) {
		a.introuvable(w, r)
		return
	} else if err != nil {
		a.erreurInterne(w, err)
		return
	}
	a.effacerFichiers(fichiers)
	http.Redirect(w, r, "/candidatures", http.StatusSeeOther)
}
