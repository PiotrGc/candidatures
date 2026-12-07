// Tests de passage de la V0.2 (les pièces jointes), de bout en bout :
//   - un .html, un .exe renommé en .pdf et un fichier de 11 Mo sont refusés ;
//   - un nom de fichier piégé (../../etc/passwd, guillemets, retour à la ligne) ne sort jamais du dossier et
//     ne casse pas l'en-tête du téléchargement ;
//   - supprimer une candidature supprime ses fichiers ;
//
// plus : sans connexion et depuis une autre origine, rien n'est rangé ; une pièce ne se lit que par sa candidature.
package web

import (
	"bytes"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	c "github.com/PiotrGc/candidatures/internal/candidature"
	"github.com/PiotrGc/candidatures/internal/pieces"
)

// joindre envoie un fichier comme le formulaire de la fiche (multipart/form-data). entetes : des paires
// nom, valeur en plus. L'erreur est celle du client (connexion coupée par le serveur, par exemple).
func (e *essai) joindre(id int64, sorte, nom string, contenu []byte, entetes ...string) (reponse, error) {
	e.t.Helper()
	var corps bytes.Buffer
	m := multipart.NewWriter(&corps)
	m.WriteField("sorte", sorte)
	f, _ := m.CreateFormFile("fichier", nom)
	f.Write(contenu)
	m.Close()
	req, _ := http.NewRequest("POST", e.srv.URL+"/candidatures/"+strconv.FormatInt(id, 10)+"/pieces", &corps)
	req.Header.Set("Content-Type", m.FormDataContentType())
	for i := 0; i+1 < len(entetes); i += 2 {
		req.Header.Set(entetes[i], entetes[i+1])
	}
	res, err := e.client.Do(req)
	if err != nil {
		return reponse{}, err
	}
	defer res.Body.Close()
	var lu bytes.Buffer
	lu.ReadFrom(res.Body)
	return reponse{res.StatusCode, res.Header, lu.String()}, nil
}

// ranges : les fichiers présents dans le dossier des pièces jointes.
func (e *essai) ranges() []string {
	entrees, _ := os.ReadDir(e.dossier)
	var noms []string
	for _, x := range entrees {
		noms = append(noms, x.Name())
	}
	return noms
}

var unPDF = []byte("%PDF-1.7\n1 0 obj << /Type /Catalog >> endobj\n%%EOF\n")

func TestJoindreEtTelecharger(t *testing.T) {
	e := nouvelEssai(t)
	e.connecter()
	id := e.creerEnBase("Atelier Nord", c.Stage)
	r, err := e.joindre(id, "cv", "CV Piotr 2026.pdf", unPDF)
	if err != nil {
		t.Fatal(err)
	}
	attendre(t, "joindre", r, http.StatusSeeOther, "/candidatures/1#pieces")
	// Rangé sous un nom aléatoire, et rien d'autre dans le dossier.
	if noms := e.ranges(); len(noms) != 1 || !pieces.NomRangeValide(noms[0]) {
		t.Fatalf("dossier : %v", noms)
	}
	contient(t, "fiche", e.get("/candidatures/1"), "CV Piotr 2026.pdf", `href="/candidatures/1/pieces/1"`, "Retirer")

	r = e.get("/candidatures/1/pieces/1")
	if r.statut != http.StatusOK || r.corps != string(unPDF) {
		t.Fatalf("téléchargement : %d, %d octets", r.statut, len(r.corps))
	}
	disposition, params, err := mime.ParseMediaType(r.entete.Get("Content-Disposition"))
	if err != nil || disposition != "attachment" || params["filename"] != "CV Piotr 2026.pdf" {
		t.Errorf("Content-Disposition %q (%v)", r.entete.Get("Content-Disposition"), err)
	}
	for nom, attendu := range map[string]string{"Content-Type": "application/pdf", "X-Content-Type-Options": "nosniff", "Cache-Control": "no-store"} {
		if got := r.entete.Get(nom); got != attendu {
			t.Errorf("%s = %q, attendu %q", nom, got, attendu)
		}
	}
}

