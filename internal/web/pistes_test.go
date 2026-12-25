// Tests de passage de la V1.1, de bout en bout, sans réseau (un faux chercheur, un faux dépôt Gmail) :
//   - une recherche crée des pistes « à envoyer », avec une adresse générique, sans doublon ;
//   - avec le plafond à 3 : 3 brouillons, le 4e refusé ; le lendemain, on repart ; rien n'est jamais envoyé ;
//   - le modèle et le CV se règlent dans l'app ; il faut un vrai PDF ;
//   - sans Gmail, sans modèle ou sans CV : aucun brouillon, et la page dit ce qui manque.
//
// Toutes les entreprises et adresses sont fictives.
package web

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"mime"
	"mime/multipart"
	"net/http"
	"net/mail"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/PiotrGc/candidatures/internal/brouillons"
	c "github.com/PiotrGc/candidatures/internal/candidature"
	"github.com/PiotrGc/candidatures/internal/pistes"
)

// fauxChercheur : cinq entreprises, dont une sans site ; leurs pages écrites à la main.
type fauxChercheur struct{}

func (fauxChercheur) Entreprises(_ context.Context, dep string, page int) ([]pistes.Entreprise, int, error) {
	if dep != "92" {
		return nil, 0, errors.New("département inattendu")
	}
	return []pistes.Entreprise{
		{Siren: "100000001", Nom: "Atelier Nord", Ville: "Boulogne"},
		{Siren: "100000002", Nom: "Kestrel", Ville: "Nanterre"},
		{Siren: "100000003", Nom: "Lumen Studio", Ville: "Puteaux"},
		{Siren: "100000004", Nom: "Sans Site", Ville: "Sèvres"},
		{Siren: "100000005", Nom: "Orion Data", Ville: "Clichy"},
	}, 7, nil
}

var pagesFausses = map[string]string{
	"https://atelier-nord.fr/":          `<h1>Atelier Nord</h1><a href="/carrieres">Carrières</a> contact@atelier-nord.fr`,
	"https://atelier-nord.fr/carrieres": `Écrivez à recrutement@atelier-nord.fr`,
	"https://kestrel.fr/":               `<h1>Kestrel</h1> jean.dupont@kestrel.fr ; contact@kestrel.fr`,
	"https://lumen-studio.fr/":          `<h1>Lumen Studio</h1> rh@lumen-studio.fr`,
	"https://orion-data.fr/":            `<h1>Orion Data</h1> contact@orion-data.fr`,
	"https://nova-logiciel.fr/":         `<h1>Nova Logiciel</h1> recrutement@nova-logiciel.fr`,
}

// lectures : le nombre de pages lues par le faux chercheur (une entreprise déjà connue n'en coûte aucune).
var lectures atomic.Int64

// appelsLBA : le nombre d'appels à La bonne alternance.
var appelsLBA atomic.Int64

// RecruteursLBA : deux recruteurs de La bonne alternance (V1.4), dont Atelier Nord, aussi dans l'annuaire.
func (fauxChercheur) RecruteursLBA(_ context.Context, cle, dep string) ([]pistes.Entreprise, error) {
	appelsLBA.Add(1)
	if cle != "cle-lba-fictive" || dep != "92" {
		return nil, errors.New("clé ou département inattendus")
	}
	return []pistes.Entreprise{{Siren: "100000001", Nom: "Atelier Nord", Ville: "Boulogne"},
		{Siren: "100000006", Nom: "Nova Logiciel", Ville: "Issy"}}, nil
}

func (fauxChercheur) Lire(_ context.Context, adresse string) (string, *url.URL, error) {
	lectures.Add(1)
	html, ok := pagesFausses[adresse]
	if !ok {
		return "", nil, errors.New("introuvable")
	}
	u, _ := url.Parse(adresse)
	return html, u, nil
}

