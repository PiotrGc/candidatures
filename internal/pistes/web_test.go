// Tests du navigateur (S14, SSRF) et de l'API : une adresse interne n'est jamais ouverte, ni directement,
// ni par une redirection ; les limites (HTTPS, redirections, taille, HTML, robots.txt) tiennent ; l'API
// écarte les entreprises qui s'opposent à la prospection. Tous les serveurs sont locaux, les données fictives.
package pistes

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
)

func TestAdresseInterdite(t *testing.T) {
	for ip, interdite := range map[string]bool{
		"127.0.0.1": true, "10.213.40.2": true, "172.17.0.1": true, "192.168.1.16": true, "169.254.169.254": true,
		"100.76.156.79": true, // une adresse Tailscale
		"0.0.0.0":       true, "255.255.255.255": true, "224.0.0.1": true, "::1": true, "fd7a:115c:a1e0::1": true,
		"fe80::1": true, "::ffff:127.0.0.1": true, "64:ff9b::7f00:1": true, "2002:7f00:1::1": true, "2001:0:4136:e378:8000:63bf:3fff:fdd2": true, "192.0.2.10": true,
		"1.1.1.1": false, "151.101.1.140": false, "2606:4700:4700::1111": false,
	} {
		if got := AdresseInterdite(netip.MustParseAddr(ip)); got != interdite {
			t.Errorf("AdresseInterdite(%s) = %v, attendu %v", ip, got, interdite)
		}
	}
}

// La règle de l'app : une adresse publique, sur le port 443 seulement.
func TestAutorisee(t *testing.T) {
	public := netip.MustParseAddr("1.1.1.1")
	if !autorisee(public, "443") || autorisee(public, "8443") || autorisee(public, "80") || autorisee(netip.MustParseAddr("10.0.0.1"), "443") {
		t.Error("règle des connexions fausse")
	}
}

// essai : un serveur HTTPS local, et un navigateur qui fait confiance à son certificat. regle : quelles
// connexions le navigateur accepte (nil : la règle de l'app, qui refuse 127.0.0.1).
func essai(t *testing.T, h http.Handler, regle func(netip.Addr, string) bool) (*httptest.Server, *Navigateur) {
	t.Helper()
	srv := httptest.NewTLSServer(h)
	t.Cleanup(srv.Close)
	if regle == nil {
		regle = autorisee
	}
	return srv, nouveau(regle, srv.Client().Transport.(*http.Transport).TLSClientConfig, 0)
}

// seulement : une règle qui n'accepte que ces serveurs de test.
func seulement(srvs ...*httptest.Server) func(netip.Addr, string) bool {
	return func(ip netip.Addr, port string) bool {
		for _, s := range srvs {
			u, _ := url.Parse(s.URL)
			if u.Port() == port && ip.IsLoopback() {
				return true
			}
		}
		return false
	}
}

func TestLireRefuseLesAdressesInternes(t *testing.T) {
	appels := 0
	srv, nav := essai(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { appels++ }), nil)
	ctx := context.Background()
	for _, adresse := range []string{srv.URL + "/", strings.Replace(srv.URL, "127.0.0.1", "localhost", 1) + "/",
		strings.Replace(srv.URL, "https", "http", 1) + "/", "https://user@" + strings.TrimPrefix(srv.URL, "https://"), "file:///etc/passwd"} {
		if _, _, err := nav.Lire(ctx, adresse); !errors.Is(err, ErrAdresseInterdite) {
			t.Errorf("%s : %v, attendu ErrAdresseInterdite", adresse, err)
		}
	}
	if appels != 0 {
		t.Errorf("le serveur interne a reçu %d requêtes", appels)
	}
}

