// Tests des pièces jointes : ce qui est accepté (extension ET premiers octets), le nom affiché, et le
// rangement sur le disque sous un nom aléatoire. Les documents de test sont fabriqués ici, en mémoire.
package pieces

import (
	"archive/zip"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// zipAvec fabrique une archive ZIP en mémoire, avec ces fichiers dans cet ordre. Le premier est « stocké »
// (sans compression), comme le veut la norme ODF pour le fichier mimetype.
func zipAvec(t *testing.T, fichiers ...[2]string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for i, f := range fichiers {
		methode := zip.Deflate
		if i == 0 {
			methode = zip.Store
		}
		w, err := z.CreateHeader(&zip.FileHeader{Name: f[0], Method: methode})
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(f[1]))
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func docx(t *testing.T) []byte {
	return zipAvec(t, [2]string{"[Content_Types].xml", "<Types/>"}, [2]string{"word/document.xml", "<w:document/>"})
}

func odt(t *testing.T) []byte {
	return zipAvec(t, [2]string{"mimetype", "application/vnd.oasis.opendocument.text"}, [2]string{"content.xml", "<office/>"})
}

func TestVerifierAccepte(t *testing.T) {
	for _, cas := range []struct {
		nom     string
		contenu []byte
		attendu Type
	}{
		{"CV Piotr 2026.pdf", []byte("%PDF-1.7\n1 0 obj\n"), PDF},
		{"LETTRE.PDF", []byte("%PDF-1.4"), PDF}, // l'extension se lit sans tenir compte des majuscules
		{"lettre.docx", docx(t), DOCX},
		{"lettre.odt", odt(t), ODT},
		{"offre.txt", []byte("Alternance DevOps, Paris\nRythme 3/1\n"), TXT},
		{"notes.md", []byte("# Offre\n- Go\n- Kubernetes é ü 🚀\n"), MD},
	} {
		if got, err := Verifier(cas.nom, cas.contenu); err != nil || got != cas.attendu {
			t.Errorf("%s : %q, %v ; attendu %q", cas.nom, got, err, cas.attendu)
		}
	}
}

// Les refus du plan (un .html, un .exe renommé en .pdf, 11 Mo), et les autres pièges réalistes.
func TestVerifierRefuse(t *testing.T) {
	gros := append([]byte("%PDF-1.7\n"), make([]byte, 11<<20)...)
	for _, cas := range []struct {
		nom     string
		contenu []byte
		erreur  error
	}{
		{"page.html", []byte("<html><script>alert(1)</script>"), ErrExtension},
		{"cv.pdf.html", []byte("%PDF-1.7"), ErrExtension}, // double extension : seule la dernière compte
		{"programme.exe", []byte("MZ\x90\x00"), ErrExtension},
		{"cv", []byte("%PDF-1.7"), ErrExtension},                             // pas d'extension
		{"cv.pdf", []byte("MZ\x90\x00\x03\x00\x00\x00"), ErrContenu},         // un .exe renommé en .pdf
		{"cv.pdf", []byte("<html><script>alert(1)</script>"), ErrContenu},    // une page web renommée
		{"lettre.docx", odt(t), ErrContenu},                                  // un ZIP, mais pas un document Word
		{"lettre.docx", []byte("PK\x03\x04pas vraiment un zip"), ErrContenu}, // une archive cassée
		{"lettre.odt", docx(t), ErrContenu},
		{"lettre.odt", zipAvec(t, [2]string{"mimetype", "application/vnd.oasis.opendocument.spreadsheet"}), ErrContenu}, // un tableur
		{"notes.txt", []byte("texte\x00binaire"), ErrContenu},                                                           // un octet nul : ce n'est pas du texte
		{"notes.md", []byte{0xff, 0xfe, 'a'}, ErrContenu},                                                               // pas de l'UTF-8
		{"vide.pdf", nil, ErrVide},
		{"gros.pdf", gros, ErrTropGros},
	} {
		if _, err := Verifier(cas.nom, cas.contenu); !errors.Is(err, cas.erreur) {
			t.Errorf("%s (%d octets) : %v, attendu %v", cas.nom, len(cas.contenu), err, cas.erreur)
		}
	}
	// Pile 10 Mio : accepté ; un octet de plus : refusé.
	limite := append([]byte("%PDF-1.7\n"), make([]byte, TailleMax-9)...)
	if _, err := Verifier("limite.pdf", limite); err != nil {
		t.Errorf("pile %d octets : %v", TailleMax, err)
	}
	if _, err := Verifier("limite.pdf", append(limite, 0)); !errors.Is(err, ErrTropGros) {
		t.Errorf("%d octets : %v, attendu ErrTropGros", TailleMax+1, err)
	}
}

// Le nom d'origine n'est qu'une étiquette affichée : on n'en garde que le dernier morceau, sans caractère de
// contrôle, et il n'est jamais vide.
func TestNomAffiche(t *testing.T) {
	for entree, attendu := range map[string]string{
		"CV Piotr.pdf":                    "CV Piotr.pdf",
		"../../etc/passwd":                "passwd",
		`C:\Users\piotr\Documents\cv.pdf`: "cv.pdf",
		"cv\r\nSet-Cookie: x=1.pdf":       "cv  Set-Cookie: x=1.pdf",
		"nul\x00.pdf":                     "nul .pdf",
		"  lettre.pdf  ":                  "lettre.pdf",
		"":                                "fichier",
		"../":                             "fichier",
		strings.Repeat("é", 300) + ".pdf": strings.Repeat("é", 196) + ".pdf",
	} {
		if got := NomAffiche(entree); got != attendu {
			t.Errorf("NomAffiche(%q) = %q, attendu %q", entree, got, attendu)
		}
	}
}

func TestDossier(t *testing.T) {
	racine := t.TempDir()
	d, err := OuvrirDossier(filepath.Join(racine, "fichiers"))
	if err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(filepath.Join(racine, "fichiers"))
	if info.Mode().Perm() != 0o700 {
		t.Errorf("droits du dossier %v, attendu 0700", info.Mode().Perm())
	}

	nom1, err := d.Ranger([]byte("%PDF-1.7 un"))
	if err != nil {
		t.Fatal(err)
	}
	nom2, _ := d.Ranger([]byte("%PDF-1.7 deux"))
	if nom1 == nom2 || !NomRangeValide(nom1) || !NomRangeValide(nom2) {
		t.Errorf("noms rangés %q et %q : attendu deux noms aléatoires différents", nom1, nom2)
	}
	info, _ = os.Stat(filepath.Join(racine, "fichiers", nom1))
	if info.Mode().Perm() != 0o600 {
		t.Errorf("droits du fichier %v, attendu 0600", info.Mode().Perm())
	}
	// Rien d'autre dans le dossier : pas de fichier temporaire oublié.
	if entrees, _ := os.ReadDir(filepath.Join(racine, "fichiers")); len(entrees) != 2 {
		t.Errorf("%d fichiers dans le dossier, attendu 2", len(entrees))
	}

	f, err := d.Ouvrir(nom1)
	if err != nil {
		t.Fatal(err)
	}
	var lu bytes.Buffer
	lu.ReadFrom(f)
	f.Close()
	if lu.String() != "%PDF-1.7 un" {
		t.Errorf("relu %q", lu.String())
	}

	if err := d.Effacer(nom1); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Ouvrir(nom1); err == nil {
		t.Error("fichier encore là après Effacer")
	}
	// Un nom qui ne vient pas de Ranger est refusé avant tout accès au disque.
	// « ../../../../../../etc/pass » fait pile 26 caractères : seul le contrôle des caractères le refuse.
	for _, piege := range []string{"../base.db", "/etc/passwd", "", "abc", nom2 + "/..", "../../../../../../etc/pass"} {
		if _, err := d.Ouvrir(piege); !errors.Is(err, ErrNomRange) {
			t.Errorf("Ouvrir(%q) : %v, attendu ErrNomRange", piege, err)
		}
		if err := d.Effacer(piege); !errors.Is(err, ErrNomRange) {
			t.Errorf("Effacer(%q) : %v, attendu ErrNomRange", piege, err)
		}
	}
}

func TestSortes(t *testing.T) {
	if len(Sortes()) != 4 || Sortes()[0] != CV || CV.Libelle() != "CV" || Autre.Libelle() != "Autre" {
		t.Errorf("sortes : %v", Sortes())
	}
	if _, err := LireSorte("lettre"); err != nil {
		t.Error(err)
	}
	if _, err := LireSorte("photo"); err == nil {
		t.Error("sorte inconnue acceptée")
	}
}
