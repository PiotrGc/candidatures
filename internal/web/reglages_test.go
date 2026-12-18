// Tests de passage de la V0.4 (les réglages), de bout en bout :
//   - chaque thème et chaque accent proposés ont leurs couleurs dans app.css (contraste.py les vérifie en AA) ;
//   - transparence réduite : la page porte data-transparence="reduite", que app.css sert sans aucun flou ;
//   - l'export JSON, renvoyé à une app vide, redonne les mêmes données.
//
// plus : l'export CSV (séparateur, BOM, formules neutralisées), une valeur inconnue refusée, et rien sans
// connexion ni depuis une autre origine.
package web

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/PiotrGc/candidatures/internal/base"
	c "github.com/PiotrGc/candidatures/internal/candidature"
)

// restaurerFichier envoie contenu comme le formulaire « Restaurer un export ».
func (e *essai) restaurerFichier(contenu []byte, entetes ...string) reponse {
	e.t.Helper()
	var corps bytes.Buffer
	m := multipart.NewWriter(&corps)
	f, _ := m.CreateFormFile("fichier", "candidatures.json")
	f.Write(contenu)
	m.Close()
	req, _ := http.NewRequest("POST", e.srv.URL+"/reglages/restaurer", &corps)
	req.Header.Set("Content-Type", m.FormDataContentType())
	for i := 0; i+1 < len(entetes); i += 2 {
		req.Header.Set(entetes[i], entetes[i+1])
	}
	return e.envoyer(req)
}

// valeurs : les valeurs d'une liste de choix.
func valeurs(liste []choix) []string {
	var vs []string
	for _, ch := range liste {
		vs = append(vs, ch.Valeur)
	}
	return vs
}

// Les thèmes et accents proposés sont exactement ceux qui ont un bloc de couleurs dans app.css : rien de
// proposé sans couleurs (que contraste.py vérifie), et rien dans le CSS qui ne soit pas proposé.
func TestThemesDansLeCSS(t *testing.T) {
	css, err := fichiersStatiques.ReadFile("statique/app.css")
	if err != nil {
		t.Fatal(err)
	}
	for attribut, liste := range map[string][]choix{"theme": themes, "accent": accents} {
		var dansCSS []string
		for _, m := range regexp.MustCompile(`\[data-`+attribut+`="(\w+)"\]\s*[,{]`).FindAllSubmatch(css, -1) {
			dansCSS = append(dansCSS, string(m[1]))
		}
		slices.Sort(dansCSS)
		proposes := valeurs(liste)
		slices.Sort(proposes)
		if !slices.Equal(dansCSS, proposes) {
			t.Errorf("%s : dans le CSS %v, proposés %v", attribut, dansCSS, proposes)
		}
	}
	// Le mode « réduire la transparence » retire le flou du verre.
	if !regexp.MustCompile(`\[data-transparence="reduite"\] \.verre \{[^}]*backdrop-filter: none`).Match(css) {
		t.Error("app.css : pas de règle sans flou pour data-transparence=\"reduite\"")
	}
}

func TestReglagesApparence(t *testing.T) {
	e := nouvelEssai(t)
	e.connecter()
	// Par défaut : comme l'appareil, nuit, bleu, avec le verre.
	r := e.get("/")
	contient(t, "accueil par défaut", r, `data-mode="appareil" data-theme="nuit" data-accent="bleu">`, `content="dark light"`)
	absent(t, "accueil par défaut", r, "data-transparence")

	attendre(t, "enregistrer", e.post("/reglages", url.Values{"mode": {"clair"}, "theme": {"sable"}, "accent": {"prune"},
		"transparence": {"reduite"}}), http.StatusSeeOther, "/reglages/apparence")
	// Chaque page, même une erreur, porte les réglages.
	for _, chemin := range []string{"/", "/candidatures", "/bilan", "/reglages", "/nimporte/quoi"} {
		contient(t, chemin, e.get(chemin), `data-mode="clair" data-theme="sable" data-accent="prune" data-transparence="reduite">`,
			`<meta name="color-scheme" content="light">`)
	}
	// La page Apparence montre les choix cochés.
	contient(t, "page apparence", e.get("/reglages/apparence"), `value="clair" checked`, `value="sable" checked`, `value="prune" checked`,
		`value="reduite" checked`)

	// Case décochée : la transparence revient.
	e.post("/reglages", url.Values{"mode": {"sombre"}, "theme": {"nuit"}, "accent": {"bleu"}})
	r = e.get("/")
	contient(t, "sombre", r, `data-mode="sombre"`, `content="dark"`)
	absent(t, "sombre", r, "data-transparence")

	// Une valeur inconnue : refusée, rien ne change.
	for _, champs := range []url.Values{
		{"mode": {"rose"}, "theme": {"nuit"}, "accent": {"bleu"}},
		{"mode": {"clair"}, "theme": {"\"><script>"}, "accent": {"bleu"}},
		{"mode": {"clair"}, "theme": {"nuit"}, "accent": {""}},
	} {
		if r := e.post("/reglages", champs); r.statut != http.StatusBadRequest {
			t.Errorf("%v : %d, attendu 400", champs, r.statut)
		}
	}
	if got, _ := e.base.LireReglages(); got != (base.Reglages{Mode: "sombre", Theme: "nuit", Accent: "bleu"}) {
		t.Errorf("réglages après refus : %+v", got)
	}
	// Un thème retiré dans une version suivante (encore en base) : la page prend le défaut.
	e.base.EnregistrerReglages(base.Reglages{Mode: "sombre", Theme: "ancien", Accent: "disparu"})
	contient(t, "thème inconnu en base", e.get("/"), `data-theme="nuit" data-accent="bleu"`)
}