func TestRedirectionVersUneAdresseInterdite(t *testing.T) {
	interne := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("le serveur interne a été joint : %s", r.URL)
	}))
	defer interne.Close()
	externe, _ := essai(t, http.RedirectHandler(interne.URL+"/admin", http.StatusFound), nil)
	_, nav := essai(t, http.NotFoundHandler(), nil)
	nav = nouveau(seulement(externe), externe.Client().Transport.(*http.Transport).TLSClientConfig, 0)
	if _, _, err := nav.Lire(context.Background(), externe.URL+"/"); !errors.Is(err, ErrAdresseInterdite) {
		t.Errorf("redirection vers une adresse interne : %v", err)
	}
}

func TestLimitesDuNavigateur(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != Agent {
			t.Errorf("User-Agent : %q", r.Header.Get("User-Agent"))
		}
		fmt.Fprint(w, "User-agent: *\nDisallow: /prive\n\nUser-agent: AutreRobot\nDisallow: /\n")
	})
	mux.HandleFunc("/page", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, "<p>contact@atelier-nord.fr</p>")
	})
	mux.HandleFunc("/grosse", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(strings.Repeat("a", 3<<20)))
	})
	mux.HandleFunc("/image", func(w http.ResponseWriter, r *http.Request) { w.Header().Set("Content-Type", "image/png") })
	mux.HandleFunc("/prive/x", func(w http.ResponseWriter, r *http.Request) { t.Error("robots.txt ignoré") })
	sauts := 0
	mux.HandleFunc("/boucle", func(w http.ResponseWriter, r *http.Request) {
		sauts++
		http.Redirect(w, r, "/boucle", http.StatusFound)
	})
	mux.HandleFunc("/vers-http", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://"+r.Host+"/page", http.StatusFound) // même serveur, mais en clair
	})
	var srv *httptest.Server
	srv = httptest.NewTLSServer(mux)
	defer srv.Close()
	nav := nouveau(seulement(srv), srv.Client().Transport.(*http.Transport).TLSClientConfig, 0)
	ctx := context.Background()

	if html, finale, err := nav.Lire(ctx, srv.URL+"/page"); err != nil || !strings.Contains(html, "contact@") || finale.Path != "/page" {
		t.Errorf("page normale : %q, %v, %v", html, finale, err)
	}
	if html, _, err := nav.Lire(ctx, srv.URL+"/grosse"); err != nil || len(html) != tailleMax {
		t.Errorf("page de 3 Mio : %d octets lus, %v (attendu %d)", len(html), err, tailleMax)
	}
	if _, _, err := nav.Lire(ctx, srv.URL+"/image"); !errors.Is(err, ErrPasDuHTML) {
		t.Errorf("image : %v", err)
	}
	if _, _, err := nav.Lire(ctx, srv.URL+"/prive/x"); !errors.Is(err, ErrRobots) {
		t.Errorf("chemin interdit par robots.txt : %v", err)
	}
	if _, _, err := nav.Lire(ctx, srv.URL+"/vers-http"); !errors.Is(err, ErrAdresseInterdite) {
		t.Errorf("redirection vers http : %v", err)
	}
	if _, _, err := nav.Lire(ctx, srv.URL+"/boucle"); err == nil || !strings.Contains(err.Error(), "plus de 3 redirections") || sauts != 4 {
		t.Errorf("redirections sans fin : %v, %d requêtes (attendu 4 : la page et 3 redirections)", err, sauts)
	}
}

func TestLireRobots(t *testing.T) {
	robots := "# commentaire\nUser-agent: *\nDisallow: /admin\nDisallow:\n\nUser-agent: candidatures\nUser-agent: autre\nDisallow: /tout\nAllow: /tout/public\n"
	if got := LireRobots(robots, "candidatures"); len(got) != 1 || got[0] != "/tout" {
		t.Errorf("groupe nommé : %v", got)
	}
	if got := LireRobots(robots, "inconnu"); len(got) != 1 || got[0] != "/admin" {
		t.Errorf("groupe * : %v", got)
	}
	if got := LireRobots("", "candidatures"); len(got) != 0 {
		t.Errorf("robots vide : %v", got)
	}
}