// fauxGmail : un dépôt qui note les brouillons au lieu de les ranger.
type fauxGmail struct {
	mu         sync.Mutex
	messages   []*mail.Message
	ouvertures int
	fermee     bool
	retenue    chan struct{} // non nil : chaque brouillon attend un signal (une préparation qui dure)
}

// ouvrir : la fausse boîte, ouverte une fois par préparation (comme brouillons.OuvrirBoite).
func (f *fauxGmail) ouvrir(context.Context, brouillons.Compte) (Rangeur, error) {
	f.mu.Lock()
	f.ouvertures++
	f.fermee = false
	f.mu.Unlock()
	return f, nil
}

func (f *fauxGmail) Fermer() { f.mu.Lock(); f.fermee = true; f.mu.Unlock() }

func (f *fauxGmail) Ranger(msg []byte) error {
	if f.retenue != nil {
		<-f.retenue
	}
	f.mu.Lock()
	fermee := f.fermee
	f.mu.Unlock()
	if fermee {
		return errors.New("boîte déjà fermée")
	}
	m, err := mail.ReadMessage(bytes.NewReader(msg))
	if err != nil {
		return err
	}
	f.mu.Lock()
	f.messages = append(f.messages, m)
	f.mu.Unlock()
	return nil
}

func avecPistes(g *fauxGmail, gmail bool) func(*Config) {
	return func(cfg *Config) {
		cfg.Chercheur = fauxChercheur{}
		cfg.Ouvrir = g.ouvrir
		if gmail {
			cfg.Gmail = brouillons.Compte{Serveur: "imap.example:993", Adresse: "piotr.test@gmail.com", MotDePasse: "abcdabcdabcdabcd"}
		}
	}
}

// chercherEtAttendre lance une recherche d'une page et attend sa fin (au plus 5 s).
func (e *essai) chercherEtAttendre(dep, page string) reponse {
	e.t.Helper()
	return e.chercherEtAttendre3(dep, page, "1")
}

func (e *essai) chercherEtAttendre3(dep, page, pages string) reponse {
	e.t.Helper()
	attendre(e.t, "POST /pistes", e.post("/pistes", url.Values{"departement": {dep}, "page": {page}, "pages": {pages}}), http.StatusSeeOther, "/pistes")
	for debut := time.Now(); time.Since(debut) < 5*time.Second; time.Sleep(20 * time.Millisecond) {
		if r := e.get("/pistes"); !strings.Contains(r.corps, "Recherche en cours") {
			return r
		}
	}
	e.t.Fatal("la recherche ne finit pas")
	return reponse{}
}

// preparerEtAttendre lance la préparation des brouillons (en arrière-plan depuis la V1.3) et attend sa fin.
func (e *essai) preparerEtAttendre() reponse {
	e.t.Helper()
	attendre(e.t, "POST /pistes/brouillons", e.post("/pistes/brouillons", nil), http.StatusSeeOther, "/pistes")
	for debut := time.Now(); time.Since(debut) < 5*time.Second; time.Sleep(20 * time.Millisecond) {
		if r := e.get("/pistes"); !strings.Contains(r.corps, "Préparation en cours") {
			return r
		}
	}
	e.t.Fatal("la préparation des brouillons ne finit pas")
	return reponse{}
}

// envoyerFichierA : un fichier envoyé comme un formulaire multipart (le champ « fichier »).
func (e *essai) envoyerFichierA(chemin, nom string, contenu []byte) reponse {
	e.t.Helper()
	var corps bytes.Buffer
	m := multipart.NewWriter(&corps)
	f, _ := m.CreateFormFile("fichier", nom)
	f.Write(contenu)
	m.Close()
	req, _ := http.NewRequest("POST", e.srv.URL+chemin, &corps)
	req.Header.Set("Content-Type", m.FormDataContentType())
	return e.envoyer(req)
}

var cvFictif = []byte("%PDF-1.7\n% CV fictif de test\n%%EOF\n")

