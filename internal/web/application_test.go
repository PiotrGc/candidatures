// Tests de la version application (V1.8) : ce que lit le navigateur pour l'installer, et ce que le service worker garde.
// Son comportement (hors ligne, page 502) se teste dans un vrai navigateur : e2e/application.spec.js.
package web

import (
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

// TestManifeste : le JSON est valide, l'app démarre à l'accueil, et chaque icône existe à la taille annoncée.
func TestManifeste(t *testing.T) {
	e := nouvelEssai(t)
	if !strings.Contains(e.get("/connexion").corps, `<link rel="manifest" href="/statique/app.webmanifest">`) {
		t.Error("la page ne donne pas l'adresse du manifeste")
	}
	var m struct {
		StartURL string `json:"start_url"`
		Scope    string `json:"scope"`
		Display  string `json:"display"`
		Icons    []struct{ Src, Sizes, Type string }
	}
	if err := json.Unmarshal([]byte(e.get("/statique/app.webmanifest").corps), &m); err != nil {
		t.Fatal(err)
	}
	if m.StartURL != "/" || m.Scope != "/" || m.Display != "standalone" || len(m.Icons) != 3 {
		t.Errorf("manifeste : %+v", m)
	}
	for _, icone := range m.Icons {
		r := e.get(icone.Src)
		if r.statut != http.StatusOK || r.entete.Get("Content-Type") != icone.Type || len(r.corps) < 24 {
			t.Errorf("%s : %d, %q", icone.Src, r.statut, r.entete.Get("Content-Type"))
			continue
		}
		// Un PNG écrit sa largeur sur 4 octets, à partir du 17e.
		largeur := int(r.corps[18])<<8 | int(r.corps[19])
		if !strings.HasPrefix(icone.Sizes, map[int]string{192: "192x", 512: "512x"}[largeur]) || largeur == 0 {
			t.Errorf("%s : %d pixels de large, annoncé %s", icone.Src, largeur, icone.Sizes)
		}
	}
}

// TestServiceWorker : servi à la racine (sinon il ne verrait pas les pages), avec le droit de les demander, et une
// version qui change avec l'apparence, pour que la page hors ligne gardée suive.
func TestServiceWorker(t *testing.T) {
	e := nouvelEssai(t)
	version := func() string {
		t.Helper()
		r := e.get("/sw.js")
		if r.statut != http.StatusOK || r.entete.Get("Content-Type") != "text/javascript; charset=utf-8" || r.entete.Get("Cache-Control") != "no-cache" {
			t.Fatalf("/sw.js : %d, %v", r.statut, r.entete)
		}
		if csp := r.entete.Get("Content-Security-Policy"); csp != politiqueServiceWorker {
			t.Errorf("CSP de /sw.js : %q", csp)
		}
		v := regexp.MustCompile(`^const VERSION = "([0-9a-f]{16})";\n`).FindStringSubmatch(r.corps)
		if v == nil {
			t.Fatalf("/sw.js ne commence pas par sa version : %.80q", r.corps)
		}
		return v[1]
	}
	avant := version()
	if version() != avant {
		t.Error("la version change sans raison : l'app serait réinstallée à chaque visite")
	}
	e.connecter()
	attendre(t, "réglages", e.post("/reglages", url.Values{"mode": {"clair"}, "theme": {"sable"}, "accent": {"prune"}}), http.StatusSeeOther, "/reglages/apparence")
	if version() == avant {
		t.Error("nouveau thème, même version : la page hors ligne garderait l'ancien")
	}
}

// TestRienDePriveGarde : tout ce que le service worker garde sur l'appareil s'ouvre SANS session. Une adresse privée
// ajoutée à la liste renverrait vers la connexion, et ferait échouer ce test.
func TestRienDePriveGarde(t *testing.T) {
	e := nouvelEssai(t)
	liste := regexp.MustCompile(`const GARDES = \[(.*)\];`).FindStringSubmatch(e.get("/sw.js").corps)
	if liste == nil {
		t.Fatal("liste GARDES introuvable dans sw.js")
	}
	gardes := regexp.MustCompile(`'([^']+)'`).FindAllStringSubmatch(liste[1], -1)
	if len(gardes) != 4 {
		t.Errorf("%d adresses gardées, attendu 4 : %s", len(gardes), liste[1])
	}
	for _, g := range gardes {
		if r := e.get(g[1]); r.statut != http.StatusOK {
			t.Errorf("%s : %d sans session, attendu 200", g[1], r.statut)
		}
	}
}