// Le test de passage : l'export JSON, envoyé à une app vide, redonne les mêmes données.
func TestExportJSONRestaure(t *testing.T) {
	src := nouvelEssai(t)
	src.connecter()
	src.envoyerCandidature("Kestrel", "LinkedIn", "2026-12-01")
	src.creerEnBase("=HYPERLINK(\"http://pirate\")", c.Stage)
	id := src.creerEnBase("Atelier Nord", c.Alternance)
	if r, err := src.joindre(id, "cv", "cv.pdf", []byte("%PDF-1.7 fictif")); err != nil || r.statut != http.StatusSeeOther {
		t.Fatalf("joindre : %v %v", r.statut, err)
	}
	r := src.get("/export.json")
	if r.statut != http.StatusOK || r.entete.Get("Content-Type") != "application/json; charset=utf-8" ||
		r.entete.Get("Content-Disposition") != `attachment; filename="candidatures-2026-12-07.json"` {
		t.Fatalf("export.json : %d, %q, %q", r.statut, r.entete.Get("Content-Type"), r.entete.Get("Content-Disposition"))
	}
	avant, _ := src.base.Exporter()

	// Une app vide, avec son propre dossier de fichiers, encore vide.
	dst := nouvelEssai(t)
	dst.connecter()
	res := dst.restaurerFichier([]byte(r.corps))
	contient(t, "restauration", res, "3 candidature(s) restaurée(s).", "de côté, leur fichier n&#39;étant pas sur le disque : cv.pdf.")
	apres, _ := dst.base.Exporter()
	// Mêmes lignes, sauf la pièce : son fichier n'est pas dans le dossier de cette app-là.
	avant.ExporteLe, apres.ExporteLe = "", ""
	if !strings.Contains(res.corps, "1 pièce(s) jointe(s) laissée(s) de côté") || len(apres.Pieces) != 0 {
		t.Errorf("pièce sans fichier : %+v\n%s", apres.Pieces, section(t, res, "restaurer"))
	}
	avant.Pieces = []base.LignePiece{}
	if !reflect.DeepEqual(avant, apres) {
		t.Errorf("après restauration :\n%+v\navant :\n%+v", apres, avant)
	}
	// Une seconde restauration : refusée, l'app n'est plus vide.
	contient(t, "seconde restauration", dst.restaurerFichier([]byte(r.corps)), "une restauration ne se fait que dans une app vide")
	if l, _ := dst.base.Lister(); len(l) != 3 {
		t.Errorf("%d candidatures après le refus", len(l))
	}
}

func TestRestaurerRefuse(t *testing.T) {
	e := nouvelEssai(t)
	e.connecter()
	for nom, contenu := range map[string]string{
		"pas du JSON":            "Entreprise;Poste\nKestrel;Dev",
		"autre JSON":             `{"nom": "x"}`,
		"autre format":           `{"format": "autre", "version": 1}`,
		"ligne invalide":         `{"format": "candidatures", "version": 1, "exporte_le": "x", "candidatures": [{"id": 1, "entreprise": "A", "poste": "B", "type": "cdi", "statut": "a_envoyer", "cree_le": "2026-12-01T10:00:00Z", "modifie_le": "2026-12-01T10:00:00Z"}], "historique": [], "pieces": []}`,
		"vide":                   "",
		"champ en plus":          `{"format": "candidatures", "version": 1, "exporte_le": "x", "candidatures": [], "historique": [], "pieces": [], "secret": 1}`,
		"suivi d'un autre objet": `{"format": "candidatures", "version": 1, "exporte_le": "x", "candidatures": [], "historique": [], "pieces": []} {}`,
	} {
		r := e.restaurerFichier([]byte(contenu))
		if r.statut != http.StatusUnprocessableEntity || !strings.Contains(r.corps, `class="erreur" role="alert"`) {
			t.Errorf("%s : %d", nom, r.statut)
		}
	}
	if l, _ := e.base.Lister(); len(l) != 0 {
		t.Errorf("des refus ont écrit : %+v", l)
	}
	// Un export de 1 Mio passe (la limite de 256 Kio des formulaires ne s'applique pas ici)…
	gros := `{"format": "candidatures", "version": 1, "exporte_le": "2026-12-01T10:00:00Z", "candidatures": [], "historique": [], "pieces": []}` + strings.Repeat(" ", 1<<20)
	contient(t, "export de 1 Mio", e.restaurerFichier([]byte(gros)), "0 candidature(s) restaurée(s).")
	// … plus de 10 Mio : coupé.
	if r := e.restaurerFichier(bytes.Repeat([]byte(" "), 11<<20)); r.statut != http.StatusRequestEntityTooLarge {
		t.Errorf("11 Mio : %d", r.statut)
	}
}