func (e *essai) reglerModele(plafond string) {
	e.t.Helper()
	attendre(e.t, "modèle", e.post("/reglages/modele", url.Values{"objet": {"Candidature en alternance – {entreprise}"},
		"corps": {"Bonjour,\r\n\r\nJe serais ravi de la faire chez {entreprise}.\r\n\r\nPiotr"}, "plafond": {plafond}}), http.StatusSeeOther, "/reglages/mail")
	attendre(e.t, "CV", e.envoyerFichierA("/reglages/cv", "CV Piotr.pdf", cvFictif), http.StatusSeeOther, "/reglages/mail")
}

func TestRecherche(t *testing.T) {
	e := nouvelEssai(t, avecPistes(&fauxGmail{}, true))
	e.connecter()
	r := e.chercherEtAttendre("92", "1")
	contient(t, "fin de la recherche", r, "4 piste(s) trouvée(s), 1 sans site ni adresse utilisable, 0 déjà connue(s)")
	cs, _ := e.base.Lister()
	adresses := map[string]string{}
	for _, cand := range cs {
		p, ok, _ := e.base.PisteDe(cand.ID)
		if !ok || cand.Statut != c.AEnvoyer || cand.Type != c.Alternance || cand.Source != "Recherche d'entreprises" {
			t.Errorf("candidature %+v (piste %v)", cand, ok)
		}
		adresses[cand.Entreprise] = p.Adresse
	}
	attendu := map[string]string{"Atelier Nord": "recrutement@atelier-nord.fr", "Kestrel": "contact@kestrel.fr",
		"Lumen Studio": "rh@lumen-studio.fr", "Orion Data": "contact@orion-data.fr"}
	if fmt.Sprint(adresses) != fmt.Sprint(attendu) {
		t.Errorf("pistes : %v, attendu %v", adresses, attendu)
	}
	// La fiche montre la piste, et d'où vient l'adresse.
	contient(t, "fiche", e.get(fmt.Sprintf("/candidatures/%d", cs[0].ID)), `id="piste"`, "Trouvée sur", "Préparer le brouillon Gmail")
	// La même recherche, relancée : aucun doublon, et aucun site relu pour les entreprises déjà connues.
	avant := lectures.Load()
	r = e.chercherEtAttendre("92", "1")
	if relues := lectures.Load() - avant; relues > 8 { // seule « Sans Site » est réessayée (au plus 8 domaines)
		t.Errorf("%d pages relues pour des entreprises déjà connues", relues)
	}
	contient(t, "seconde recherche", r, "0 piste(s) trouvée(s)", "4 déjà connue(s)")
	if cs, _ := e.base.Lister(); len(cs) != 4 {
		t.Errorf("%d candidatures après la seconde recherche", len(cs))
	}
	// La page suivante est proposée ensuite.
	contient(t, "page suivante", e.get("/pistes"), `name="page" type="number" min="1" max="400" value="2"`)
	// Trois pages d'un coup : la page de départ, puis les suivantes (les mêmes entreprises ici : déjà connues).
	r = e.chercherEtAttendre3("92", "2", "3")
	contient(t, "trois pages", r, "page 4 sur 7", "0 piste(s) trouvée(s), 3 sans site ni adresse utilisable, 12 déjà connue(s)")
	for _, n := range []string{"0", "21", "x"} {
		if r := e.post("/pistes", url.Values{"departement": {"92"}, "page": {"1"}, "pages": {n}}); r.statut != http.StatusBadRequest {
			t.Errorf("%s pages : %d", n, r.statut)
		}
	}
	// Un département hors d'Île-de-France : refusé.
	if r := e.post("/pistes", url.Values{"departement": {"69"}, "page": {"1"}}); r.statut != http.StatusBadRequest {
		t.Errorf("département 69 : %d", r.statut)
	}
}

