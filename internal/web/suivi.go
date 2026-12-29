// Le suivi automatique des mails (V1.9). Toutes les 15 minutes, l'app demande à Gmail les mails échangés avec les
// entreprises des pistes, et des candidatures saisies avec une adresse (V1.11), et en tire :
//   - un mail envoyé à une candidature « à envoyer » : elle passe « envoyée », au vrai jour de l'envoi ;
//   - un autre mail envoyé, 2 jours plus tard ou plus, sans réponse entre-temps : une relance ;
//   - un mail reçu, ou une adresse invalide : signalé sur l'accueil et sur la fiche. La relance s'arrête. Le statut ne
//     bouge pas : seul Piotr sait si c'est un entretien ou un refus.
//
// Ce que l'app a le droit de lire : voir internal/brouillons/suivi.go.
// Utilisé par : serveur.go (Nouveau le lance, routes /mails et /candidatures/{id}/mail-vu).
package web

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/PiotrGc/candidatures/internal/base"
	"github.com/PiotrGc/candidatures/internal/brouillons"
	c "github.com/PiotrGc/candidatures/internal/candidature"
)

const (
	pasDuSuivi = 15 * time.Minute
	// profondeur : jusqu'où chercher en arrière. La première vérification rattrape ainsi les envois passés.
	profondeur = 120 * 24 * time.Hour
	// ecartRelance : en dessous, un second mail est une correction (« j'ai oublié le CV »), pas une relance.
	ecartRelance = 2
)

// suivi : l'état du suivi, lu par la page des pistes. relever est nil quand le suivi est éteint.
type suivi struct {
	relever func(context.Context, brouillons.Compte, []string, time.Time) (brouillons.Releve, error)
	// lireTexte : le texte d'un mail reçu, demandé à Gmail quand Piotr ouvre la fiche (V1.10).
	lireTexte func(context.Context, brouillons.Compte, string, time.Time) (string, error)
	demande   chan struct{} // « Vérifier maintenant »
	mu        sync.Mutex
	etat      etatSuivi
}

// etatSuivi : le résultat de la dernière vérification.
type etatSuivi struct {
	EnCours                 bool
	Le, Erreur              string // Le : « 14:30 »
	Envois, Relances, Recus int
	Rates                   int  // les candidatures qui n'ont pas pu être mises à jour
	Ambigus                 int  // V1.12 : les mails reçus qui peuvent venir de plusieurs entreprises, notés nulle part
	SansConversation        bool // V1.12 : Gmail n'a pas donné les conversations
}

// ligneMail : le mail reçu, sur la fiche.
type ligneMail struct {
	De, Objet, Le string
	Echec         bool
	Texte         string // V1.10 : jamais gardé, relu dans Gmail à chaque ouverture de la fiche
	Instant       time.Time
}

// ajouterTexte demande à Gmail le texte de ce mail. S'il ne vient pas, la fiche s'affiche sans lui et le dit : les boutons,
// eux, marchent toujours.
func (a *App) ajouterTexte(ctx context.Context, id int64, m *ligneMail) {
	if m == nil || m.Echec || a.suivi.lireTexte == nil {
		return
	}
	texte, err := a.suivi.lireTexte(ctx, a.gmail, m.De, m.Instant)
	if err != nil {
		log.Printf("texte du mail de la candidature n°%d : %v", id, err) // ni adresse, ni objet, ni texte : voir texte.go
		return
	}
	m.Texte = texte
}

func (a *App) etatDuSuivi() *etatSuivi {
	if a.suivi.relever == nil {
		return nil
	}
	a.suivi.mu.Lock()
	defer a.suivi.mu.Unlock()
	etat := a.suivi.etat
	return &etat
}

// apresEnvoi : la fin d'une phrase, qui dépend du suivi.
func (a *App) apresEnvoi() string {
	if a.suivi.relever != nil {
		return " : l'app verra chaque envoi toute seule"
	}
	return ", puis marque chaque candidature « envoyée »"
}

// suivreMails vérifie tout de suite, puis toutes les 15 minutes ou à la demande, jusqu'à l'arrêt de l'app.
func (a *App) suivreMails(ctx context.Context) {
	pas := time.NewTicker(pasDuSuivi)
	defer pas.Stop()
	for {
		a.suivi.mu.Lock()
		a.suivi.etat.EnCours = true
		a.suivi.mu.Unlock()
		etat, err := a.releverMails(ctx)
		if ctx.Err() != nil {
			return
		}
		etat.Le = a.maintenant().In(c.Paris).Format("15:04")
		if err != nil {
			log.Printf("suivi des mails : %v", err) // sans adresse ni objet : voir releverMails
			etat.Erreur = "Gmail n'a pas pu être lu à " + etat.Le + " : nouvel essai dans 15 minutes."
		}
		a.suivi.mu.Lock()
		etat.EnCours = len(a.suivi.demande) > 0 // « Vérifier maintenant » cliqué pendant ce passage : un autre suit
		a.suivi.etat = etat
		a.suivi.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-pas.C:
		case <-a.suivi.demande:
		}
	}
}

