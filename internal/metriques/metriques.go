// Package metriques : la page /metrics de l'app (V0.5), au format texte de Prometheus, écrite à la main
// comme dans serveur-http et kv-go (pas de client_golang : une dépendance pour 100 lignes).
// Utilisé par : cmd/candidatures, qui entoure le site de Mesurer et sert Page sur un second port
// (-adresse-metriques), que seul Prometheus joint (réseau à part dans le homelab, V0.6).
//
// Ce qui est compté : les requêtes par route et par code, et leur durée. La route est le MOTIF du routeur
// (« GET /candidatures/{id} »), jamais l'adresse demandée : pas d'identifiant, pas de nom d'entreprise, pas
// de chemin inventé par un visiteur, et un nombre de séries fixé par le code. Plus le nombre de candidatures.
//
// Le format (version 0.0.4) : https://prometheus.io/docs/instrumenting/exposition_formats/
package metriques

import (
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"sync"
	"time"
)

// ContentType : l'en-tête que Prometheus attend pour le format texte.
const ContentType = "text/plain; version=0.0.4; charset=utf-8"

// bornes : les seaux de l'histogramme des durées, en secondes (ceux de Prometheus par défaut).
var bornes = []float64{.005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10}

// cle : une série du compteur de requêtes.
type cle struct{ route, code string }

// Metriques : les compteurs, protégés par un verrou (une requête à la fois les touche, très brièvement).
type Metriques struct {
	mu       sync.Mutex
	requetes map[cle]uint64
	seaux    []uint64 // len(bornes)+1 : le dernier compte ce qui dépasse toutes les bornes (+Inf)
	somme    float64
	nombre   uint64
}

// Nouvelles rend des métriques à zéro.
func Nouvelles() *Metriques {
	return &Metriques{requetes: map[cle]uint64{}, seaux: make([]uint64, len(bornes)+1)}
}

// temoin : un ResponseWriter qui retient le code envoyé. Une page qui écrit sans appeler WriteHeader part
// en 200 : t.code reste alors à 0, et Mesurer compte 200.
type temoin struct {
	http.ResponseWriter
	code int
}

func (t *temoin) WriteHeader(code int) {
	if t.code == 0 {
		t.code = code
	}
	t.ResponseWriter.WriteHeader(code)
}

// Unwrap : http.ResponseController (les délais allongés des envois, internal/web) trouve la vraie réponse.
func (t *temoin) Unwrap() http.ResponseWriter { return t.ResponseWriter }

// Mesurer compte chaque requête qui traverse suivant. Le routeur de Go écrit le motif choisi dans
// r.Pattern, sur la requête même : il est lu après coup. Vide (requête refusée avant le routeur, par la
// protection contre les autres origines par exemple) : « autre ».
func (m *Metriques) Mesurer(suivant http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		debut := time.Now()
		t := &temoin{ResponseWriter: w}
		suivant.ServeHTTP(t, r)
		route := r.Pattern
		if route == "" {
			route = "autre"
		}
		if t.code == 0 {
			t.code = http.StatusOK
		}
		duree := time.Since(debut).Seconds()
		m.mu.Lock()
		m.requetes[cle{route, strconv.Itoa(t.code)}]++
		m.seaux[sort.SearchFloat64s(bornes, duree)]++
		m.somme += duree
		m.nombre++
		m.mu.Unlock()
	})
}

// Ecrire écrit la page, avec le nombre de candidatures donné, et celui des candidatures à relancer (V1.2 :
// l'alerte « relance » du homelab).
func (m *Metriques) Ecrire(w io.Writer, candidatures, aRelancer int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	fmt.Fprintln(w, "# HELP candidatures_http_requests_total Requêtes reçues, par route (motif du routeur) et code.")
	fmt.Fprintln(w, "# TYPE candidatures_http_requests_total counter")
	cles := make([]cle, 0, len(m.requetes))
	for k := range m.requetes {
		cles = append(cles, k)
	}
	// Un ordre fixe : deux lectures de suite donnent la même page.
	sort.Slice(cles, func(i, j int) bool {
		return cles[i].route < cles[j].route || cles[i].route == cles[j].route && cles[i].code < cles[j].code
	})
	for _, k := range cles {
		// %q échappe les guillemets et les barres obliques inverses, comme le veut le format.
		fmt.Fprintf(w, "candidatures_http_requests_total{route=%q,code=%q} %d\n", k.route, k.code, m.requetes[k])
	}
	fmt.Fprintln(w, "# HELP candidatures_http_request_duration_seconds Durée des requêtes, en secondes.")
	fmt.Fprintln(w, "# TYPE candidatures_http_request_duration_seconds histogram")
	var cumul uint64
	for i, b := range bornes {
		cumul += m.seaux[i]
		fmt.Fprintf(w, "candidatures_http_request_duration_seconds_bucket{le=%q} %d\n", strconv.FormatFloat(b, 'g', -1, 64), cumul)
	}
	fmt.Fprintf(w, "candidatures_http_request_duration_seconds_bucket{le=\"+Inf\"} %d\n", m.nombre)
	fmt.Fprintf(w, "candidatures_http_request_duration_seconds_sum %s\n", strconv.FormatFloat(m.somme, 'g', -1, 64))
	fmt.Fprintf(w, "candidatures_http_request_duration_seconds_count %d\n", m.nombre)
	fmt.Fprintln(w, "# HELP candidatures_candidatures Candidatures en base.")
	fmt.Fprintln(w, "# TYPE candidatures_candidatures gauge")
	fmt.Fprintf(w, "candidatures_candidatures %d\n", candidatures)
	fmt.Fprintln(w, "# HELP candidatures_a_relancer Candidatures à relancer aujourd'hui (envoyées ou relancées il y a 10 jours ou plus, sans réponse).")
	fmt.Fprintln(w, "# TYPE candidatures_a_relancer gauge")
	fmt.Fprintf(w, "candidatures_a_relancer %d\n", aRelancer)
}

// Page : le site du second port. GET /metrics seulement, tout le reste en 404. compter lit le nombre de
// candidatures et de candidatures à relancer ; s'il échoue, la page répond 500 (Prometheus marque alors la
// cible en panne).
func (m *Metriques) Page(compter func() (total, aRelancer int, err error)) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /metrics", func(w http.ResponseWriter, r *http.Request) {
		n, aRelancer, err := compter()
		if err != nil {
			http.Error(w, "base illisible", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", ContentType)
		m.Ecrire(w, n, aRelancer)
	})
	return mux
}
