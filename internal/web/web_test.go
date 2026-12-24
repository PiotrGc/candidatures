// Tests du site, de bout en bout : un vrai serveur HTTPS de test (httptest), une vraie base SQLite dans un
// dossier temporaire, un client avec ses cookies. Ce sont les tests de passage de la V0.1 :
//   - sans connexion, chaque page renvoie vers la connexion ; mauvais mot de passe refusé, bloqué après 5 ;
//   - un formulaire envoyé depuis une autre origine est refusé (403) ;
//   - un nom d'entreprise « <script> » s'affiche en texte, jamais exécuté ;
//
// plus le parcours complet (ajouter, filtrer, changer de statut, annuler, modifier, supprimer).
package web

import (
	"crypto/rand"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/PiotrGc/candidatures/internal/base"
	c "github.com/PiotrGc/candidatures/internal/candidature"
)

// essai : un site de test, son client et son horloge (qu'on avance pour tester le blocage et l'expiration).
type essai struct {
	t       *testing.T
	srv     *httptest.Server
	client  *http.Client
	base    *base.Base
	dossier string // le dossier des pièces jointes de ce test
	mdp     string
	mu      sync.Mutex
	instant time.Time
}

func (e *essai) maintenant() time.Time   { e.mu.Lock(); defer e.mu.Unlock(); return e.instant }
func (e *essai) avancer(d time.Duration) { e.mu.Lock(); e.instant = e.instant.Add(d); e.mu.Unlock() }