// Une page qui a échoué est reproposée telle quelle : sinon Piotr repartirait de la page 1 (ou sauterait des entreprises).
// Le faux annuaire ne répond que pour le 92 : le 75 joue la panne de l'API.
func TestRechercheEnPanneReproposeLaPage(t *testing.T) {
	e := nouvelEssai(t, avecPistes(&fauxGmail{}, true))
	e.connecter()
	r := e.chercherEtAttendre("75", "3")
	contient(t, "panne à la page 3", r, "a pas répondu : réessaie plus tard", `name="page" type="number" min="1" max="400" value="3"`)
	// La dernière page (7 sur 7) réussie : on repart de la première.
	r = e.chercherEtAttendre("92", "7")
	contient(t, "dernière page", r, "page 7 sur 7", `name="page" type="number" min="1" max="400" value="1"`)
}

// chercheurBloque : le faux annuaire, mais à partir de la page 3 les sites ne répondent plus : chaque lecture
// attend la fin du délai de la recherche.
type chercheurBloque struct {
	fauxChercheur
	page atomic.Int64
}

func (b *chercheurBloque) Entreprises(ctx context.Context, dep string, page int) ([]pistes.Entreprise, int, error) {
	b.page.Store(int64(page))
	return b.fauxChercheur.Entreprises(ctx, dep, page)
}

func (b *chercheurBloque) Lire(ctx context.Context, adresse string) (string, *url.URL, error) {
	if b.page.Load() < 3 {
		return b.fauxChercheur.Lire(ctx, adresse)
	}
	<-ctx.Done()
	return "", nil, ctx.Err()
}

// Au bout de 40 minutes, la recherche s'arrête, le dit, et repropose la page en cours, pas la suivante.
// synctest donne à la recherche une horloge simulée, qui saute à la prochaine échéance quand tout le monde
// attend : les 40 minutes passent en un instant. On appelle chercher sans passer par le serveur de test, car
// une attente sur le réseau empêcherait cette horloge d'avancer.
func TestRechercheArreteeA40Minutes(t *testing.T) {
	e := nouvelEssai(t)
	synctest.Test(t, func(t *testing.T) {
		a := &App{base: e.base, chercheur: &chercheurBloque{}}
		debut := time.Now()
		a.chercher("92", 2, 3) // la page 2 est finie, la page 3 reste bloquée, la page 4 n'est jamais lue
		if d := time.Since(debut); d != 40*time.Minute {
			t.Errorf("recherche arrêtée au bout de %v, attendu 40 minutes", d)
		}
		etat := a.recherche.copie()
		if etat.Page != 3 || etat.Suivante != 3 {
			t.Errorf("page %d, page reproposée %d, attendu 3 et 3", etat.Page, etat.Suivante)
		}
		if etat.EnCours || !strings.Contains(etat.Erreur, "au bout de 40 minutes") {
			t.Errorf("en cours : %v, erreur : %q", etat.EnCours, etat.Erreur)
		}
	})
}