func TestEntreprises(t *testing.T) {
	var requete url.Values
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requete = r.URL.Query()
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"total_pages": 3, "results": [
		 {"siren": "123456789", "nom_raison_sociale": "ATELIER NORD", "etat_administratif": "A", "statut_diffusion": "O", "opposition_diffusion_commerciale": false, "siege": {"departement": "92", "libelle_commune": "BOULOGNE-BILLANCOURT"}},
		 {"siren": "223456789", "nom_raison_sociale": "OPPOSEE", "sigle": "OPP", "etat_administratif": "A", "statut_diffusion": "O", "opposition_diffusion_commerciale": true, "siege": {"departement": "75"}},
		 {"siren": "323456789", "nom_raison_sociale": "NON DIFFUSIBLE", "etat_administratif": "A", "statut_diffusion": "P", "siege": {"departement": "75"}},
		 {"siren": "423456789", "nom_raison_sociale": "LYON", "etat_administratif": "A", "statut_diffusion": "O", "siege": {"departement": "69"}},
		 {"siren": "523456789", "nom_raison_sociale": "CESSEE", "etat_administratif": "C", "statut_diffusion": "O", "siege": {"departement": "75"}},
		 {"siren": "623456789", "nom_complet": "Kestrel Labs", "etat_administratif": "A", "statut_diffusion": "O", "siege": {"departement": "75", "libelle_commune": "PARIS"}}
		]}`)
	}))
	defer srv.Close()
	ancienne := API
	API = srv.URL + "/search"
	defer func() { API = ancienne }()
	nav := nouveau(seulement(srv), srv.Client().Transport.(*http.Transport).TLSClientConfig, 0)
	es, pages, err := nav.Entreprises(context.Background(), "92", 2)
	if err != nil || pages != 3 {
		t.Fatalf("Entreprises : %v, %d pages", err, pages)
	}
	// L'entreprise qui s'oppose à la prospection est gardée (décision de Piotr du 10/12/2026).
	attendu := []Entreprise{{"123456789", "Atelier Nord", "Boulogne-billancourt", ""}, {"223456789", "Opposee", "", "OPP"},
		{"623456789", "Kestrel Labs", "Paris", ""}}
	if fmt.Sprint(es) != fmt.Sprint(attendu) {
		t.Errorf("gardées : %v, attendu %v", es, attendu)
	}
	for cle, val := range map[string]string{"departement": "92", "page": "2", "per_page": "25", "etat_administratif": "A",
		"tranche_effectif_salarie": tranches, "activite_principale": codesNAF} {
		if requete.Get(cle) != val {
			t.Errorf("paramètre %s = %q, attendu %q", cle, requete.Get(cle), val)
		}
	}
	for _, d := range []string{"69", "", "92&x=1"} {
		if _, _, err := nav.Entreprises(context.Background(), d, 1); err == nil {
			t.Errorf("département %q accepté", d)
		}
	}
}

// faux : un lecteur qui sert des pages écrites à la main, par adresse.
type faux map[string]string

func (f faux) Lire(_ context.Context, adresse string) (string, *url.URL, error) {
	html, ok := f[adresse]
	if !ok {
		return "", nil, errors.New("introuvable")
	}
	u, _ := url.Parse(adresse)
	return html, u, nil
}

func TestTrouverPiste(t *testing.T) {
	e := Entreprise{Siren: "123456789", Nom: "Atelier Nord", Ville: "Paris"}
	sites := faux{
		// atelier-nord.fr est à vendre ; le vrai site est ateliernord.fr.
		"https://atelier-nord.fr/":         "this domain is for sale",
		"https://ateliernord.fr/":          `<h1>Atelier Nord</h1> <a href="/contact">Contact</a> <a href="/carrieres">Carrières</a> contact@ateliernord.fr`,
		"https://ateliernord.fr/contact":   "Jean Dupont : jean.dupont@ateliernord.fr",
		"https://ateliernord.fr/carrieres": `Envoyez votre candidature à <a href="mailto:recrutement@ateliernord.fr">nous</a>`,
	}
	p, ok := TrouverPiste(context.Background(), sites, e)
	if !ok || p.Adresse != "recrutement@ateliernord.fr" || p.Page != "https://ateliernord.fr/carrieres" || p.Site != "https://ateliernord.fr/" {
		t.Errorf("TrouverPiste = %+v, %v", p, ok)
	}
	// Une entreprise au long nom, trouvée par son sigle : la page porte le sigle, pas le nom.
	onisep := Entreprise{Siren: "223456789", Nom: "Office National D'information Sur Les Enseignements", Sigle: "ONISEP"}
	if p, ok := TrouverPiste(context.Background(), faux{"https://onisep.fr/": "<h1>Onisep</h1> contact@onisep.fr"}, onisep); !ok || p.Adresse != "contact@onisep.fr" {
		t.Errorf("par le sigle : %+v, %v", p, ok)
	}
	// Le domaine deviné redirige vers un autre site (un annuaire) qui cite l'entreprise : refusé.
	annuaire := faux{"https://annuaire.fr/": "<h1>Atelier Nord</h1> contact@annuaire.fr"}
	if _, ok := TrouverPiste(context.Background(), redirige{annuaire, "https://annuaire.fr/"}, e); ok {
		t.Error("piste prise sur le site vers lequel le domaine deviné redirige")
	}
	// Une redirection vers le même nom, dans une autre extension, est acceptée (atelier-nord.fr → .com).
	versCom := faux{"https://atelier-nord.com/": "<h1>Atelier Nord</h1> contact@atelier-nord.com"}
	if p, ok := TrouverPiste(context.Background(), redirige{versCom, "https://atelier-nord.com/"}, e); !ok || p.Adresse != "contact@atelier-nord.com" {
		t.Errorf("redirection vers .com : %+v, %v", p, ok)
	}
	// Seulement une adresse nominative : pas de piste.
	if _, ok := TrouverPiste(context.Background(), faux{"https://atelier-nord.fr/": "Atelier Nord : jean.dupont@atelier-nord.fr"}, e); ok {
		t.Error("piste créée avec une adresse nominative")
	}
	// Aucun site qui porte son nom : pas de piste.
	if _, ok := TrouverPiste(context.Background(), faux{"https://atelier-nord.fr/": "Autre société, contact@atelier-nord.fr"}, e); ok {
		t.Error("piste créée sur le site d'une autre entreprise")
	}
}

// redirige : un lecteur dont chaque accueil deviné (https://x.fr/) redirige vers vers.
type redirige struct {
	pages faux
	vers  string
}

func (r redirige) Lire(ctx context.Context, adresse string) (string, *url.URL, error) {
	if strings.HasSuffix(adresse, ".fr/") && !strings.HasPrefix(adresse, r.vers) {
		adresse = r.vers
	}
	return r.pages.Lire(ctx, adresse)
}

func TestJoli(t *testing.T) {
	for avant, apres := range map[string]string{"ATELIER NORD": "Atelier Nord", "Kestrel Labs": "Kestrel Labs", "  ÉCLAIR   SAS ": "Éclair Sas"} {
		if got := Joli(avant); got != apres {
			t.Errorf("Joli(%q) = %q, attendu %q", avant, got, apres)
		}
	}
}

// robots.txt en panne (5xx) : rien n'est permis sur ce site (RFC 9309), et il n'est demandé qu'une fois.
func TestRobotsEnPanne(t *testing.T) {
	demandes := 0
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			demandes++
			http.Error(w, "panne", http.StatusServiceUnavailable)
			return
		}
		t.Errorf("page lue malgré robots.txt en panne : %s", r.URL)
	}))
	defer srv.Close()
	nav := nouveau(seulement(srv), srv.Client().Transport.(*http.Transport).TLSClientConfig, 0)
	for _, chemin := range []string{"/", "/contact"} {
		if _, _, err := nav.Lire(context.Background(), srv.URL+chemin); !errors.Is(err, ErrRobots) {
			t.Errorf("%s : %v", chemin, err)
		}
	}
	if demandes != 1 {
		t.Errorf("robots.txt demandé %d fois", demandes)
	}
}
