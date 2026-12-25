// Les pistes et les brouillons dans le site (V1.1) : chercher des entreprises (en arrière-plan, une
// recherche à la fois), puis ranger des brouillons dans Gmail, au plus le plafond du jour. L'app n'envoie
// jamais de mail : Piotr relit et envoie lui-même depuis Gmail.
// Utilisé par : serveur.go (les routes /pistes…, /candidatures/{id}/brouillon, /reglages/modele et /cv).
// Les règles sont dans internal/pistes (trouver une adresse, prudemment) et internal/brouillons (composer,
// déposer par IMAP).
package web

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/PiotrGc/candidatures/internal/base"
	"github.com/PiotrGc/candidatures/internal/brouillons"
	c "github.com/PiotrGc/candidatures/internal/candidature"
	"github.com/PiotrGc/candidatures/internal/pieces"
	"github.com/PiotrGc/candidatures/internal/pistes"
)

// Rangeur : la boîte des brouillons, ouverte une fois pour toute une préparation (brouillons.Boite ; un faux
// dans les tests).
type Rangeur interface {
	Ranger(message []byte) error
	Fermer()
}

// Chercheur : ce qui cherche des entreprises et lit leurs pages (pistes.Navigateur ; un faux dans les tests).
type Chercheur interface {
	Entreprises(ctx context.Context, departement string, page int) ([]pistes.Entreprise, int, error)
	RecruteursLBA(ctx context.Context, cle, departement string) ([]pistes.Entreprise, error) // V1.4
	Lire(ctx context.Context, adresse string) (string, *url.URL, error)
}

// recherche : l'état de la recherche en cours (ou de la dernière), lu par la page des pistes.
type recherche struct {
	mu                                   sync.Mutex
	enCours                              bool
	departement                          string
	lba                                  int // V1.6 : les entreprises de La bonne alternance ajoutées à la recherche
	page, pages                          int
	suivante                             int // la page à proposer ensuite : elle n'avance qu'une fois la page finie
	vues, trouvees, sansAdresse, connues int
	erreur, annonce                      string // annonce : un message à montrer une fois (brouillons, refus)
	// V1.3 : la préparation des brouillons, en arrière-plan (jusqu'à 450).
	preparation         bool
	prepares, aPreparer int
}

// etatRecherche : une copie de l'état, pour la page.
type etatRecherche struct {
	EnCours                              bool
	Departement                          string
	LBA                                  int
	Page, Pages, Suivante                int
	Vues, Trouvees, SansAdresse, Connues int
	Erreur                               string
	Preparation                          bool // des brouillons en cours de préparation
	Prepares, APreparer                  int
}

func (r *recherche) copie() etatRecherche {
	r.mu.Lock()
	defer r.mu.Unlock()
	return etatRecherche{r.enCours, r.departement, r.lba, r.page, r.pages, r.suivante, r.vues, r.trouvees, r.sansAdresse, r.connues, r.erreur,
		r.preparation, r.prepares, r.aPreparer}
}

// annoncer garde un message pour la prochaine visite de /pistes ; prendreAnnonce le rend, une seule fois.
func (r *recherche) annoncer(s string) { r.mu.Lock(); r.annonce = s; r.mu.Unlock() }
func (r *recherche) prendreAnnonce() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.annonce
	r.annonce = ""
	return s
}

// pagePistes : les données de la page « Chercher des entreprises ».
type pagePistes struct {
	Titre                          string
	Departements                   []choix
	Page                           int
	Recherche                      etatRecherche
	SansBrouillon, DuJour, Plafond int
	Restant                        int      // brouillons encore possibles aujourd'hui
	Manque                         []string // ce qui manque pour préparer des brouillons
	AvecLBA                        bool     // la clé de La bonne alternance est réglée (V1.4)
	Annonce                        string
	Suivi                          *etatSuivi // V1.9 : nil si le suivi des mails est éteint
}