func TestBrouillonsEtPlafond(t *testing.T) {
	g := &fauxGmail{}
	e := nouvelEssai(t, avecPistes(g, true))
	e.connecter()
	e.chercherEtAttendre("92", "1")
	e.reglerModele("3")
	contient(t, "page des pistes", e.get("/pistes"), "4 piste(s) en attente de brouillon", "0 brouillon(s) sur 3", "Préparer 3 brouillon(s)")

	contient(t, "annonce", e.preparerEtAttendre(), "3 brouillon(s) rangé(s) dans Gmail")
	if g.ouvertures != 1 {
		t.Errorf("boîte ouverte %d fois pour 3 brouillons, attendu 1", g.ouvertures)
	}
	if len(g.messages) != 3 {
		t.Fatalf("%d brouillons, attendu 3", len(g.messages))
	}
	for _, m := range g.messages {
		objet, _ := new(mime.WordDecoder).DecodeHeader(m.Header.Get("Subject"))
		if m.Header.Get("From") != "piotr.test@gmail.com" || !strings.HasPrefix(objet, "Candidature en alternance – ") ||
			strings.Contains(objet, "{entreprise}") {
			t.Errorf("brouillon : %v (objet %q)", m.Header, objet)
		}
	}
	// Le 4e : plafond atteint, rien de déposé, même depuis la fiche.
	contient(t, "plafond", e.preparerEtAttendre(), "Le plafond de brouillons du jour est atteint")
	reste, _ := e.base.PistesSansBrouillon(10)
	if len(reste) != 1 {
		t.Fatalf("pistes sans brouillon : %+v", reste)
	}
	fiche := fmt.Sprintf("/candidatures/%d", reste[0].CandidatureID)
	if r := e.post(fiche+"/brouillon", nil); r.statut != http.StatusUnprocessableEntity || !strings.Contains(r.corps, "plafond") {
		t.Errorf("brouillon depuis la fiche, plafond atteint : %d", r.statut)
	}
	if len(g.messages) != 3 {
		t.Errorf("%d brouillons après le plafond", len(g.messages))
	}
	// Le lendemain, le plafond repart : le dernier part depuis sa fiche.
	e.avancer(24 * time.Hour)
	attendre(t, "le lendemain", e.post(fiche+"/brouillon", nil), http.StatusSeeOther, fiche+"#piste")
	contient(t, "fiche", e.get(fiche), "Rangé dans Gmail le")
	// Une seconde fois : refusé, il est déjà dans Gmail.
	if r := e.post(fiche+"/brouillon", nil); !strings.Contains(r.corps, "déjà dans Gmail") {
		t.Errorf("deuxième brouillon de la même piste : %d", r.statut)
	}
	if len(g.messages) != 4 {
		t.Errorf("%d brouillons, attendu 4", len(g.messages))
	}
	// Préparer un brouillon ne change pas le statut : c'est Piotr qui marque « envoyée », après l'envoi.
	if cand, _ := e.base.Obtenir(reste[0].CandidatureID); cand.Statut != c.AEnvoyer {
		t.Errorf("préparer un brouillon a changé le statut : %s", cand.Statut)
	}
}

func TestBrouillonsIncomplets(t *testing.T) {
	g := &fauxGmail{}
	e := nouvelEssai(t, avecPistes(g, false)) // pas de Gmail
	e.connecter()
	e.chercherEtAttendre("92", "1")
	r := e.get("/pistes")
	contient(t, "ce qui manque", r, "l&#39;adresse Gmail", "le modèle de mail", "ton CV en PDF")
	absent(t, "ce qui manque", r, `action="/pistes/brouillons"`)
	contient(t, "refus", e.preparerEtAttendre(), "Il manque le modèle de mail")
	if len(g.messages) != 0 {
		t.Errorf("%d brouillons sans configuration", len(g.messages))
	}
}