func TestPiecesRefusees(t *testing.T) {
	e := nouvelEssai(t)
	e.connecter()
	id := e.creerEnBase("Atelier Nord", c.Stage)
	for _, cas := range []struct {
		quoi, nom string
		contenu   []byte
		message   string
	}{
		{"un .html", "page.html", []byte("<html><script>alert(1)</script>"), "Seuls les fichiers PDF"},
		{"un .exe renommé en .pdf", "cv.pdf", []byte("MZ\x90\x00\x03\x00\x00\x00programme"), "ne correspond pas"},
		{"10 Mio et 1 octet", "gros.pdf", append(append([]byte{}, unPDF...), make([]byte, pieces.TailleMax)...), "dépasse 10 Mo"},
		{"un fichier vide", "vide.pdf", nil, "est vide"},
		{"aucun fichier choisi", "", nil, "Choisis un fichier"}, // le navigateur envoie alors un nom vide
	} {
		r, err := e.joindre(id, "cv", cas.nom, cas.contenu)
		if err != nil {
			t.Fatalf("%s : %v", cas.quoi, err)
		}
		if r.statut != http.StatusUnprocessableEntity || !strings.Contains(r.corps, cas.message) {
			t.Errorf("%s : %d, attendu 422 avec « %s »", cas.quoi, r.statut, cas.message)
		}
	}
	// 11 Mo : la requête est coupée avant d'être lue en entier (413). Selon le moment de la coupure, le client
	// reçoit le 413 ou voit sa connexion fermée : dans les deux cas, rien n'est rangé.
	if r, err := e.joindre(id, "cv", "onze.pdf", append(append([]byte{}, unPDF...), make([]byte, 11<<20)...)); err == nil && r.statut != http.StatusRequestEntityTooLarge {
		t.Errorf("11 Mo : %d, attendu 413", r.statut)
	}
	// Une sorte inventée : refusée aussi.
	if r, _ := e.joindre(id, "photo", "cv.pdf", unPDF); r.statut != http.StatusUnprocessableEntity {
		t.Errorf("sorte inconnue : %d, attendu 422", r.statut)
	}
	if noms := e.ranges(); len(noms) != 0 {
		t.Errorf("fichiers rangés malgré les refus : %v", noms)
	}
	if ps, _ := e.base.Pieces(id); len(ps) != 0 {
		t.Errorf("%d pièces en base malgré les refus", len(ps))
	}
}

func TestNomDeFichierPiege(t *testing.T) {
	e := nouvelEssai(t)
	e.connecter()
	id := e.creerEnBase("Atelier Nord", c.Stage)
	for i, cas := range []struct{ envoye, affiche string }{
		{"../../etc/passwd.pdf", "passwd.pdf"},
		{"..\\..\\Windows\\cv.pdf", "cv.pdf"},
		// Un retour à la ligne : le client (comme un navigateur) l'encode déjà en %0D%0A dans la requête, un vrai
		// \r\n couperait l'en-tête de la partie. Il arrive donc en texte, et ne doit rien injecter. Les vrais
		// caractères de contrôle sont testés dans internal/pieces (TestNomAffiche).
		{"cv \"final\"\r\nX-Pirate: oui.pdf", "cv \"final\"%0D%0AX-Pirate: oui.pdf"},
		{"lettre été 2026 ✓.pdf", "lettre été 2026 ✓.pdf"},
	} {
		r, err := e.joindre(id, "autre", cas.envoye, unPDF)
		if err != nil || r.statut != http.StatusSeeOther {
			t.Fatalf("%q : %d, %v", cas.envoye, r.statut, err)
		}
		r = e.get("/candidatures/1/pieces/" + strconv.Itoa(i+1))
		if r.entete.Get("X-Pirate") != "" {
			t.Errorf("%q : un en-tête a été injecté", cas.envoye)
		}
		_, params, err := mime.ParseMediaType(r.entete.Get("Content-Disposition"))
		if err != nil || params["filename"] != cas.affiche {
			t.Errorf("%q : Content-Disposition %q (%v), attendu le nom %q", cas.envoye, r.entete.Get("Content-Disposition"), err, cas.affiche)
		}
	}
	// Tous les fichiers sont dans le dossier, sous des noms aléatoires ; rien n'est sorti à côté.
	noms := e.ranges()
	for _, n := range noms {
		if !pieces.NomRangeValide(n) {
			t.Errorf("fichier rangé sous %q", n)
		}
	}
	if len(noms) != 4 {
		t.Errorf("%d fichiers dans le dossier, attendu 4", len(noms))
	}
	voisins, _ := os.ReadDir(filepath.Dir(e.dossier))
	for _, v := range voisins {
		if v.Name() != "fichiers" && !strings.HasPrefix(v.Name(), "test.db") {
			t.Errorf("fichier sorti du dossier : %s", v.Name())
		}
	}
}