// nouvelEssai : un site de test. regler : des changements de la configuration (V1.1 : le chercheur, Gmail).
func nouvelEssai(t *testing.T, regler ...func(*Config)) *essai {
	t.Helper()
	// Un mot de passe tiré au hasard à chaque test : aucun secret, même factice, n'est écrit dans le dépôt.
	racine := t.TempDir()
	e := &essai{t: t, mdp: rand.Text(), instant: time.Date(2026, 12, 7, 18, 0, 0, 0, time.UTC),
		dossier: filepath.Join(racine, "fichiers")}
	b, err := base.Ouvrir(filepath.Join(racine, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	b.Maintenant = e.maintenant
	e.base = b
	cfg := Config{Base: b, MotDePasse: e.mdp, Maintenant: e.maintenant, DossierPieces: e.dossier}
	for _, r := range regler {
		r(&cfg)
	}
	site, err := Nouveau(cfg)
	if err != nil {
		t.Fatal(err)
	}
	e.srv = httptest.NewTLSServer(site)
	t.Cleanup(func() { e.srv.Close(); b.Fermer() })
	e.client = e.srv.Client()
	e.client.Jar, _ = cookiejar.New(nil)
	// On ne suit pas les redirections : on veut voir le 303 et son adresse.
	e.client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return e
}

// reponse : une réponse lue en entier.
type reponse struct {
	statut int
	entete http.Header
	corps  string
}

func (e *essai) envoyer(req *http.Request) reponse {
	e.t.Helper()
	res, err := e.client.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer res.Body.Close()
	corps, _ := io.ReadAll(res.Body)
	return reponse{res.StatusCode, res.Header, string(corps)}
}

func (e *essai) get(chemin string) reponse {
	e.t.Helper()
	req, _ := http.NewRequest("GET", e.srv.URL+chemin, nil)
	return e.envoyer(req)
}

// post envoie un formulaire. entetes : des paires nom, valeur en plus (Origin, Sec-Fetch-Site…).
func (e *essai) post(chemin string, champs url.Values, entetes ...string) reponse {
	e.t.Helper()
	req, _ := http.NewRequest("POST", e.srv.URL+chemin, strings.NewReader(champs.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for i := 0; i+1 < len(entetes); i += 2 {
		req.Header.Set(entetes[i], entetes[i+1])
	}
	return e.envoyer(req)
}

func (e *essai) connecter() {
	e.t.Helper()
	if r := e.post("/connexion", url.Values{"mot_de_passe": {e.mdp}}); r.statut != http.StatusSeeOther || r.entete.Get("Location") != "/" {
		e.t.Fatalf("connexion : %d vers %q", r.statut, r.entete.Get("Location"))
	}
}

// attendre vérifie le code et, pour une redirection, l'adresse.
func attendre(t *testing.T, quoi string, r reponse, statut int, location string) {
	t.Helper()
	if r.statut != statut || r.entete.Get("Location") != location {
		t.Errorf("%s : %d vers %q, attendu %d vers %q", quoi, r.statut, r.entete.Get("Location"), statut, location)
	}
}

// Une candidature déjà en base, pour que les adresses /candidatures/1/… existent vraiment.
func (e *essai) creerEnBase(entreprise string, typ c.Type) int64 {
	e.t.Helper()
	id, err := e.base.Creer(c.Candidature{Entreprise: entreprise, Poste: "Développeur Go", Type: typ, Statut: c.AEnvoyer})
	if err != nil {
		e.t.Fatal(err)
	}
	return id
}

func TestSansConnexionToutRenvoieVersLaConnexion(t *testing.T) {
	e := nouvelEssai(t)
	e.creerEnBase("Atelier Nord", c.Stage)
	for _, chemin := range []string{"/", "/candidatures", "/candidatures?type=stage", "/candidatures/nouvelle",
		"/candidatures/1", "/candidatures/1/modifier", "/candidatures/1/supprimer", "/candidatures/999", "/nimporte/quoi"} {
		attendre(t, "GET "+chemin, e.get(chemin), http.StatusSeeOther, "/connexion")
	}
	champs := url.Values{"entreprise": {"Pirate"}, "poste": {"X"}, "type": {"stage"}, "etat": {"a_envoyer"}, "vers": {"envoyee"}, "le": {"2026-12-07"}}
	for _, chemin := range []string{"/candidatures", "/candidatures/1/modifier", "/candidatures/1/statut",
		"/candidatures/1/annuler", "/candidatures/1/supprimer", "/deconnexion"} {
		attendre(t, "POST "+chemin, e.post(chemin, champs), http.StatusSeeOther, "/connexion")
	}
	// Rien n'a été écrit : toujours une seule candidature, toujours à envoyer, avec son nom.
	liste, _ := e.base.Lister()
	if len(liste) != 1 || liste[0].Entreprise != "Atelier Nord" || liste[0].Statut != c.AEnvoyer {
		t.Errorf("la base a changé sans connexion : %+v", liste)
	}
	// Un cookie inventé ne vaut rien.
	u, _ := url.Parse(e.srv.URL)
	e.client.Jar.SetCookies(u, []*http.Cookie{{Name: nomCookie, Value: "INVENTE"}})
	attendre(t, "cookie inventé", e.get("/candidatures"), http.StatusSeeOther, "/connexion")
	// La page de connexion, elle, s'affiche.
	if r := e.get("/connexion"); r.statut != http.StatusOK || !strings.Contains(r.corps, `name="mot_de_passe"`) {
		t.Errorf("page de connexion : %d", r.statut)
	}
}

func TestConnexionBloqueeApres5Essais(t *testing.T) {
	e := nouvelEssai(t)
	mauvais := url.Values{"mot_de_passe": {"pas-le-bon-" + rand.Text()}}
	for i := 1; i <= 4; i++ {
		r := e.post("/connexion", mauvais)
		if r.statut != http.StatusUnauthorized || !strings.Contains(r.corps, "Mot de passe incorrect") {
			t.Fatalf("essai %d : %d", i, r.statut)
		}
	}
	// Le 5ᵉ mauvais essai déclenche le blocage…
	if r := e.post("/connexion", mauvais); r.statut != http.StatusTooManyRequests || r.entete.Get("Retry-After") != "900" {
		t.Fatalf("5ᵉ essai : %d, Retry-After %q (attendu 429 et 900 s)", r.statut, r.entete.Get("Retry-After"))
	}
	// … et pendant 15 minutes, même le BON mot de passe est refusé.
	e.avancer(14*time.Minute + 59*time.Second)
	if r := e.post("/connexion", url.Values{"mot_de_passe": {e.mdp}}); r.statut != http.StatusTooManyRequests {
		t.Fatalf("bon mot de passe pendant le blocage : %d, attendu 429", r.statut)
	}
	attendre(t, "liste pendant le blocage", e.get("/candidatures"), http.StatusSeeOther, "/connexion")
	// Les 15 minutes passées, il marche.
	e.avancer(time.Second)
	e.connecter()
	if r := e.get("/candidatures"); r.statut != http.StatusOK {
		t.Errorf("liste après connexion : %d", r.statut)
	}
}

// Une connexion réussie remet le compteur à zéro : 4 erreurs, un succès, 4 erreurs, et pas de blocage.
func TestReussiteRemetLeCompteurAZero(t *testing.T) {
	e := nouvelEssai(t)
	mauvais := url.Values{"mot_de_passe": {"faux"}}
	for range 4 {
		e.post("/connexion", mauvais)
	}
	e.connecter()
	for i := range 4 {
		if r := e.post("/connexion", mauvais); r.statut != http.StatusUnauthorized {
			t.Fatalf("essai %d après un succès : %d, attendu 401", i+1, r.statut)
		}
	}
}

// 50 essais lancés en même temps : le mot de passe n'est comparé que 5 fois, puis tout est bloqué.
func TestLimiteurEssaisSimultanes(t *testing.T) {
	var l Limiteur
	var mu sync.Mutex
	comparaisons := 0
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() {
			l.Essayer(time.Now(), func() bool { mu.Lock(); comparaisons++; mu.Unlock(); return false })
		})
	}
	wg.Wait()
	if comparaisons != maxEssais {
		t.Errorf("%d comparaisons pour 50 essais simultanés, attendu %d", comparaisons, maxEssais)
	}
}

func TestCookieDeSession(t *testing.T) {
	e := nouvelEssai(t)
	r := e.post("/connexion", url.Values{"mot_de_passe": {e.mdp}})
	var cookie *http.Cookie
	for _, ck := range (&http.Response{Header: r.entete}).Cookies() {
		if ck.Name == nomCookie {
			cookie = ck
		}
	}
	if cookie == nil {
		t.Fatal("pas de cookie de session")
	}
	if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteStrictMode || cookie.Path != "/" || cookie.Domain != "" {
		t.Errorf("cookie mal réglé : %+v", cookie)
	}
	if cookie.MaxAge != 30*24*3600 {
		t.Errorf("Max-Age %d, attendu 30 jours", cookie.MaxAge)
	}
	if len(cookie.Value) < 26 {
		t.Errorf("jeton trop court : %d caractères", len(cookie.Value))
	}
	// La base ne garde que l'empreinte : le jeton lui-même n'y est pas.
	if ok, _ := e.base.SessionValide(cookie.Value, e.maintenant()); ok {
		t.Error("le jeton en clair est accepté par la base")
	}
}

func TestSessionExpireAu30eJour(t *testing.T) {
	e := nouvelEssai(t)
	e.connecter()
	e.avancer(30*24*time.Hour - time.Second)
	if r := e.get("/candidatures"); r.statut != http.StatusOK {
		t.Fatalf("29 jours et 23 h 59 après : %d, attendu 200", r.statut)
	}
	e.avancer(time.Second)
	attendre(t, "30 jours après", e.get("/candidatures"), http.StatusSeeOther, "/connexion")
}

func TestDeconnexion(t *testing.T) {
	e := nouvelEssai(t)
	e.connecter()
	u, _ := url.Parse(e.srv.URL)
	ancien := e.client.Jar.Cookies(u)
	attendre(t, "déconnexion", e.post("/deconnexion", nil), http.StatusSeeOther, "/connexion")
	attendre(t, "après déconnexion", e.get("/candidatures"), http.StatusSeeOther, "/connexion")
	// L'ancien cookie, gardé par un voleur, ne marche plus : la session est supprimée en base.
	e.client.Jar.SetCookies(u, ancien)
	attendre(t, "ancien cookie", e.get("/candidatures"), http.StatusSeeOther, "/connexion")
}

func TestAutreOrigineRefusee(t *testing.T) {
	e := nouvelEssai(t)
	e.connecter()
	champs := url.Values{"entreprise": {"Piège"}, "poste": {"X"}, "type": {"stage"}, "etat": {"a_envoyer"}}
	for _, cas := range [][]string{
		{"Sec-Fetch-Site", "cross-site"},     // un navigateur récent dit d'où vient la requête
		{"Sec-Fetch-Site", "same-site"},      // un autre port ou sous-domaine du même site : refusé aussi
		{"Origin", "https://pirate.example"}, // un navigateur plus ancien : l'origine ne correspond pas
	} {
		if r := e.post("/candidatures", champs, cas...); r.statut != http.StatusForbidden || !strings.Contains(r.corps, "autre site") {
			t.Errorf("%s: %s : %d, attendu 403", cas[0], cas[1], r.statut)
		}
	}
	// La connexion elle-même est protégée (un autre site ne peut pas connecter Piotr à son insu).
	if r := e.post("/connexion", url.Values{"mot_de_passe": {e.mdp}}, "Sec-Fetch-Site", "cross-site"); r.statut != http.StatusForbidden {
		t.Errorf("connexion depuis un autre site : %d, attendu 403", r.statut)
	}
	if liste, _ := e.base.Lister(); len(liste) != 0 {
		t.Fatalf("%d candidatures créées par une autre origine", len(liste))
	}
	// La même requête, depuis l'app elle-même : acceptée.
	attendre(t, "même origine", e.post("/candidatures", champs, "Sec-Fetch-Site", "same-origin"), http.StatusSeeOther, "/candidatures")
}

func TestScriptAfficheEnTexte(t *testing.T) {
	e := nouvelEssai(t)
	e.connecter()
	piege := `<script>alert("xss")</script>`
	attribut := `"><img src=x onerror=alert(1)>`
	r := e.post("/candidatures", url.Values{"entreprise": {piege}, "poste": {attribut}, "type": {"stage"},
		"etat": {"a_envoyer"}, "lieu": {attribut}, "notes": {piege + "\n" + attribut}})
	attendre(t, "création", r, http.StatusSeeOther, "/candidatures")
	for _, chemin := range []string{"/candidatures", "/candidatures/1", "/candidatures/1/modifier", "/candidatures/1/supprimer", "/candidatures?q=%3Cscript"} {
		r := e.get(chemin)
		if r.statut != http.StatusOK {
			t.Fatalf("%s : %d", chemin, r.statut)
		}
		if strings.Contains(r.corps, "<script>alert") || strings.Contains(r.corps, "<img src=x") {
			t.Errorf("%s : le piège est dans la page sans être échappé", chemin)
		}
		if !strings.Contains(r.corps, "&lt;script&gt;alert(&#34;xss&#34;)&lt;/script&gt;") {
			t.Errorf("%s : le nom échappé n'apparaît pas", chemin)
		}
	}
	// Un lien « javascript: » glissé dans la requête est refusé par les règles (422), pas enregistré.
	r = e.post("/candidatures", url.Values{"entreprise": {"A"}, "poste": {"B"}, "type": {"stage"}, "etat": {"a_envoyer"}, "lien": {"javascript:alert(1)"}})
	if r.statut != http.StatusUnprocessableEntity {
		t.Errorf("lien javascript: : %d, attendu 422", r.statut)
	}
}

func TestEntetesDeSecurite(t *testing.T) {
	e := nouvelEssai(t)
	for _, chemin := range []string{"/connexion", "/statique/app.css", "/candidatures"} {
		h := e.get(chemin).entete
		for nom, attendu := range map[string]string{
			"Content-Security-Policy": politiqueContenu, "X-Content-Type-Options": "nosniff",
			"X-Frame-Options": "DENY", "Referrer-Policy": "no-referrer",
		} {
			if got := h.Get(nom); got != attendu {
				t.Errorf("%s : %s = %q", chemin, nom, got)
			}
		}
	}
	// La CSP n'autorise aucun script écrit dans la page.
	for _, interdit := range []string{"unsafe-inline", "unsafe-eval", "*"} {
		if strings.Contains(politiqueContenu, interdit) {
			t.Errorf("la CSP contient %q", interdit)
		}
	}
	e.connecter()
	if got := e.get("/candidatures").entete.Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control d'une page privée : %q", got)
	}
	// Aucun gabarit ne contient de script ou de style écrit dans la page (la CSP les bloquerait).
	for _, nom := range append([]string{"base", "feuille"}, nomsPages...) {
		contenu, _ := fichiersGabarits.ReadFile("gabarits/" + nom + ".html")
		for _, interdit := range []string{"<script>", "<style", "style=", "onclick=", "onload=", "onerror=", "onsubmit="} {
			if strings.Contains(string(contenu), interdit) {
				t.Errorf("gabarit %s : %q, refusé par la CSP", nom, interdit)
			}
		}
	}
}

func TestStatiques(t *testing.T) {
	e := nouvelEssai(t)
	r := e.get("/statique/app.css")
	if r.statut != http.StatusOK || r.entete.Get("Content-Type") != "text/css; charset=utf-8" || r.entete.Get("ETag") == "" {
		t.Fatalf("app.css : %d, %q, ETag %q", r.statut, r.entete.Get("Content-Type"), r.entete.Get("ETag"))
	}
	req, _ := http.NewRequest("GET", e.srv.URL+"/statique/app.css", nil)
	req.Header.Set("If-None-Match", r.entete.Get("ETag"))
	if r2 := e.envoyer(req); r2.statut != http.StatusNotModified || r2.corps != "" {
		t.Errorf("même ETag : %d, attendu 304 sans contenu", r2.statut)
	}
	// Chaque fichier statique a son type, sans dépendre de /etc/mime.types (absent de l'image « scratch »).
	for fichier, typ := range map[string]string{"app.js": "text/javascript; charset=utf-8", "icone.svg": "image/svg+xml",
		"cinzel-600.woff2": "font/woff2", "cinzel-licence.txt": "text/plain; charset=utf-8",
		"icone-192.png": "image/png", "app.webmanifest": "application/manifest+json"} {
		if r := e.get("/statique/" + fichier); r.statut != http.StatusOK || r.entete.Get("Content-Type") != typ {
			t.Errorf("%s : %d, %q", fichier, r.statut, r.entete.Get("Content-Type"))
		}
	}
	for _, chemin := range []string{"/statique/inconnu.css", "/statique/..%2fgabarits%2fbase.html"} {
		if r := e.get(chemin); r.statut != http.StatusNotFound {
			t.Errorf("%s : %d, attendu 404", chemin, r.statut)
		}
	}
}

func TestTailleMaximale(t *testing.T) {
	e := nouvelEssai(t)
	e.connecter()
	r := e.post("/candidatures", url.Values{"entreprise": {"A"}, "poste": {"B"}, "type": {"stage"}, "etat": {"a_envoyer"},
		"notes": {strings.Repeat("a", tailleMaxRequete)}})
	if r.statut != http.StatusRequestEntityTooLarge {
		t.Errorf("formulaire de plus de 256 Kio : %d, attendu 413", r.statut)
	}
}

func TestServeurAvecDelais(t *testing.T) {
	s := NouveauServeur("127.0.0.1:0", http.NotFoundHandler())
	if s.ReadHeaderTimeout == 0 || s.ReadTimeout == 0 || s.WriteTimeout == 0 || s.IdleTimeout == 0 || s.MaxHeaderBytes == 0 {
		t.Errorf("un délai ou une limite manque : %+v", s)
	}
}

func TestLireMotDePasse(t *testing.T) {
	dossier := t.TempDir()
	ecrire := func(nom, contenu string) string {
		chemin := filepath.Join(dossier, nom)
		if err := os.WriteFile(chemin, []byte(contenu), 0o600); err != nil {
			t.Fatal(err)
		}
		return chemin
	}
	secret := rand.Text()
	if mdp, err := LireMotDePasse(ecrire("bon", secret+"\n")); err != nil || mdp != secret {
		t.Errorf("fichier avec retour à la ligne : %q, %v", mdp, err)
	}
	if mdp, err := LireMotDePasse(ecrire("windows", secret+"\r\n")); err != nil || mdp != secret {
		t.Errorf("fichier Windows : %q, %v", mdp, err)
	}
	for nom, contenu := range map[string]string{"vide": "", "court": "abcdefghijk", "enorme": strings.Repeat("a", 2000)} {
		if _, err := LireMotDePasse(ecrire(nom, contenu)); err == nil {
			t.Errorf("fichier %s accepté", nom)
		}
	}
	if _, err := LireMotDePasse(filepath.Join(dossier, "absent")); err == nil {
		t.Error("fichier absent accepté")
	}
	if _, err := Nouveau(Config{Base: nil, MotDePasse: secret}); err == nil {
		t.Error("Nouveau sans base accepté")
	}
}