func TestModeleRefuse(t *testing.T) {
	e := nouvelEssai(t)
	e.connecter()
	for nom, champs := range map[string]url.Values{
		"plafond 0":          {"objet": {"o"}, "corps": {"c"}, "plafond": {"0"}},
		"plafond 451":        {"objet": {"o"}, "corps": {"c"}, "plafond": {"451"}},
		"plafond illisible":  {"objet": {"o"}, "corps": {"c"}, "plafond": {"vingt"}},
		"objet sur 2 lignes": {"objet": {"o\r\nBcc: x@y.fr"}, "corps": {"c"}, "plafond": {"20"}},
		"corps trop long":    {"objet": {"o"}, "corps": {strings.Repeat("a", 5001)}, "plafond": {"20"}},
	} {
		if r := e.post("/reglages/modele", champs); r.statut != http.StatusUnprocessableEntity {
			t.Errorf("%s : %d", nom, r.statut)
		}
	}
	// Le CV : un vrai PDF seulement.
	for nom, contenu := range map[string][]byte{"cv.pdf": []byte("MZ pas un pdf"), "cv.docx": []byte("PK\x03\x04")} {
		if r := e.envoyerFichierA("/reglages/cv", nom, contenu); r.statut != http.StatusUnprocessableEntity {
			t.Errorf("CV %s : %d", nom, r.statut)
		}
	}
	if m, _ := e.base.LireModele(); m.Objet != "" || m.CVFichier != "" {
		t.Errorf("modèle changé par un refus : %+v", m)
	}
	// Un nouveau CV remplace l'ancien, et l'ancien fichier est effacé.
	e.envoyerFichierA("/reglages/cv", "cv1.pdf", cvFictif)
	e.envoyerFichierA("/reglages/cv", "cv2.pdf", cvFictif)
	if len(e.ranges()) != 1 {
		t.Errorf("fichiers rangés : %v", e.ranges())
	}
	contient(t, "réglages", e.get("/reglages/mail"), "CV actuel : cv2.pdf")
}

func TestPistesSansConnexionNiAutreOrigine(t *testing.T) {
	g := &fauxGmail{}
	e := nouvelEssai(t, avecPistes(g, true))
	attendre(t, "GET /pistes", e.get("/pistes"), http.StatusSeeOther, "/connexion")
	for _, chemin := range []string{"/pistes", "/pistes/brouillons", "/reglages/modele", "/candidatures/1/brouillon"} {
		attendre(t, "POST "+chemin, e.post(chemin, url.Values{"departement": {"92"}, "page": {"1"}}), http.StatusSeeOther, "/connexion")
	}
	e.connecter()
	autre := []string{"Origin", "https://pirate.example", "Sec-Fetch-Site", "cross-site"}
	for _, chemin := range []string{"/pistes", "/pistes/brouillons", "/reglages/modele"} {
		if r := e.post(chemin, url.Values{"departement": {"92"}, "page": {"1"}}, autre...); r.statut != http.StatusForbidden {
			t.Errorf("POST %s depuis une autre origine : %d", chemin, r.statut)
		}
	}
	if cs, _ := e.base.Lister(); len(cs) != 0 || len(g.messages) != 0 {
		t.Errorf("écrit sans droit : %d candidatures, %d brouillons", len(cs), len(g.messages))
	}
}

// chercheurLent : 30 entreprises, chaque page lue en 20 ms ; il note combien de pages sont lues en même temps.
type chercheurLent struct {
	enCours, maxi atomic.Int64
}

func (c *chercheurLent) Entreprises(_ context.Context, _ string, _ int) ([]pistes.Entreprise, int, error) {
	var es []pistes.Entreprise
	for i := range 30 {
		es = append(es, pistes.Entreprise{Siren: fmt.Sprintf("2000000%02d", i), Nom: fmt.Sprintf("Lent %d", i), Ville: "Paris"})
	}
	return es, 1, nil
}

func (c *chercheurLent) RecruteursLBA(context.Context, string, string) ([]pistes.Entreprise, error) {
	return nil, nil
}

func (c *chercheurLent) Lire(context.Context, string) (string, *url.URL, error) {
	n := c.enCours.Add(1)
	for m := c.maxi.Load(); n > m && !c.maxi.CompareAndSwap(m, n); m = c.maxi.Load() {
	}
	time.Sleep(20 * time.Millisecond)
	c.enCours.Add(-1)
	return "", nil, errors.New("introuvable")
}

// V1.3 : les sites sont lus en parallèle (comme le script de Piotr), jamais plus de sitesEnParallele à la fois.
func TestRechercheEnParallele(t *testing.T) {
	lent := &chercheurLent{}
	e := nouvelEssai(t, func(cfg *Config) { cfg.Chercheur = lent })
	e.connecter()
	contient(t, "fin", e.chercherEtAttendre("92", "1"), "30 sans site ni adresse utilisable")
	if m := lent.maxi.Load(); m < 2 || m > sitesEnParallele {
		t.Errorf("%d pages lues en même temps, attendu entre 2 et %d", m, sitesEnParallele)
	}
}