func TestPieceDUneAutreCandidature(t *testing.T) {
	e := nouvelEssai(t)
	e.connecter()
	e.creerEnBase("Atelier Nord", c.Stage)
	e.creerEnBase("Kestrel", c.Alternance)
	e.joindre(1, "cv", "cv.pdf", unPDF)
	for _, chemin := range []string{"/candidatures/2/pieces/1", "/candidatures/2/pieces/1/retirer", "/candidatures/1/pieces/99", "/candidatures/1/pieces/abc"} {
		if r := e.get(chemin); r.statut != http.StatusNotFound {
			t.Errorf("GET %s : %d, attendu 404", chemin, r.statut)
		}
	}
	if r := e.post("/candidatures/2/pieces/1/retirer", nil); r.statut != http.StatusNotFound {
		t.Errorf("retirer par une autre candidature : %d, attendu 404", r.statut)
	}
	if len(e.ranges()) != 1 {
		t.Error("le fichier a disparu")
	}
}

func TestRetirerUnePiece(t *testing.T) {
	e := nouvelEssai(t)
	e.connecter()
	id := e.creerEnBase("Atelier Nord", c.Stage)
	e.joindre(id, "cv", "cv.pdf", unPDF)
	e.joindre(id, "lettre", "lettre.txt", []byte("Madame, Monsieur,\n"))
	contient(t, "confirmation", e.get("/candidatures/1/pieces/1/retirer"), "Retirer cv.pdf ?", "Ça ne se défait pas")
	attendre(t, "retirer", e.post("/candidatures/1/pieces/1/retirer", nil), http.StatusSeeOther, "/candidatures/1#pieces")
	if ps, _ := e.base.Pieces(id); len(ps) != 1 || ps[0].Nom != "lettre.txt" {
		t.Errorf("pièces après retrait : %+v", ps)
	}
	if len(e.ranges()) != 1 {
		t.Errorf("fichiers après retrait : %v", e.ranges())
	}
}

func TestSupprimerEffaceLesFichiers(t *testing.T) {
	e := nouvelEssai(t)
	e.connecter()
	id := e.creerEnBase("Atelier Nord", c.Stage)
	garde := e.creerEnBase("Kestrel", c.Alternance)
	e.joindre(id, "cv", "cv.pdf", unPDF)
	e.joindre(id, "offre", "offre.md", []byte("# Offre\n"))
	e.joindre(garde, "cv", "cv.pdf", unPDF)
	attendre(t, "supprimer", e.post("/candidatures/1/supprimer", nil), http.StatusSeeOther, "/candidatures")
	// Seul le fichier de l'autre candidature reste.
	if noms := e.ranges(); len(noms) != 1 {
		t.Errorf("fichiers après la suppression : %v, attendu 1", noms)
	}
	if r := e.get("/candidatures/2/pieces/3"); r.statut != http.StatusOK {
		t.Errorf("la pièce de l'autre candidature : %d", r.statut)
	}
}

func TestPiecesSansConnexionNiAutreOrigine(t *testing.T) {
	e := nouvelEssai(t)
	e.creerEnBase("Atelier Nord", c.Stage)
	r, err := e.joindre(1, "cv", "cv.pdf", unPDF)
	if err != nil {
		t.Fatal(err)
	}
	attendre(t, "joindre sans connexion", r, http.StatusSeeOther, "/connexion")
	e.connecter()
	if r, _ := e.joindre(1, "cv", "cv.pdf", unPDF, "Sec-Fetch-Site", "cross-site"); r.statut != http.StatusForbidden {
		t.Errorf("joindre depuis un autre site : %d, attendu 403", r.statut)
	}
	if noms := e.ranges(); len(noms) != 0 {
		t.Errorf("fichiers rangés : %v", noms)
	}
	e.joindre(1, "cv", "cv.pdf", unPDF)
	e.post("/deconnexion", url.Values{})
	attendre(t, "télécharger sans connexion", e.get("/candidatures/1/pieces/1"), http.StatusSeeOther, "/connexion")
}
