// Tests de l'export et de la restauration (V0.4) : l'export d'une base, passé par JSON et restauré dans une
// base vide, redonne exactement les mêmes lignes ; une base non vide, un autre fichier ou une ligne fausse
// sont refusés, sans rien écrire. Et les réglages d'apparence.
package base

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	c "github.com/PiotrGc/candidatures/internal/candidature"
	"github.com/PiotrGc/candidatures/internal/pieces"
)

// remplir : trois candidatures fictives, avec un historique (dont une heure d'entretien) et deux pièces.
func remplir(t *testing.T, b *Base) {
	t.Helper()
	a, _ := b.Creer(brouillon("Atelier Nord"))
	envoyee := brouillon("Kestrel <script>")
	envoyee.Statut, envoyee.Notes = c.Envoyee, "Notes\nsur deux lignes ; « guillemets »"
	envoyee.EnvoyeeLe, envoyee.DernierContact = jour(t, "2026-11-20"), jour(t, "2026-11-20")
	envoyee.Adresse = "rh@kestrel.fr"
	k, err := b.Creer(envoyee)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.ChangerStatutHeure(k, c.Entretien, jour(t, "2026-12-10"), "14:30"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Creer(brouillon("Lumen")); err != nil {
		t.Fatal(err)
	}
	for _, p := range []struct {
		id int64
		p  Piece
	}{{a, piece(pieces.CV, "cv.pdf", range26("A"))}, {k, piece(pieces.Offre, "offre.pdf", range26("B"))}} {
		if _, err := b.AjouterPiece(p.id, p.p); err != nil {
			t.Fatal(err)
		}
	}
}

func partout(string) bool { return true }

func TestExportRestaure(t *testing.T) {
	src, _ := nouvelle(t)
	remplir(t, src)
	avant, err := src.Exporter()
	if err != nil {
		t.Fatal(err)
	}
	if len(avant.Candidatures) != 3 || len(avant.Historique) != 4 || len(avant.Pieces) != 2 {
		t.Fatalf("export : %d candidatures, %d passages, %d pièces", len(avant.Candidatures), len(avant.Historique), len(avant.Pieces))
	}
	// Le passage par JSON, comme le fichier téléchargé puis renvoyé.
	texte, err := json.Marshal(avant)
	if err != nil {
		t.Fatal(err)
	}
	var lu Export
	if err := json.Unmarshal(texte, &lu); err != nil {
		t.Fatal(err)
	}
	dst, _ := nouvelle(t)
	n, sans, err := dst.Restaurer(lu, partout)
	if err != nil || n != 3 || len(sans) != 0 {
		t.Fatalf("Restaurer = %d, %v, %v", n, sans, err)
	}
	apres, err := dst.Exporter()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(avant, apres) {
		t.Errorf("après restauration :\n%+v\navant :\n%+v", apres, avant)
	}
	// Et l'app relit ces données comme les siennes : la candidature, son historique avec l'heure.
	k, err := dst.Obtenir(2)
	if err != nil || k.Entreprise != "Kestrel <script>" || k.Statut != c.Entretien {
		t.Errorf("Obtenir(2) = %+v, %v", k, err)
	}
	h, _ := dst.Historique(2)
	if len(h) != 2 || h[1].Heure != "14:30" {
		t.Errorf("historique %+v", h)
	}
	// Une nouvelle candidature après la restauration prend un identifiant libre.
	if id, err := dst.Creer(brouillon("Après")); err != nil || id != 4 {
		t.Errorf("Creer après restauration = %d, %v", id, err)
	}
}

func TestRestaurerPiecesSansFichier(t *testing.T) {
	src, _ := nouvelle(t)
	remplir(t, src)
	e, _ := src.Exporter()
	dst, _ := nouvelle(t)
	seulA := func(f string) bool { return f == range26("A") }
	if n, sans, err := dst.Restaurer(e, seulA); err != nil || n != 3 || !reflect.DeepEqual(sans, []string{"offre.pdf"}) {
		t.Fatalf("Restaurer = %d, %v, %v", n, sans, err)
	}
	if ps, _ := dst.Pieces(2); len(ps) != 0 {
		t.Errorf("la pièce sans fichier a été restaurée : %+v", ps)
	}
	if ps, _ := dst.Pieces(1); len(ps) != 1 {
		t.Errorf("la pièce avec fichier manque : %+v", ps)
	}
}

func TestRestaurerRefuse(t *testing.T) {
	src, _ := nouvelle(t)
	remplir(t, src)
	bon, _ := src.Exporter()

	// Dans une base qui a déjà des candidatures : refusé, la base reste telle quelle.
	if _, _, err := src.Restaurer(bon, partout); !errors.Is(err, ErrBaseNonVide) {
		t.Errorf("base non vide : %v", err)
	}

	texte := func(s string) *string { return &s }
	cas := map[string]func(e *Export){
		"autre format":                 func(e *Export) { e.Format = "autre" },
		"autre version":                func(e *Export) { e.Version = 4 },
		"statut inconnu":               func(e *Export) { e.Candidatures[0].Statut = "perdue" },
		"type inconnu":                 func(e *Export) { e.Candidatures[0].Type = "cdi" },
		"entreprise vide":              func(e *Export) { e.Candidatures[0].Entreprise = " " },
		"lien javascript":              func(e *Export) { e.Candidatures[0].Lien = "javascript:alert(1)" },
		"adresse fausse":               func(e *Export) { e.Candidatures[0].Adresse = "rh@kestrel.fr, x@y.fr" },
		"jour impossible":              func(e *Export) { e.Candidatures[1].EnvoyeeLe = texte("2026-02-30") },
		"horodatage faux":              func(e *Export) { e.Candidatures[0].CreeLe = "hier" },
		"passage inconnu":              func(e *Export) { e.Historique[1].Vers = "perdue" }, // pas la dernière ligne de Kestrel
		"passage d'un inconnu":         func(e *Export) { e.Historique[0].De = texte("perdue") },
		"heure hors entretien":         func(e *Export) { e.Historique[0].Heure = texte("10:00") },
		"heure impossible":             func(e *Export) { e.Historique[2].Heure = texte("25:00") }, // le passage à « entretien » de Kestrel
		"candidature manquante":        func(e *Export) { e.Historique[0].CandidatureID = 99 },
		"pièce hors du dossier":        func(e *Export) { e.Pieces[0].Fichier = "../../../../etc/passwd" },
		"sorte inconnue":               func(e *Export) { e.Pieces[0].Sorte = "photo" },
		"type de pièce inconnu":        func(e *Export) { e.Pieces[0].Type = "exe" },
		"identifiant en double":        func(e *Export) { e.Candidatures[1].ID = e.Candidatures[0].ID },
		"pièce trop grosse":            func(e *Export) { e.Pieces[0].Taille = 11 << 20 },
		"pièce d'une inconnue":         func(e *Export) { e.Pieces[0].CandidatureID = 99 },
		"identifiant 0":                func(e *Export) { e.Candidatures[2].ID, e.Historique[3].CandidatureID = 0, 0 }, // Lumen et sa ligne d'historique
		"identifiant négatif":          func(e *Export) { e.Candidatures[2].ID, e.Historique[3].CandidatureID = -3, -3 },
		"passage d'identifiant 0":      func(e *Export) { e.Historique[1].ID = 0 },
		"pièce d'identifiant 0":        func(e *Export) { e.Pieces[1].ID = 0 },
		"historique manquant":          func(e *Export) { e.Historique = e.Historique[:3] },
		"historique qui mène ailleurs": func(e *Export) { e.Historique[2].Vers = "refus"; e.Historique[2].Heure = nil },
		"envoyée sans date":            func(e *Export) { e.Candidatures[1].EnvoyeeLe = nil },
		"contact avant l'envoi":        func(e *Export) { e.Candidatures[1].DernierContactLe = texte("2026-11-01") },
	}
	for nom, abimer := range cas {
		t.Run(nom, func(t *testing.T) {
			// Une copie profonde, par JSON : chaque cas abîme la sienne.
			texte, _ := json.Marshal(bon)
			var e Export
			json.Unmarshal(texte, &e)
			abimer(&e)
			dst, _ := nouvelle(t)
			// Le disque n'est jamais interrogé avec un nom qui pourrait sortir du dossier des pièces.
			surveille := func(f string) bool {
				if !pieces.NomRangeValide(f) {
					t.Errorf("disque interrogé avec %q", f)
				}
				return true
			}
			if _, _, err := dst.Restaurer(e, surveille); err == nil {
				t.Fatal("restauration acceptée")
			}
			// Tout ou rien : rien n'a été écrit.
			if apres, _ := dst.Exporter(); len(apres.Candidatures)+len(apres.Historique)+len(apres.Pieces) != 0 {
				t.Errorf("la base n'est plus vide : %+v", apres)
			}
		})
	}
}

func TestReglagesApparence(t *testing.T) {
	b, chemin := nouvelle(t)
	r, err := b.LireReglages()
	if err != nil || r != (Reglages{Mode: "appareil", Theme: "nuit", Accent: "bleu"}) {
		t.Fatalf("défaut = %+v, %v", r, err)
	}
	voulu := Reglages{Mode: "clair", Theme: "sable", Accent: "prune", TransparenceReduite: true}
	if err := b.EnregistrerReglages(voulu); err != nil {
		t.Fatal(err)
	}
	b.Fermer()
	b = ouvrir(t, chemin)
	defer b.Fermer()
	if r, _ := b.LireReglages(); r != voulu {
		t.Errorf("relu %+v", r)
	}
	// Le mode est vérifié par la base elle-même.
	if err := b.EnregistrerReglages(Reglages{Mode: "rose", Theme: "nuit", Accent: "bleu"}); err == nil ||
		!strings.Contains(err.Error(), "CHECK") {
		t.Errorf("mode inconnu : %v", err)
	}
}