func TestExportCSV(t *testing.T) {
	e := nouvelEssai(t)
	e.connecter()
	e.envoyerCandidature("Kestrel; « SAS »", "LinkedIn", "2026-12-01")
	e.creerEnBase("=HYPERLINK(\"http://pirate\")", c.Stage)
	r := e.get("/export.csv")
	if r.statut != http.StatusOK || r.entete.Get("Content-Type") != "text/csv; charset=utf-8" ||
		r.entete.Get("Content-Disposition") != `attachment; filename="candidatures-2026-12-07.csv"` {
		t.Fatalf("export.csv : %d, %q, %q", r.statut, r.entete.Get("Content-Type"), r.entete.Get("Content-Disposition"))
	}
	lignes := strings.Split(strings.TrimSuffix(r.corps, "\n"), "\n")
	attendu := []string{
		"\uFEFFid;entreprise;poste;type;statut;envoyee_le;dernier_contact_le;relance_le;source;lieu;lien;notes",
		`1;"Kestrel; « SAS »";Développeur;alternance;Envoyée;2026-12-01;2026-12-01;2026-12-11;LinkedIn;;;`,
		`2;"'=HYPERLINK(""http://pirate"")";Développeur Go;stage;À envoyer;;;;;;;`,
	}
	if !slices.Equal(lignes, attendu) {
		t.Errorf("CSV :\n%q\nattendu :\n%q", lignes, attendu)
	}
}

func TestCelluleSure(t *testing.T) {
	for entree, sortie := range map[string]string{
		"=1+1": "'=1+1", "+33 6": "'+33 6", "-2": "'-2", "@SUM(A1)": "'@SUM(A1)", "\tx": "'\tx", "\rx": "'\rx",
		"Kestrel": "Kestrel", "": "", "a=b": "a=b",
	} {
		if got := celluleSure(entree); got != sortie {
			t.Errorf("celluleSure(%q) = %q, attendu %q", entree, got, sortie)
		}
	}
}

func TestReglagesSansConnexionNiAutreOrigine(t *testing.T) {
	e := nouvelEssai(t)
	for _, chemin := range []string{"/reglages", "/export.json", "/export.csv"} {
		attendre(t, "GET "+chemin, e.get(chemin), http.StatusSeeOther, "/connexion")
	}
	attendre(t, "POST /reglages", e.post("/reglages", url.Values{"mode": {"clair"}, "theme": {"nuit"}, "accent": {"bleu"}}),
		http.StatusSeeOther, "/connexion")
	attendre(t, "POST /reglages/restaurer", e.restaurerFichier([]byte("{}")), http.StatusSeeOther, "/connexion")
	e.connecter()
	autre := []string{"Origin", "https://pirate.example", "Sec-Fetch-Site", "cross-site"}
	if r := e.post("/reglages", url.Values{"mode": {"clair"}, "theme": {"nuit"}, "accent": {"bleu"}}, autre...); r.statut != http.StatusForbidden {
		t.Errorf("réglages depuis une autre origine : %d", r.statut)
	}
	if r := e.restaurerFichier([]byte("{}"), autre...); r.statut != http.StatusForbidden {
		t.Errorf("restauration depuis une autre origine : %d", r.statut)
	}
	if got, _ := e.base.LireReglages(); got.Mode != "appareil" {
		t.Errorf("réglages changés : %+v", got)
	}
}

// V1.3 : /reglages est un menu de trois entrées ; chaque section a sa page, avec un lien de retour ; une
// section inconnue répond 404.
func TestMenuDesReglages(t *testing.T) {
	e := nouvelEssai(t)
	e.connecter()
	r := e.get("/reglages")
	contient(t, "menu", r, `href="/reglages/apparence"`, `href="/reglages/mail"`, `href="/reglages/donnees"`)
	absent(t, "menu", r, `name="theme"`, `name="objet"`, `action="/reglages/restaurer"`)
	for chemin, attendu := range map[string]string{"/reglages/apparence": `name="theme"`, "/reglages/mail": `name="objet"`,
		"/reglages/donnees": `action="/reglages/restaurer"`} {
		r := e.get(chemin)
		contient(t, chemin, r, attendu, `href="/reglages">‹ Réglages</a>`)
	}
	contient(t, "données", e.get("/reglages/donnees"), `href="/importer"`, `href="/export.json"`)
	if r := e.get("/reglages/inconnue"); r.statut != http.StatusNotFound {
		t.Errorf("section inconnue : %d", r.statut)
	}
	// L'onglet Chercher mène à la recherche d'entreprises, et il est marqué sur sa page.
	contient(t, "onglet", e.get("/"), `href="/pistes">`)
	contient(t, "page des pistes", e.get("/pistes"), `href="/pistes" aria-current="page"`)
}