// pageDesPistes : GET /pistes.
func (a *App) pageDesPistes(w http.ResponseWriter, r *http.Request) {
	jour := a.aujourdhui()
	sans, duJour, err := a.base.CompterPistes(jour)
	if err != nil {
		a.erreurInterne(w, err)
		return
	}
	m, err := a.base.LireModele()
	if err != nil {
		a.erreurInterne(w, err)
		return
	}
	etat := a.recherche.copie()
	dep := etat.Departement
	if dep == "" {
		dep = pistes.DepartementsIDF[0]
	}
	p := pagePistes{Titre: "Chercher des entreprises", Page: max(1, etat.Suivante), Recherche: etat, SansBrouillon: sans,
		DuJour: duJour, Plafond: m.Plafond, Restant: max(0, m.Plafond-duJour), Manque: a.manque(m), Annonce: a.recherche.prendreAnnonce(),
		AvecLBA: a.cleLBA != "", Suivi: a.etatDuSuivi()}
	for _, d := range pistes.DepartementsIDF {
		p.Departements = append(p.Departements, choix{d, d, d == dep})
	}
	a.rendre(w, http.StatusOK, "pistes", p)
}

// manque : ce qu'il faut régler avant de pouvoir préparer des brouillons.
func (a *App) manque(m base.Modele) []string {
	var l []string
	if a.gmail.Adresse == "" || a.gmail.MotDePasse == "" {
		l = append(l, "l'adresse Gmail et son mot de passe d'application (dans le homelab : -gmail-adresse et son secret)")
	}
	if strings.TrimSpace(m.Objet) == "" || strings.TrimSpace(m.Corps) == "" {
		l = append(l, "le modèle de mail (Réglages > Mail de candidature)")
	}
	if m.CVFichier == "" {
		l = append(l, "ton CV en PDF (Réglages > Mail de candidature)")
	}
	return l
}

// pagesMax : les pages de 25 entreprises d'une recherche (V1.3 : 20, la recherche étant 20 fois plus rapide).
const pagesMax = 20

// lancerRecherche : POST /pistes. Lance la recherche de 1 à pagesMax pages de résultats (25 entreprises chacune)
// pour un département, en arrière-plan. Une seule à la fois : une seconde demande est refusée.
func (a *App) lancerRecherche(w http.ResponseWriter, r *http.Request) {
	dep := r.PostFormValue("departement")
	page, err := strconv.Atoi(r.PostFormValue("page"))
	nombre, errN := strconv.Atoi(r.PostFormValue("pages"))
	if r.PostFormValue("pages") == "" {
		nombre, errN = 1, nil
	}
	valide := false
	for _, d := range pistes.DepartementsIDF {
		valide = valide || d == dep
	}
	if !valide || err != nil || page < 1 || page > 400 || errN != nil || nombre < 1 || nombre > pagesMax {
		a.erreur(w, http.StatusBadRequest, "Recherche impossible", fmt.Sprintf("Choisis un département d'Île-de-France, une page entre 1 et 400, et de 1 à %d pages.", pagesMax))
		return
	}
	a.recherche.mu.Lock()
	if a.recherche.enCours {
		a.recherche.annonce = "Une recherche est déjà en cours : attends qu'elle finisse."
		a.recherche.mu.Unlock()
		http.Redirect(w, r, "/pistes", http.StatusSeeOther)
		return
	}
	a.recherche.enCours, a.recherche.departement, a.recherche.page, a.recherche.lba = true, dep, page, 0
	a.recherche.pages, a.recherche.suivante = 0, page
	a.recherche.vues, a.recherche.trouvees, a.recherche.sansAdresse, a.recherche.connues, a.recherche.erreur = 0, 0, 0, 0, ""
	a.recherche.mu.Unlock()
	a.attente.Add(1)
	go func() {
		defer a.attente.Done()
		a.chercher(dep, page, nombre)
	}()
	http.Redirect(w, r, "/pistes", http.StatusSeeOther)
}