// V1.3 : une seule préparation à la fois ; une seconde demande, pendant qu'elle tourne, est refusée.
func TestPreparationUneSeuleFois(t *testing.T) {
	g := &fauxGmail{retenue: make(chan struct{})}
	e := nouvelEssai(t, avecPistes(g, true))
	e.connecter()
	e.chercherEtAttendre("92", "1")
	e.reglerModele("3")
	attendre(t, "première", e.post("/pistes/brouillons", nil), http.StatusSeeOther, "/pistes")
	contient(t, "en cours", e.get("/pistes"), "Préparation en cours", `<a href="/pistes" data-recharger>`) // une ancre ne rechargerait pas
	attendre(t, "seconde", e.post("/pistes/brouillons", nil), http.StatusSeeOther, "/pistes")
	contient(t, "refus", e.get("/pistes"), "déjà en préparation")
	close(g.retenue)
	contient(t, "fin", e.preparerEtAttendre(), "brouillon")
	if len(g.messages) != 3 {
		t.Errorf("%d brouillons, attendu 3 (une seule préparation)", len(g.messages))
	}
}

// V1.6 : les deux sources en une recherche. À la page 1, La bonne alternance d'abord, puis l'annuaire ; une
// entreprise dans les deux (Atelier Nord) n'est examinée qu'une fois, avec la source qui l'a trouvée en
// premier ; aux pages suivantes, La bonne alternance n'est pas relancée ; sans clé, l'annuaire seul.
func TestRechercheDeuxSources(t *testing.T) {
	e := nouvelEssai(t, avecPistes(&fauxGmail{}, true), func(cfg *Config) { cfg.CleLBA = "cle-lba-fictive" })
	e.connecter()
	avant := appelsLBA.Load()
	r := e.chercherEtAttendre("92", "1")
	contient(t, "fin", r, "avec 2 entreprise(s) de La bonne alternance", "5 piste(s) trouvée(s)", "1 déjà connue(s)")
	if n := appelsLBA.Load() - avant; n != 1 {
		t.Errorf("%d appels à La bonne alternance, attendu 1", n)
	}
	for nom, source := range map[string]string{"Nova Logiciel": "La bonne alternance", "Atelier Nord": "La bonne alternance", "Kestrel": "Recherche d'entreprises"} {
		if cand, _ := e.base.Obtenir(e.idDe(nom)); cand.Source != source {
			t.Errorf("%s : source %q, attendu %q", nom, cand.Source, source)
		}
	}
	// Page 2 : l'annuaire seul.
	avant = appelsLBA.Load()
	e.chercherEtAttendre("92", "2")
	if n := appelsLBA.Load() - avant; n != 0 {
		t.Errorf("La bonne alternance relancée à la page 2 (%d appels)", n)
	}
	// Sans clé : l'annuaire seul, sans erreur.
	sans := nouvelEssai(t, avecPistes(&fauxGmail{}, true))
	sans.connecter()
	avant = appelsLBA.Load()
	contient(t, "sans clé", sans.chercherEtAttendre("92", "1"), "4 piste(s) trouvée(s)", "La bonne alternance demande une clé")
	if n := appelsLBA.Load() - avant; n != 0 {
		t.Errorf("La bonne alternance appelée sans clé (%d appels)", n)
	}
}

// idDe : l'identifiant de la candidature de cette entreprise.
func (e *essai) idDe(entreprise string) int64 {
	e.t.Helper()
	cs, _ := e.base.Lister()
	for _, cand := range cs {
		if cand.Entreprise == entreprise {
			return cand.ID
		}
	}
	e.t.Fatalf("pas de candidature pour %s", entreprise)
	return 0
}
