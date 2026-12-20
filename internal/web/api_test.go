// Tests de l'API de vigie (V1.5) : GET /api/relances rend les relances du jour à qui montre le bon jeton, et à
// personne d'autre. Le jeton est tiré au hasard à chaque test : aucun secret n'est écrit dans le dépôt.
package web

import (
	"crypto/rand"
	"net/http"
	"strings"
	"testing"
)

// apiRelances envoie GET /api/relances avec l'en-tête Authorization donné (vide : pas d'en-tête).
func (e *essai) apiRelances(autorisation string) reponse {
	e.t.Helper()
	req, _ := http.NewRequest("GET", e.srv.URL+"/api/relances", nil)
	if autorisation != "" {
		req.Header.Set("Authorization", autorisation)
	}
	return e.envoyer(req)
}

func TestAPIRelancesFermeeSansJeton(t *testing.T) {
	// Sans -jeton-vigie, la route n'existe pas : même un « Bearer » vide n'y entre pas.
	e := nouvelEssai(t)
	for _, a := range []string{"", "Bearer ", "Bearer x"} {
		if r := e.apiRelances(a); r.statut != http.StatusNotFound {
			t.Errorf("sans jeton configuré, %q : %d, attendu 404", a, r.statut)
		}
	}
}

func TestAPIRelances(t *testing.T) {
	jeton := rand.Text()
	e := nouvelEssai(t, func(c *Config) { c.JetonVigie = jeton })
	e.connecter()
	e.envoyerCandidature("Atelier Nord", "LinkedIn", "2026-11-27") // il y a 10 jours : à relancer aujourd'hui
	e.envoyerCandidature("Brume Cloud", "LinkedIn", "2026-11-28")  // il y a 9 jours : pas encore
	e.envoyerCandidature("Kestrel", "LinkedIn", "2026-11-20")      // il y a 17 jours : à relancer, la plus ancienne

	// Refusés : pas d'en-tête (alors que le client a un cookie de session), mauvais jeton, mauvais schéma.
	for _, a := range []string{"", "Bearer " + jeton + "x", "Basic " + jeton, jeton, "bearer " + jeton} {
		r := e.apiRelances(a)
		if r.statut != http.StatusUnauthorized || strings.Contains(r.corps, "Atelier") {
			t.Errorf("%q : %d %q, attendu 401 sans données", a, r.statut, r.corps)
		}
		if r.entete.Get("WWW-Authenticate") == "" {
			t.Errorf("%q : un 401 doit dire comment s'authentifier (WWW-Authenticate)", a)
		}
	}

	r := e.apiRelances("Bearer " + jeton)
	if r.statut != http.StatusOK {
		t.Fatalf("bon jeton : %d %q", r.statut, r.corps)
	}
	// Seulement l'entreprise et la date de relance, la plus ancienne d'abord (comme l'accueil).
	attendu := `[{"entreprise":"Kestrel","date":"2026-11-30"},{"entreprise":"Atelier Nord","date":"2026-12-07"}]` + "\n"
	if r.corps != attendu {
		t.Errorf("corps %q, attendu %q", r.corps, attendu)
	}
	if ct := r.entete.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("Content-Type %q", ct)
	}
	if r.entete.Get("Cache-Control") != "no-store" || r.entete.Get("Set-Cookie") != "" {
		t.Error("la réponse ne doit être ni gardée en cache, ni ouvrir une session")
	}
}

func TestAPIRelancesListeVide(t *testing.T) {
	jeton := rand.Text()
	e := nouvelEssai(t, func(c *Config) { c.JetonVigie = jeton })
	if r := e.apiRelances("Bearer " + jeton); r.statut != http.StatusOK || r.corps != "[]\n" {
		t.Errorf("aucune relance : %d %q, attendu 200 « [] »", r.statut, r.corps)
	}
}

func TestLeJetonDeVigieNOuvreRienDAutre(t *testing.T) {
	jeton := rand.Text()
	e := nouvelEssai(t, func(c *Config) { c.JetonVigie = jeton })
	// Pas de session : le jeton seul ne doit ouvrir aucune page de l'app.
	for _, chemin := range []string{"/", "/candidatures", "/export.json", "/reglages"} {
		req, _ := http.NewRequest("GET", e.srv.URL+chemin, nil)
		req.Header.Set("Authorization", "Bearer "+jeton)
		if r := e.envoyer(req); r.statut != http.StatusSeeOther || r.entete.Get("Location") != "/connexion" {
			t.Errorf("%s avec le jeton : %d vers %q, attendu la connexion", chemin, r.statut, r.entete.Get("Location"))
		}
	}
}
