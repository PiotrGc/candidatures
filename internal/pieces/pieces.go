// Package pieces : les pièces jointes d'une candidature (CV, lettre, offre…). Ce qui est accepté, et le
// rangement sur le disque.
// Utilisé par : internal/base (les types Sorte et Type, gardés en base) et internal/web (l'envoi et le
// téléchargement). Ne touche pas à la base : elle ne garde que le nom rangé et le nom d'origine.
//
// Les règles viennent de la fiche OWASP sur l'envoi de fichiers (lue le 07/12/2026) :
//   - une liste blanche d'extensions (PDF, DOCX, ODT, TXT, MD), jamais une liste noire ;
//   - les premiers octets vérifiés EN PLUS de l'extension : un .exe renommé en .pdf est refusé ;
//   - le type annoncé par le navigateur (Content-Type) est ignoré : il se falsifie en une ligne ;
//   - le fichier est rangé sous un nom aléatoire tiré par l'app ; le nom d'origine n'est qu'une étiquette ;
//   - le dossier en 0700 et les fichiers en 0600 : seul le compte de l'app les lit.
package pieces

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

// TailleMax : 10 Mio par fichier (choix du cadrage, 05/12/2026). Un CV ou une lettre en PDF fait moins de 1 Mo.
const TailleMax = 10 << 20

// Sorte : ce qu'est la pièce pour la candidature (choix de Piotr, 07/12/2026). La valeur stockée ne change jamais.
type Sorte string

const (
	CV     Sorte = "cv"
	Lettre Sorte = "lettre"
	Offre  Sorte = "offre"
	Autre  Sorte = "autre"
)

var libellesSortes = map[Sorte]string{CV: "CV", Lettre: "Lettre", Offre: "Offre", Autre: "Autre"}

// Sortes rend les sortes, dans l'ordre d'affichage sur la fiche.
func Sortes() []Sorte { return []Sorte{CV, Lettre, Offre, Autre} }

// Libelle rend le nom affiché (« Lettre »).
func (s Sorte) Libelle() string { return libellesSortes[s] }

// LireSorte lit une sorte telle qu'elle est stockée (« lettre »). Tout autre texte est refusé.
func LireSorte(s string) (Sorte, error) {
	if _, ok := libellesSortes[Sorte(s)]; ok {
		return Sorte(s), nil
	}
	return "", fmt.Errorf("sorte de pièce inconnue %q", s)
}

// Type : le format du fichier, tiré de son extension puis vérifié sur son contenu.
type Type string

const (
	PDF  Type = "pdf"
	DOCX Type = "docx"
	ODT  Type = "odt"
	TXT  Type = "txt"
	MD   Type = "md"
)

// typesMime : le Content-Type renvoyé au téléchargement, fixé par l'app (jamais celui de l'envoi). Le
// Markdown part en text/plain : un navigateur ne l'interprète jamais.
var typesMime = map[Type]string{
	PDF:  "application/pdf",
	DOCX: "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	ODT:  "application/vnd.oasis.opendocument.text",
	TXT:  "text/plain; charset=utf-8",
	MD:   "text/plain; charset=utf-8",
}

// ContentType rend le type MIME à envoyer au téléchargement.
func (t Type) ContentType() string { return typesMime[t] }

// LireType lit un type tel qu'il est stocké (« pdf »). Tout autre texte est refusé.
func LireType(s string) (Type, error) {
	if _, ok := typesMime[Type(s)]; ok {
		return Type(s), nil
	}
	return "", fmt.Errorf("type de pièce inconnu %q", s)
}

// Les refus de Verifier.
var (
	ErrExtension = errors.New("seuls les fichiers PDF, DOCX, ODT, TXT et MD sont acceptés")
	ErrContenu   = errors.New("le contenu du fichier ne correspond pas à son extension : réenregistre-le au bon format depuis ton éditeur")
	ErrVide      = errors.New("le fichier est vide")
	ErrTropGros  = fmt.Errorf("le fichier dépasse %d Mo", TailleMax>>20)
)

// Verifier dit si un fichier envoyé est accepté, et rend son type. nom : le nom donné par le navigateur
// (seule sa dernière extension compte) ; contenu : le fichier entier (au plus TailleMax, lu par l'appelant).
// Erreurs : ErrExtension, ErrVide, ErrTropGros, ErrContenu.
func Verifier(nom string, contenu []byte) (Type, error) {
	t, err := LireType(strings.TrimPrefix(strings.ToLower(path.Ext(NomAffiche(nom))), "."))
	if err != nil {
		return "", ErrExtension
	}
	switch {
	case len(contenu) == 0:
		return "", ErrVide
	case len(contenu) > TailleMax:
		return "", ErrTropGros
	case !contenuValide(t, contenu):
		return "", ErrContenu
	}
	return t, nil
}

// contenuValide vérifie les premiers octets (la « signature ») selon le type :
//   - PDF : le fichier commence par « %PDF- » (norme ISO 32000) ;
//   - DOCX : une archive ZIP lisible qui contient [Content_Types].xml et word/document.xml (norme OOXML) ;
//   - ODT : une archive ZIP dont le premier fichier, « mimetype », dit « …opendocument.text » (norme ODF) ;
//   - TXT, MD : de l'UTF-8 valide, sans octet nul (un octet nul trahit un fichier binaire).
func contenuValide(t Type, c []byte) bool {
	switch t {
	case PDF:
		return bytes.HasPrefix(c, []byte("%PDF-"))
	case DOCX:
		z, err := zip.NewReader(bytes.NewReader(c), int64(len(c)))
		return err == nil && contient(z, "[Content_Types].xml") && contient(z, "word/document.xml")
	case ODT:
		z, err := zip.NewReader(bytes.NewReader(c), int64(len(c)))
		return err == nil && len(z.File) > 0 && z.File[0].Name == "mimetype" &&
			lirePetit(z.File[0]) == "application/vnd.oasis.opendocument.text"
	case TXT, MD:
		return utf8.Valid(c) && !bytes.Contains(c, []byte{0})
	}
	return false
}