// releverMails fait une vérification et rend ce qu'elle a noté. Deux vérifications de suite donnent le même résultat en
// base : tout se décide d'après les dates déjà connues.
func (a *App) releverMails(ctx context.Context) (etatSuivi, error) {
	var etat etatSuivi
	suivies, err := a.base.ASuivre()
	if err != nil {
		return etat, err
	}
	adresses := make([]string, len(suivies))
	for i, s := range suivies {
		adresses[i] = s.Adresse
	}
	releve, err := a.suivi.relever(ctx, a.gmail, adresses, a.maintenant().Add(-profondeur))
	if err != nil {
		return etat, err
	}
	etat.Ambigus, etat.SansConversation = releve.Ambigus, releve.SansConversation
	if etat.SansConversation {
		log.Print("suivi des mails : Gmail n'a donné aucun numéro de conversation")
	}
	// Relues : la lecture de Gmail peut durer 3 minutes, et Piotr a pu changer un statut entre-temps.
	if suivies, err = a.base.ASuivre(); err != nil {
		return etat, err
	}
	for _, s := range suivies {
		if ctx.Err() != nil {
			return etat, ctx.Err()
		}
		// Une candidature en erreur n'arrête pas les autres : elle sera réessayée au prochain passage.
		if err := a.appliquer(&etat, s, releve.Envoyes[s.Adresse], releve.Recus[s.Adresse]); err != nil {
			log.Printf("suivi des mails : candidature n°%d : %v", s.ID, err)
			etat.Rates++
		}
	}
	return etat, nil
}

// appliquer note en base ce que les mails d'UNE candidature apprennent. Les deux listes vont du plus ancien au plus récent.
func (a *App) appliquer(etat *etatSuivi, s base.Suivie, envoyes []time.Time, recus []brouillons.Recu) error {
	cand := s.Candidature
	// Les envois dont Piotr a annulé le passage ne comptent plus. Une copie : DeleteFunc écrit dans la liste.
	envoyes = slices.DeleteFunc(slices.Clone(envoyes), func(le time.Time) bool { return !le.After(s.EnvoisApres) })
	// Un échec de distribution ne vaut que pour les envois d'avant lui : un mail renvoyé depuis l'efface.
	renvoye := func(echec time.Time) bool {
		return slices.ContainsFunc(envoyes, func(le time.Time) bool { return le.After(echec) })
	}
	if s.Echec && renvoye(s.VuJusquau) {
		if err := a.base.MarquerCourrierVu(cand.ID); err != nil {
			return err
		}
		cand.ReponseLe = c.Jour{}
	}
	if cand.Statut == c.AEnvoyer {
		// Un mail envoyé avant le jour du brouillon (ou de la saisie) n'est pas cette candidature.
		i := slices.IndexFunc(envoyes, func(le time.Time) bool { return !c.JourDe(le).Avant(s.Depuis) })
		if i < 0 {
			return nil // un mail reçu avant l'envoi n'a pas de rapport (une lettre d'information, par exemple)
		}
		envoyes = envoyes[i:]
		apres, err := a.base.ChangerStatut(cand.ID, c.Envoyee, c.JourDe(envoyes[0]))
		if err != nil {
			return err
		}
		cand = apres
		etat.Envois++
	}
	// Le premier mail reçu depuis l'envoi, plus récent que celui déjà noté ; puis le dernier, qui est celui à montrer.
	var premier, dernier *brouillons.Recu
	for i := range recus {
		if r := &recus[i]; !c.JourDe(r.Le).Avant(cand.EnvoyeeLe) && r.Le.After(s.VuJusquau) && !(r.Echec && renvoye(r.Le)) {
			if premier == nil {
				premier = r
			}
			dernier = r
		}
	}
	for _, le := range envoyes {
		if cand.ReponseALire() || premier != nil && !le.Before(premier.Le) {
			break // l'entreprise a répondu : ce que Piotr envoie ensuite est une conversation
		}
		jour := c.JourDe(le)
		if jour.Avant(cand.DernierContact.Plus(ecartRelance)) {
			continue
		}
		apres, err := a.base.ChangerStatut(cand.ID, c.Relancee, jour)
		if err != nil {
			return err
		}
		cand = apres
		etat.Relances++
	}
	if dernier == nil {
		return nil
	}
	etat.Recus++
	return a.base.NoterCourrier(cand.ID, base.Courrier{Le: dernier.Le, De: dernier.De, Objet: dernier.Objet, Echec: dernier.Echec})
}

// verifierMails : POST /mails, « Vérifier maintenant ». Une demande déjà en attente suffit.
func (a *App) verifierMails(w http.ResponseWriter, r *http.Request) {
	if a.suivi.relever == nil {
		a.introuvable(w, r)
		return
	}
	a.suivi.mu.Lock()
	a.suivi.etat.EnCours = true // dès la page suivante, sans attendre que la vérification démarre
	a.suivi.mu.Unlock()
	select {
	case a.suivi.demande <- struct{}{}:
	default:
	}
	http.Redirect(w, r, "/pistes", http.StatusSeeOther)
}

// mailVu : POST /candidatures/{id}/mail-vu, « Relance » : ce mail ne décide rien, la relance à J+10 reprend.
func (a *App) mailVu(w http.ResponseWriter, r *http.Request) {
	cand, ok := a.charger(w, r)
	if !ok {
		return
	}
	if err := a.base.MarquerCourrierVu(cand.ID); err != nil {
		a.erreurInterne(w, err)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/candidatures/%d", cand.ID), http.StatusSeeOther)
}