// chercher : la recherche elle-même, en arrière-plan, 40 minutes au plus. V1.6, demande de Piotr : les deux
// sources ensemble. À la page 1, d'abord les recruteurs de La bonne alternance (si la clé est réglée ; ils
// visent mieux, et l'API rend tout le département d'un coup : inutile de la relancer aux pages suivantes),
// puis l'annuaire, page après page. Une entreprise présente dans les deux n'est examinée qu'une fois (son
// SIREN). Chaque entreprise trouvée devient une candidature « à envoyer » avec sa piste et sa source.
func (a *App) chercher(dep string, premiere, nombre int) {
	ctx, annuler := context.WithTimeout(context.Background(), 40*time.Minute)
	defer annuler()
	defer func() {
		a.recherche.mu.Lock()
		a.recherche.enCours = false
		a.recherche.mu.Unlock()
	}()
	if premiere == 1 && a.cleLBA != "" {
		es, err := a.chercheur.RecruteursLBA(ctx, a.cleLBA, dep)
		a.recherche.mu.Lock()
		a.recherche.lba = len(es)
		if err != nil { // l'annuaire reste utile : on continue sans La bonne alternance
			a.recherche.erreur = "La bonne alternance n'a pas répondu (" + err.Error() + ") : seul l'annuaire a été lu."
			log.Printf("La bonne alternance : %v", err)
		}
		a.recherche.mu.Unlock()
		if !a.examiner(ctx, es, "La bonne alternance") {
			return
		}
	}
	for page := premiere; page < premiere+nombre && ctx.Err() == nil; page++ {
		es, pages, err := a.chercheur.Entreprises(ctx, dep, page)
		a.recherche.mu.Lock()
		a.recherche.page, a.recherche.pages = page, pages
		if err != nil {
			a.recherche.erreur = "L'API des entreprises n'a pas répondu : réessaie plus tard."
			log.Printf("recherche d'entreprises : %v", err)
		}
		a.recherche.mu.Unlock()
		if err != nil || !a.examiner(ctx, es, "Recherche d'entreprises") {
			return // page pas finie : c'est elle qui sera reproposée
		}
		suivante := page + 1
		if page >= pages {
			suivante = 1 // la dernière page est lue : on repart de la première
		}
		a.recherche.mu.Lock()
		a.recherche.suivante = suivante
		a.recherche.mu.Unlock()
		if page >= pages {
			return
		}
	}
}

// sitesEnParallele : les entreprises examinées en même temps (V1.3, comme le script de Piotr : 20).
const sitesEnParallele = 20

// examiner : les entreprises d'une page, sitesEnParallele à la fois. false si la base ne répond plus ou si le
// délai de la recherche est passé (on arrête tout).
// source : ce qui est noté dans la candidature (« Recherche d'entreprises », « La bonne alternance »).
func (a *App) examiner(ctx context.Context, es []pistes.Entreprise, source string) bool {
	var attente sync.WaitGroup
	var panne atomic.Bool
	places := make(chan struct{}, sitesEnParallele)
	for _, e := range es {
		if ctx.Err() != nil || panne.Load() {
			break
		}
		places <- struct{}{}
		attente.Go(func() {
			defer func() { <-places }()
			if !a.examinerUne(ctx, e, source) {
				panne.Store(true)
			}
		})
	}
	attente.Wait()
	if ctx.Err() != nil { // le délai de la recherche est passé : on s'arrête, sans fausser les comptes
		a.recherche.mu.Lock()
		a.recherche.erreur = "Recherche arrêtée au bout de 40 minutes : relance-la à partir de cette page."
		a.recherche.mu.Unlock()
		return false
	}
	return !panne.Load()
}

// examinerUne : une entreprise. Son site est lu seulement si elle n'est pas déjà connue. false si la base
// ne répond plus.
func (a *App) examinerUne(ctx context.Context, e pistes.Entreprise, source string) bool {
	connue, err := a.base.SirenConnu(e.Siren)
	if err != nil {
		log.Printf("recherche : %v", err)
		a.recherche.mu.Lock()
		a.recherche.erreur = "La base ne répond plus : recherche arrêtée."
		a.recherche.mu.Unlock()
		return false
	}
	resultat := &a.recherche.connues
	if !connue {
		resultat = &a.recherche.sansAdresse
		if p, ok := pistes.TrouverPiste(ctx, a.chercheur, e); ok && ctx.Err() == nil {
			cand := c.Candidature{Entreprise: p.Nom, Poste: "Candidature spontanée", Type: c.Alternance,
				Statut: c.AEnvoyer, Lien: p.Site, Lieu: p.Ville, Source: source}
			switch _, err := a.base.AjouterPiste(cand, base.Piste{Siren: p.Siren, Adresse: p.Adresse, Page: p.Page}); {
			case err == nil:
				resultat = &a.recherche.trouvees
			case errors.Is(err, base.ErrDoublon):
				resultat = &a.recherche.connues
			default:
				log.Printf("recherche : piste refusée : %v", err)
			}
		}
	}
	a.recherche.mu.Lock()
	a.recherche.vues++
	*resultat++
	a.recherche.mu.Unlock()
	return true
}

