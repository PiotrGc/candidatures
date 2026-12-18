// Les entreprises, depuis l'API officielle recherche-entreprises.api.gouv.fr (V1.1). Une API publique de
// l'État, sans clé : 7 appels par seconde au plus (le navigateur fait une pause entre deux appels).
// Utilisé par : la recherche de pistes (internal/web), qui passe ensuite chaque entreprise à TrouverPiste.
package pistes

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// API : l'adresse de l'API. Une variable pour les tests seulement.
var API = "https://recherche-entreprises.api.gouv.fr/search"

// Les filtres (décision de Piotr, 10/12/2026) :
//   - codesNAF : le numérique (édition de logiciels, conseil et programmation, infogérance, traitement
//     de données, autres services informatiques) ;
//   - tranches : 3 salariés et plus (le code 02 est « 3 à 5 salariés ») ;
//   - DepartementsIDF : l'Île-de-France.
const (
	codesNAF = "58.29C,62.01Z,62.02A,62.02B,62.03Z,62.09Z,63.11Z"
	tranches = "02,03,11,12,21,22,31,32,41,42,51,52,53"
)

// DepartementsIDF : les départements d'Île-de-France, dans l'ordre de leur numéro.
var DepartementsIDF = []string{"75", "77", "78", "91", "92", "93", "94", "95"}

// Entreprise : ce que l'app garde d'un résultat de l'API.
type Entreprise struct {
	Siren, Nom, Ville string
	Sigle             string // souvent le nom de domaine (« ONISEP » → onisep.fr) ; vide s'il n'y en a pas
}

// resultat : la partie de la réponse de l'API que l'app lit.
type resultat struct {
	Siren      string `json:"siren"`
	NomComplet string `json:"nom_complet"`
	RaisonSoc  string `json:"nom_raison_sociale"`
	Etat       string `json:"etat_administratif"`
	Diffusion  string `json:"statut_diffusion"`
	Sigle      string `json:"sigle"`
	Siege      struct {
		Departement string `json:"departement"`
		Commune     string `json:"libelle_commune"`
	} `json:"siege"`
}

type reponseAPI struct {
	Resultats  []resultat `json:"results"`
	TotalPages int        `json:"total_pages"`
}

// Entreprises : une page de résultats (25 entreprises au plus) pour un département. Rend les entreprises
// gardées et le nombre de pages. Sont écartées : une entreprise cessée, non diffusible, ou dont le siège n'est
// pas en Île-de-France.
// Le drapeau opposition_diffusion_commerciale (l'entreprise refuse que ses données servent à de la
// prospection commerciale) n'est PAS un filtre : décision de Piotr du 10/12/2026, une candidature spontanée
// n'étant pas une vente. Il écartait 21 entreprises sur 25.
func (n *Navigateur) Entreprises(ctx context.Context, departement string, page int) ([]Entreprise, int, error) {
	if !dansIDF(departement) || page < 1 || page > 400 {
		return nil, 0, fmt.Errorf("département %q ou page %d invalide", departement, page)
	}
	q := url.Values{}
	q.Set("activite_principale", codesNAF)
	q.Set("departement", departement)
	q.Set("tranche_effectif_salarie", tranches)
	q.Set("etat_administratif", "A")
	q.Set("per_page", "25")
	q.Set("page", strconv.Itoa(page))
	// Un appel à la fois, et une pause après : la limite de l'API (7 par seconde) vaut pour toute l'app.
	n.mu.Lock()
	corps, _, statut, _, err := n.obtenir(ctx, API+"?"+q.Encode(), "application/json", "")
	time.Sleep(n.pause)
	n.mu.Unlock()
	if err != nil {
		return nil, 0, err
	}
	if statut != http.StatusOK {
		return nil, 0, fmt.Errorf("API : réponse %d", statut)
	}
	var r reponseAPI
	if err := json.Unmarshal(corps, &r); err != nil {
		return nil, 0, fmt.Errorf("API : réponse illisible : %w", err)
	}
	var gardees []Entreprise
	for _, e := range r.Resultats {
		if e.Etat != "A" || e.Diffusion != "O" || !dansIDF(e.Siege.Departement) || len(e.Siren) != 9 {
			continue
		}
		nom := e.RaisonSoc
		if nom == "" {
			nom = e.NomComplet
		}
		gardees = append(gardees, Entreprise{Siren: e.Siren, Nom: Joli(nom), Ville: Joli(e.Siege.Commune), Sigle: e.Sigle})
	}
	return gardees, r.TotalPages, nil
}

func dansIDF(d string) bool {
	for _, x := range DepartementsIDF {
		if x == d {
			return true
		}
	}
	return false
}

// Joli : « ATELIER NORD » → « Atelier Nord ». L'API écrit les noms en capitales ; un nom déjà en minuscules
// (« Kestrel Labs ») est gardé tel quel.
func Joli(nom string) string {
	nom = strings.Join(strings.Fields(nom), " ")
	if nom != strings.ToUpper(nom) {
		return nom
	}
	mots := strings.Fields(strings.ToLower(nom))
	for i, m := range mots {
		r := []rune(m)
		r[0] = []rune(strings.ToUpper(string(r[0])))[0]
		mots[i] = string(r)
	}
	return strings.Join(mots, " ")
}
