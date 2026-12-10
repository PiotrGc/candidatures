// Tests des règles des pistes : quelles adresses sont gardées, dans quel ordre, lesquelles sont refusées
// (nominatives, noreply, dpo, presse, autre domaine, adresse cachée par Cloudflare), et comment on devine
// le site d'une entreprise. Toutes les entreprises et adresses sont fictives.
package pistes

import (
	"net/url"
	"reflect"
	"testing"
)

func TestDomaineRacine(t *testing.T) {
	for hote, attendu := range map[string]string{
		"www.atelier-nord.fr": "atelier-nord.fr", "atelier-nord.fr": "atelier-nord.fr", "Jobs.Kestrel.COM": "kestrel.com",
		"paris.lumen.co.uk": "lumen.co.uk", "kestrel.fr:443": "kestrel.fr", "kestrel.fr.": "kestrel.fr",
	} {
		if got := DomaineRacine(hote); got != attendu {
			t.Errorf("DomaineRacine(%q) = %q, attendu %q", hote, got, attendu)
		}
	}
}

func TestAdresseAcceptable(t *testing.T) {
	d := "atelier-nord.fr"
	for adresse, ok := range map[string]bool{
		"recrutement@atelier-nord.fr":       true,
		"rh@atelier-nord.fr":                true,
		"contact@atelier-nord.fr":           true,
		"Contact@Atelier-Nord.FR":           true,
		"jobs@paris.atelier-nord.fr":        true, // un sous-domaine du même site
		"hello@atelier-nord.fr":             true,
		"jean.dupont@atelier-nord.fr":       false, // nominative (RGPD)
		"j.dupont@atelier-nord.fr":          false,
		"jean-dupont@atelier-nord.fr":       false,
		"noreply@atelier-nord.fr":           false,
		"no-reply@atelier-nord.fr":          false,
		"dpo@atelier-nord.fr":               false,
		"presse@atelier-nord.fr":            false,
		"compta@atelier-nord.fr":            false,
		"sales@atelier-nord.fr":             false, // une boîte commerciale, pas un recrutement
		"commercial@atelier-nord.fr":        false,
		"contact@autre-societe.fr":          false, // pas le domaine de l'entreprise
		"contact@atelier-nord.fr.pirate.io": false,
		"logo@2x.png":                       false,
		"contact+promo@atelier-nord.fr":     false,
		"contact@atelier-nord.fr ; x":       false,
		"pas une adresse":                   false,
	} {
		if got := AdresseAcceptable(adresse, d); got != ok {
			t.Errorf("AdresseAcceptable(%q) = %v, attendu %v", adresse, got, ok)
		}
	}
}

func TestAdressesDe(t *testing.T) {
	html := `<p>Écrivez-nous : contact@atelier-nord.fr ou à <a href="mailto:recrutement%40atelier-nord.fr?subject=Candidature">notre équipe RH</a>.</p>
	<p>Jean Dupont, gérant : jean.dupont@atelier-nord.fr. Presse : presse@atelier-nord.fr. Un partenaire : contact@autre.fr</p>
	<a href="/cdn-cgi/l/email-protection#c4b6a1a7b6b1adb0a5a9a1aab084a5b0a1a8ada1b6e9aaabb6a0eaa2b6" data-cfemail="c4b6a1a7b6b1adb0a5a9a1aab084a5b0a1a8ada1b6e9aaabb6a0eaa2b6">[email&#160;protected]</a>
	<img src="logo@2x.png"> Contact@Atelier-Nord.fr`
	got := AdressesDe(html, "atelier-nord.fr")
	// Recrutement d'abord, puis contact ; une seule fois chacune ; ni la personne, ni la presse, ni l'autre
	// domaine, ni l'adresse cachée par Cloudflare (data-cfemail : jamais décodée).
	attendu := []string{"recrutement@atelier-nord.fr", "contact@atelier-nord.fr"}
	if !reflect.DeepEqual(got, attendu) {
		t.Errorf("AdressesDe = %v, attendu %v", got, attendu)
	}
	if got := AdressesDe(`<a data-cfemail="c4b6a1a7">[email protected]</a>`, "atelier-nord.fr"); len(got) != 0 {
		t.Errorf("adresse cachée récupérée : %v", got)
	}
}

func TestPagesUtiles(t *testing.T) {
	base, _ := url.Parse("https://www.atelier-nord.fr/")
	html := `<a href="/contact">Nous contacter</a> <a href="https://www.atelier-nord.fr/carrieres#offres">Carrières</a>
	<a href="/blog">Blog</a> <a href="https://autre.fr/contact">Partenaire</a> <a href="http://www.atelier-nord.fr/mentions-legales">Mentions</a>
	<a href='/rejoignez-nous'>Rejoignez-nous</a> <a href="/contact">Contact (bas de page)</a> <a href="mailto:x@y.fr">contact</a>`
	got := PagesUtiles(html, base, 5)
	// Le même site seulement, en https, sans fragment, sans doublon ; ni le blog, ni un autre site.
	attendu := []string{"https://www.atelier-nord.fr/contact", "https://www.atelier-nord.fr/carrieres", "https://www.atelier-nord.fr/rejoignez-nous"}
	if !reflect.DeepEqual(got, attendu) {
		t.Errorf("PagesUtiles = %v, attendu %v", got, attendu)
	}
	if got := PagesUtiles(html, base, 1); len(got) != 1 {
		t.Errorf("max 1 : %v", got)
	}
}

func TestDomainesPossibles(t *testing.T) {
	for nom, attendu := range map[string][]string{
		"ATELIER NORD SAS":     {"atelier-nord.fr", "ateliernord.fr", "atelier-nord.com", "ateliernord.com"},
		"Kestrel":              {"kestrel.fr", "kestrel.com"},
		"Société Lumière":      {"lumiere.fr", "lumiere.com"},
		"SARL":                 nil,
		"COMPAGNIE IBM FRANCE": {"ibm.fr", "ibm.com"},
		"A B":                  nil, // « a-b » et « ab » : trop courts
	} {
		if got := DomainesPossibles(nom); len(got) != len(attendu) || (len(got) > 0 && !reflect.DeepEqual(got, attendu)) {
			t.Errorf("DomainesPossibles(%q) = %v, attendu %v", nom, got, attendu)
		}
	}
}

func TestDomainesAvecSigle(t *testing.T) {
	got := DomainesPossibles("OFFICE NATIONAL D'INFORMATION SUR LES ENSEIGNEMENTS", "ONISEP")
	if len(got) < 2 || got[0] != "onisep.fr" || got[len(got)/2] != "onisep.com" {
		t.Errorf("le sigle d'abord : %v", got)
	}
}

func TestPageDeLEntreprise(t *testing.T) {
	if !PageDeLEntreprise(`<title>Atelier Nord – conseil</title>`, "ATELIER NORD SAS") {
		t.Error("la page de l'entreprise refusée")
	}
	if PageDeLEntreprise(`<title>Bienvenue</title>`, "ATELIER NORD") {
		t.Error("une page sans son nom acceptée")
	}
	if !PageDeLEntreprise(`<title>Sopra Steria</title>`, "SOPRA STERIA INFRASTRUCTURE & SECURITY SERVICES") {
		t.Error("un nom long, reconnu par ses deux premiers mots, refusé")
	}
	if PageDeLEntreprise(`<title>Le Bon</title>`, "LE BON COIN DES AFFAIRES") {
		t.Error("deux premiers mots trop courts acceptés")
	}
	if PageDeLEntreprise(`ateliernord.fr : this domain is for sale`, "ATELIER NORD") {
		t.Error("un domaine à vendre accepté")
	}
}