// preparerBrouillons : POST /pistes/brouillons. Lance, en arrière-plan, la préparation des brouillons des pistes
// « à envoyer » qui n'en ont pas, au plus ce qui reste du plafond du jour (450 au plus : plusieurs minutes).
// Une seule à la fois ; la page des pistes montre où elle en est.
func (a *App) preparerBrouillons(w http.ResponseWriter, r *http.Request) {
	a.recherche.mu.Lock()
	if a.recherche.preparation {
		a.recherche.annonce = "Des brouillons sont déjà en préparation : attends qu'ils soient finis."
		a.recherche.mu.Unlock()
		http.Redirect(w, r, "/pistes", http.StatusSeeOther)
		return
	}
	a.recherche.preparation, a.recherche.prepares, a.recherche.aPreparer = true, 0, 0
	a.recherche.mu.Unlock()
	a.attente.Add(1)
	go func() {
		defer a.attente.Done()
		// Sans le contexte de la requête : la préparation continue après la réponse. Un brouillon rangé est
		// noté aussitôt (sinon il serait refait, en double, la fois suivante).
		fait, err := a.brouillons(context.Background(), 0)
		a.recherche.mu.Lock()
		a.recherche.preparation = false
		a.recherche.mu.Unlock()
		switch {
		case err != nil && fait == 0:
			a.recherche.annoncer(phrase(err))
		case err != nil:
			a.recherche.annoncer(fmt.Sprintf("%d brouillon(s) rangé(s), puis arrêt : %s", fait, err))
		case fait == 0:
			a.recherche.annoncer("Aucun brouillon à préparer : pas de piste en attente.")
		default:
			a.recherche.annoncer(fmt.Sprintf("%d brouillon(s) rangé(s) dans Gmail. Relis-les et envoie-les depuis Gmail%s.", fait, a.apresEnvoi()))
		}
	}()
	http.Redirect(w, r, "/pistes", http.StatusSeeOther)
}

// brouillonDe : POST /candidatures/{id}/brouillon. Le brouillon d'une seule piste, depuis sa fiche.
func (a *App) brouillonDe(w http.ResponseWriter, r *http.Request) {
	cand, ok := a.charger(w, r)
	if !ok {
		return
	}
	allongerDelais(w, delaiEnvoi)
	if _, err := a.brouillons(context.WithoutCancel(r.Context()), cand.ID); err != nil {
		p, errPage := a.pageDeFiche(cand, "", nil)
		if errPage != nil {
			a.erreurInterne(w, errPage)
			return
		}
		p.ErreurPiste = phrase(err)
		a.rendre(w, http.StatusUnprocessableEntity, "fiche", p)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/candidatures/%d#piste", cand.ID), http.StatusSeeOther)
}

// Les refus de brouillons.
var (
	errPlafond     = errors.New("le plafond de brouillons du jour est atteint (Réglages)")
	errIncomplet   = errors.New("il manque le modèle de mail, le CV ou l'adresse Gmail (voir la page Chercher des entreprises)")
	errPasDePiste  = errors.New("cette candidature n'a pas de piste (adresse trouvée par la recherche)")
	errDejaRange   = errors.New("son brouillon est déjà dans Gmail")
	errDejaEnvoyee = errors.New("elle n'est plus « à envoyer »")
)

// brouillons range des brouillons, un par un, et rend combien. id : une seule candidature, ou 0 pour les
// pistes en attente. Une seule préparation à la fois : le plafond est compté puis respecté sans course.
func (a *App) brouillons(ctx context.Context, id int64) (int, error) {
	a.brouillonsMu.Lock()
	defer a.brouillonsMu.Unlock()
	m, err := a.base.LireModele()
	if err != nil {
		return 0, err
	}
	if len(a.manque(m)) > 0 {
		return 0, errIncomplet
	}
	jour := a.aujourdhui()
	_, duJour, err := a.base.CompterPistes(jour)
	if err != nil {
		return 0, err
	}
	restant := m.Plafond - duJour
	if restant <= 0 {
		return 0, errPlafond
	}
	var ps []base.Piste
	if id == 0 {
		if ps, err = a.base.PistesSansBrouillon(restant); err != nil {
			return 0, err
		}
	} else {
		p, ok, err := a.base.PisteDe(id)
		switch {
		case err != nil:
			return 0, err
		case !ok:
			return 0, errPasDePiste
		case !p.BrouillonLe.IsZero():
			return 0, errDejaRange
		}
		ps = []base.Piste{p}
	}
	if len(ps) == 0 {
		return 0, nil
	}
	cv, err := a.lireCV(m.CVFichier)
	if err != nil {
		return 0, err
	}
	boite, err := a.ouvrir(ctx, a.gmail)
	if err != nil {
		log.Printf("brouillons : %v", err)
		return 0, err
	}
	defer boite.Fermer()
	a.recherche.mu.Lock()
	a.recherche.aPreparer = len(ps)
	a.recherche.mu.Unlock()
	fait := 0
	for _, p := range ps {
		cand, err := a.base.Obtenir(p.CandidatureID)
		if err != nil {
			return fait, err
		}
		if cand.Statut != c.AEnvoyer {
			return fait, errDejaEnvoyee
		}
		msg, err := brouillons.Message(a.gmail.Adresse, p.Adresse, brouillons.Personnaliser(m.Objet, cand.Entreprise),
			brouillons.Personnaliser(m.Corps, cand.Entreprise), m.CVNom, cv, a.maintenant())
		if err != nil {
			return fait, err
		}
		if err := boite.Ranger(msg); err != nil {
			log.Printf("brouillon de la candidature n°%d : %v", p.CandidatureID, err)
			return fait, err
		}
		if err := a.base.MarquerBrouillon(p.CandidatureID, jour); err != nil {
			return fait, err
		}
		fait++
		a.recherche.mu.Lock()
		a.recherche.prepares = fait
		a.recherche.mu.Unlock()
	}
	return fait, nil
}

func (a *App) lireCV(fichier string) ([]byte, error) {
	f, err := a.pieces.Ouvrir(fichier)
	if err != nil {
		return nil, errors.New("le CV n'est plus sur le disque : renvoie-le dans les Réglages")
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, pieces.TailleMax))
}

