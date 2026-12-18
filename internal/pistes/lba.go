// La bonne alternance (V1.4) : l'API publique de l'État pour l'apprentissage. Sa recherche renvoie des
// « recruteurs » : des entreprises repérées comme susceptibles de recruter en alternance, sans offre publiée,
// à qui une candidature spontanée a de bonnes chances. Mieux ciblées que l'annuaire des entreprises (api.go).
// Elles n'ont ni site ni e-mail (vérifié le 17/12/2026) : l'app les traite comme les autres, en devinant le
// site d'après le nom (chercheur.go).
// Une clé d'API gratuite (compte sur api.apprentissage.beta.gouv.fr, clé « production »), écrite par Piotr
// dans un secret Docker. Limite : 60 appels par minute. Doc : https://api.apprentissage.beta.gouv.fr/fr/documentation-technique
// Utilisé par : internal/web (pistes.go).
package pistes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// LBA : l'adresse de la recherche. Une variable pour les tests seulement.
var LBA = "https://api.apprentissage.beta.gouv.fr/api/job/v1/search"

// romesLBA : les métiers de l'informatique (codes ROME de France Travail) : études et développement,
// conseil en systèmes d'information, production et exploitation, expertise et support, direction des SI.
// Un appel par métier : chacun rend au plus 150 recruteurs (264 distincts dans le 92 au lieu de 150).
var romesLBA = []string{"M1805", "M1806", "M1810", "M1802", "M1801"}

// pauseLBA : entre deux appels, pour rester sous les 60 appels par minute.
var pauseLBA = 1100 * time.Millisecond

// ErrSansCleLBA : pas de clé d'API.
var ErrSansCleLBA = errors.New("il manque la clé de La bonne alternance (dans le homelab : -lba-cle et son secret)")

type reponseLBA struct {
	Recruteurs []struct {
		Lieu struct {
			Nom     string `json:"name"`
			Marque  string `json:"brand"`
			Siret   string `json:"siret"`
			Adresse struct {
				Texte string `json:"address"`
			} `json:"location"`
		} `json:"workplace"`
	} `json:"recruiters"`
}

// codePostalVille : « 17 place des Reflets 92400 COURBEVOIE » → « 92400 », « COURBEVOIE ».
var codePostalVille = regexp.MustCompile(`\b(\d{5})\s+([^\d,]+)$`)

// RecruteursLBA : les recruteurs de La bonne alternance d'un département d'Île-de-France, pour les métiers de
// l'informatique, sans doublon (le même SIREN pour plusieurs métiers, ou plusieurs établissements).
func (n *Navigateur) RecruteursLBA(ctx context.Context, cle, departement string) ([]Entreprise, error) {
	if cle == "" {
		return nil, ErrSansCleLBA
	}
	if !dansIDF(departement) {
		return nil, fmt.Errorf("département %q invalide", departement)
	}
	vus := map[string]bool{}
	var es []Entreprise
	for _, rome := range romesLBA {
		q := url.Values{"romes": {rome}, "departements": {departement}}
		// Un appel à la fois pour toute l'app, comme pour l'annuaire, et une pause après.
		n.mu.Lock()
		corps, _, statut, _, err := n.obtenir(ctx, LBA+"?"+q.Encode(), "application/json", cle)
		time.Sleep(pauseLBA)
		n.mu.Unlock()
		switch {
		case err != nil:
			return es, err
		case statut == http.StatusUnauthorized || statut == http.StatusForbidden:
			return es, errors.New("La bonne alternance refuse la clé : vérifie-la ou recrée-la sur ton compte")
		case statut != http.StatusOK:
			return es, fmt.Errorf("La bonne alternance : réponse %d", statut)
		}
		var r reponseLBA
		if err := json.Unmarshal(corps, &r); err != nil {
			return es, fmt.Errorf("La bonne alternance : réponse illisible : %w", err)
		}
		for _, rec := range r.Recruteurs {
			l := rec.Lieu
			if len(l.Siret) != 14 || strings.Trim(l.Siret, "0123456789") != "" || vus[l.Siret[:9]] {
				continue
			}
			m := codePostalVille.FindStringSubmatch(strings.TrimSpace(l.Adresse.Texte))
			if m == nil || !dansIDF(m[1][:2]) {
				continue // hors d'Île-de-France, ou une adresse illisible
			}
			nom := l.Marque
			if nom == "" {
				nom = l.Nom
			}
			if strings.TrimSpace(nom) == "" {
				continue
			}
			vus[l.Siret[:9]] = true
			es = append(es, Entreprise{Siren: l.Siret[:9], Nom: Joli(nom), Ville: Joli(m[2])})
		}
	}
	return es, nil
}