// contient dit si l'archive a un fichier de ce nom. Seul le sommaire de l'archive est lu, rien n'est
// décompressé.
func contient(z *zip.Reader, nom string) bool {
	for _, f := range z.File {
		if f.Name == nom {
			return true
		}
	}
	return false
}

// lirePetit lit au plus 100 octets décompressés d'un fichier de l'archive. La limite protège d'une « bombe
// ZIP » (quelques Ko qui se décompressent en Go) : on n'a besoin que des 39 octets du type ODF.
func lirePetit(f *zip.File) string {
	r, err := f.Open()
	if err != nil {
		return ""
	}
	defer r.Close()
	b, _ := io.ReadAll(io.LimitReader(r, 100))
	return string(b)
}

// maxNom : 200 caractères au plus pour le nom affiché, comme les autres champs courts.
const maxNom = 200

// NomAffiche nettoie le nom d'origine, qui ne sert qu'à l'affichage et au nom proposé au téléchargement :
// seul le dernier morceau compte (après le dernier / ou \, donc « ../../etc/passwd » devient « passwd »),
// chaque caractère de contrôle devient une espace (un retour à la ligne ne peut pas casser un en-tête), les
// espaces autour sont retirées, et il est coupé à 200 caractères en gardant l'extension. Jamais vide.
func NomAffiche(nom string) string {
	if i := strings.LastIndexAny(nom, `/\`); i >= 0 {
		nom = nom[i+1:]
	}
	nom = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, nom))
	if nom == "" || nom == "." || nom == ".." {
		return "fichier"
	}
	if r := []rune(nom); len(r) > maxNom {
		ext := []rune(path.Ext(nom))
		if len(ext) > 10 { // une « extension » de plus de 10 caractères n'en est pas une : on coupe tout
			ext = nil
		}
		nom = string(r[:maxNom-len(ext)]) + string(ext)
	}
	return nom
}

// Dossier : le dossier où sont rangés les fichiers (/data/fichiers dans le conteneur, V0.6).
type Dossier struct{ chemin string }

// OuvrirDossier crée le dossier s'il n'existe pas, en 0700.
func OuvrirDossier(chemin string) (Dossier, error) {
	if err := os.MkdirAll(chemin, 0o700); err != nil {
		return Dossier{}, fmt.Errorf("dossier des pièces jointes : %w", err)
	}
	return Dossier{chemin}, nil
}

// ErrNomRange : un nom qui n'a pas la forme de ceux que tire Ranger. Refusé avant tout accès au disque :
// aucun chemin n'est jamais construit avec autre chose qu'un nom tiré par l'app.
var ErrNomRange = errors.New("nom de fichier rangé invalide")

// NomRangeValide dit si nom a la forme d'un nom tiré par Ranger : 26 caractères de A à Z et de 2 à 7
// (rand.Text, en base 32). Ni point, ni barre : il ne peut pas sortir du dossier.
func NomRangeValide(nom string) bool {
	if len(nom) != 26 {
		return false
	}
	for _, r := range nom {
		if !(r >= 'A' && r <= 'Z' || r >= '2' && r <= '7') {
			return false
		}
	}
	return true
}

// Ranger écrit le contenu sous un nouveau nom aléatoire (128 bits de hasard) et rend ce nom.
// L'écriture se fait d'abord dans un fichier temporaire du même dossier, vidé sur le disque (Sync), puis
// renommé : une coupure au milieu ne laisse jamais un fichier à moitié écrit sous un nom valide.
func (d Dossier) Ranger(contenu []byte) (string, error) {
	tmp, err := os.CreateTemp(d.chemin, ".envoi-*") // créé en 0600
	if err != nil {
		return "", err
	}
	_, err = tmp.Write(contenu)
	if err == nil {
		err = tmp.Sync()
	}
	if errFermer := tmp.Close(); err == nil {
		err = errFermer
	}
	nom := rand.Text()
	if err == nil {
		err = os.Rename(tmp.Name(), filepath.Join(d.chemin, nom))
	}
	if err != nil {
		os.Remove(tmp.Name())
		return "", fmt.Errorf("ranger la pièce jointe : %w", err)
	}
	return nom, nil
}

// Ouvrir ouvre un fichier rangé, pour le téléchargement. Erreur ErrNomRange si nom n'en est pas un.
func (d Dossier) Ouvrir(nom string) (*os.File, error) {
	if !NomRangeValide(nom) {
		return nil, ErrNomRange
	}
	return os.Open(filepath.Join(d.chemin, nom))
}

// Effacer supprime un fichier rangé. Un fichier déjà absent n'est pas une erreur (le but est atteint).
func (d Dossier) Effacer(nom string) error {
	if !NomRangeValide(nom) {
		return ErrNomRange
	}
	if err := os.Remove(filepath.Join(d.chemin, nom)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
