// Tests de La bonne alternance (V1.4), contre un faux serveur : la clé envoyée, un appel par métier, les
// doublons et les entreprises hors d'Île-de-France écartés, une clé refusée dite clairement.
package pistes

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestRecruteursLBA(t *testing.T) {
	appels := map[string]int{}
	srv, _ := essai(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer cle-fictive" {
			http.Error(w, "{}", http.StatusUnauthorized)
			return
		}
		rome := r.URL.Query().Get("romes")
		appels[rome]++
		if r.URL.Query().Get("departements") != "92" {
			t.Errorf("département : %q", r.URL.Query().Get("departements"))
		}
		// Le même recruteur revient pour deux métiers ; un autre est à Lyon ; un SIRET est faux.
		// nosemgrep: go.lang.security.audit.xss.no-fprintf-to-responsewriter.no-fprintf-to-responsewriter -- faux serveur httptest, corps constant
		fmt.Fprintf(w, `{"jobs":[],"recruiters":[
			{"workplace":{"name":"ATELIER NORD","siret":"10000000100012","location":{"address":"1 rue de la Paix 92100 BOULOGNE-BILLANCOURT"}}},
			{"workplace":{"name":"KESTREL","brand":"Kestrel Labs","siret":"20000000200015","location":{"address":"2 quai Est 92000 NANTERRE"}}},
			{"workplace":{"name":"LYON SOFT","siret":"30000000300018","location":{"address":"3 rue Neuve 69001 LYON"}}},
			{"workplace":{"name":"FAUX","siret":"12AB","location":{"address":"4 rue X 92000 NANTERRE"}}},
			{"workplace":{"name":"%s ONLY","siret":"4000000040002%d","location":{"address":"5 rue Y 92400 COURBEVOIE"}}}
		]}`, rome, len(appels))
	}), nil)
	ancien, anciennePause := LBA, pauseLBA
	LBA, pauseLBA = srv.URL+"/search", 0
	t.Cleanup(func() { LBA, pauseLBA = ancien, anciennePause })
	nav := nouveau(seulement(srv), srv.Client().Transport.(*http.Transport).TLSClientConfig, 0)

	es, err := nav.RecruteursLBA(context.Background(), "cle-fictive", "92")
	if err != nil {
		t.Fatal(err)
	}
	if len(appels) != len(romesLBA) {
		t.Errorf("appels par métier : %v", appels)
	}
	// Atelier Nord et Kestrel une fois chacun, et un seul « ONLY » : ses SIRET changent à chaque métier,
	// mais c'est la même entreprise (le SIREN 400000004). Sans le dédoublonnage : 15.
	if len(es) != 3 {
		t.Errorf("%d recruteurs, attendu 3 : %+v", len(es), es)
	}
	noms := map[string]string{}
	for _, e := range es {
		noms[e.Siren] = e.Nom + " / " + e.Ville
	}
	if noms["100000001"] != "Atelier Nord / Boulogne-billancourt" || noms["200000002"] != "Kestrel Labs / Nanterre" {
		t.Errorf("recruteurs : %v", noms)
	}
	if _, ok := noms["300000003"]; ok {
		t.Error("une entreprise de Lyon gardée")
	}
	for _, e := range es {
		if strings.Contains(e.Nom, "Faux") {
			t.Errorf("SIRET faux gardé : %+v", e)
		}
	}
	if _, err := nav.RecruteursLBA(context.Background(), "mauvaise", "92"); err == nil || !strings.Contains(err.Error(), "refuse la clé") {
		t.Errorf("clé refusée : %v", err)
	}
	if _, err := nav.RecruteursLBA(context.Background(), "", "92"); err != ErrSansCleLBA {
		t.Errorf("sans clé : %v", err)
	}
	if _, err := nav.RecruteursLBA(context.Background(), "cle-fictive", "69"); err == nil {
		t.Error("département hors d'Île-de-France accepté")
	}
}
