// Tests de la page /metrics : chaque requête est comptée sous le MOTIF de sa route (jamais l'adresse
// demandée, donc ni identifiant ni nom), avec son code ; l'histogramme est cumulatif ; seul /metrics répond.
package metriques

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func site() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /candidatures/{id}", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("id") == "404" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte("fiche"))
	})
	mux.HandleFunc("POST /connexion", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusUnauthorized) })
	return mux
}

func lire(t *testing.T, h http.Handler, methode, chemin string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(methode, chemin, nil))
	return w
}

func TestMesurerEtPage(t *testing.T) {
	m := Nouvelles()
	h := m.Mesurer(site())
	lire(t, h, "GET", "/candidatures/1")
	lire(t, h, "GET", "/candidatures/Kestrel-secret")
	lire(t, h, "GET", "/candidatures/404")
	lire(t, h, "POST", "/connexion")
	lire(t, h, "GET", "/chemin/invente")

	page := m.Page(func() (int, int, error) { return 3, 1, nil })
	w := lire(t, page, "GET", "/metrics")
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != ContentType {
		t.Fatalf("/metrics : %d, %q", w.Code, w.Header().Get("Content-Type"))
	}
	corps := w.Body.String()
	for _, attendu := range []string{
		`candidatures_http_requests_total{route="GET /candidatures/{id}",code="200"} 2`,
		`candidatures_http_requests_total{route="GET /candidatures/{id}",code="404"} 1`,
		`candidatures_http_requests_total{route="POST /connexion",code="401"} 1`,
		`candidatures_http_requests_total{route="autre",code="404"} 1`,
		`candidatures_http_request_duration_seconds_bucket{le="+Inf"} 5`,
		`candidatures_http_request_duration_seconds_count 5`,
		"candidatures_candidatures 3",
		"candidatures_a_relancer 1",
	} {
		if !strings.Contains(corps, attendu+"\n") {
			t.Errorf("page sans %q :\n%s", attendu, corps)
		}
	}
	// Aucune donnée venue de la requête : ni identifiant, ni nom, ni chemin inventé.
	for _, interdit := range []string{"Kestrel", "secret", "invente", "/candidatures/1"} {
		if strings.Contains(corps, interdit) {
			t.Errorf("la page contient %q", interdit)
		}
	}
	// L'histogramme est cumulatif : 5 requêtes rapides sont déjà toutes sous la première borne.
	if !strings.Contains(corps, `candidatures_http_request_duration_seconds_bucket{le="0.005"} 5`+"\n") ||
		!strings.Contains(corps, `candidatures_http_request_duration_seconds_bucket{le="10"} 5`+"\n") {
		t.Errorf("seaux non cumulés :\n%s", corps)
	}
	// Le second port ne sert que /metrics.
	for _, chemin := range []string{"/", "/candidatures", "/metrics/x"} {
		if w := lire(t, page, "GET", chemin); w.Code != http.StatusNotFound {
			t.Errorf("%s : %d", chemin, w.Code)
		}
	}
	// Base illisible : 500, pas une page fausse.
	if w := lire(t, m.Page(func() (int, int, error) { return 0, 0, errors.New("panne") }), "GET", "/metrics"); w.Code != http.StatusInternalServerError {
		t.Errorf("base en panne : %d", w.Code)
	}
}

// http.ResponseController traverse le témoin (les envois de pièces allongent leurs délais avec lui).
func TestUnwrap(t *testing.T) {
	w := httptest.NewRecorder()
	var tw http.ResponseWriter = &temoin{ResponseWriter: w}
	if err := http.NewResponseController(tw).Flush(); err != nil {
		t.Errorf("Flush à travers le témoin : %v", err)
	}
}
