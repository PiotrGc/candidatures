// L'API de vigie (V1.5) : GET /api/relances rend les relances du jour en JSON, pour le tableau de bord du
// terminal (https://github.com/PiotrGc/vigie).
// Utilisé par : routes() (serveur.go). relancesDuJour sert aussi à l'accueil (accueil.go).
// Protégée par un jeton (en-tête « Authorization: Bearer … »), sans session ni cookie : vigie n'est pas un
// navigateur. Elle ne rend que l'entreprise et la date de relance : rien d'autre ne sort de l'app.
package web

import (
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"sort"
	"strings"

	c "github.com/PiotrGc/candidatures/internal/candidature"
)

// relancesDuJour : les candidatures à relancer le jour donné, la plus ancienne d'abord (c'est elle qui attend
// depuis le plus longtemps). La règle elle-même est Candidature.ARelancer, la même partout.
func relancesDuJour(cs []c.Candidature, jour c.Jour) []c.Candidature {
	var aRelancer []c.Candidature
	for _, cand := range cs {
		if cand.ARelancer(jour, c.DelaiRelance) {
			aRelancer = append(aRelancer, cand)
		}
	}
	sort.SliceStable(aRelancer, func(i, k int) bool { return aRelancer[i].DernierContact.Avant(aRelancer[k].DernierContact) })
	return aRelancer
}

// apiRelances : GET /api/relances. 404 si aucun jeton n'est configuré ; 401 sans le bon jeton ; sinon 200 et
// [{"entreprise":"…","date":"AAAA-MM-JJ"}] (une liste vide s'il n'y a rien à relancer).
func (a *App) apiRelances(w http.ResponseWriter, r *http.Request) {
	if a.empreinteVigie == ([32]byte{}) {
		http.NotFound(w, r)
		return
	}
	// CutPrefix : le schéma « Bearer » exactement (RFC 6750), puis le jeton. On compare les empreintes SHA-256,
	// toujours de même longueur, en temps constant : la durée de la réponse ne dit rien du jeton.
	jeton, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	empreinte := empreinteMotDePasse(jeton)
	if !ok || subtle.ConstantTimeCompare(empreinte[:], a.empreinteVigie[:]) != 1 {
		w.Header().Set("WWW-Authenticate", `Bearer realm="candidatures"`)
		http.Error(w, "jeton refusé", http.StatusUnauthorized)
		return
	}

	cs, err := a.base.Lister()
	if err != nil {
		a.erreurInterne(w, err)
		return
	}
	jour := a.aujourdhui()
	type relance struct {
		Entreprise string `json:"entreprise"`
		Date       string `json:"date"`
	}
	sortie := []relance{} // jamais nil : une liste vide s'écrit « [] », pas « null »
	for _, cand := range relancesDuJour(cs, jour) {
		le, _ := cand.RelanceLe(c.DelaiRelance) // toujours connue : ARelancer l'a déjà vérifié
		sortie = append(sortie, relance{Entreprise: cand.Entreprise, Date: le.String()})
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store") // des données personnelles : aucune copie en cache
	_ = json.NewEncoder(w).Encode(sortie)       // une erreur ici : la connexion est déjà coupée, rien à faire
}