// enregistrerModele : POST /reglages/modele. L'objet, le corps et le plafond du jour.
func (a *App) enregistrerModele(w http.ResponseWriter, r *http.Request) {
	objet := strings.TrimSpace(r.PostFormValue("objet"))
	corps := strings.ReplaceAll(r.PostFormValue("corps"), "\r\n", "\n")
	plafond, err := strconv.Atoi(r.PostFormValue("plafond"))
	switch {
	case err != nil || plafond < 1 || plafond > 450:
		a.refusReglages(w, "Le plafond va de 1 à 450 brouillons par jour.")
	case strings.ContainsAny(objet, "\r\n") || len([]rune(objet)) > 200:
		a.refusReglages(w, "L'objet tient sur une ligne, 200 caractères au plus.")
	case len([]rune(corps)) > 5000:
		a.refusReglages(w, "Le texte du mail fait 5 000 caractères au plus.")
	default:
		if err := a.base.EnregistrerTexte(objet, corps, plafond); err != nil {
			a.erreurInterne(w, err)
			return
		}
		http.Redirect(w, r, "/reglages/mail", http.StatusSeeOther)
	}
}

// envoyerCV : POST /reglages/cv (multipart). Un PDF seulement, vérifié comme une pièce jointe ; l'ancien est
// effacé du disque une fois le nouveau enregistré.
func (a *App) envoyerCV(w http.ResponseWriter, r *http.Request) {
	allongerDelais(w, delaiEnvoi)
	_, nom, contenu, err := lireEnvoi(r)
	var tropGros *http.MaxBytesError
	switch {
	case errors.As(err, &tropGros):
		a.refusReglages(w, "Ce CV dépasse 10 Mo.")
		return
	case err != nil || nom == "":
		a.refusReglages(w, "Choisis ton CV, en PDF.")
		return
	}
	if typ, err := pieces.Verifier(nom, contenu); err != nil || typ != pieces.PDF {
		a.refusReglages(w, "Le CV doit être un vrai PDF, de 10 Mo au plus.")
		return
	}
	fichier, err := a.pieces.Ranger(contenu)
	if err != nil {
		a.erreurInterne(w, err)
		return
	}
	ancien, err := a.base.RemplacerCV(fichier, pieces.NomAffiche(nom))
	if err != nil {
		a.effacerFichiers([]string{fichier})
		a.erreurInterne(w, err)
		return
	}
	if ancien != "" {
		a.effacerFichiers([]string{ancien})
	}
	http.Redirect(w, r, "/reglages/mail", http.StatusSeeOther)
}

// refusReglages : la page Réglages, avec le refus d'un réglage du modèle.
func (a *App) refusReglages(w http.ResponseWriter, message string) {
	p := a.reglagesDe("mail")
	p.ErreurModele = message
	a.rendre(w, http.StatusUnprocessableEntity, "reglages", p)
}
