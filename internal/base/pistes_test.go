// Tests des pistes en base (V1.1) : une piste et sa candidature créées ensemble, jamais deux pour la même
// entreprise ou la même adresse, le compte des brouillons du jour, le modèle de mail, et l'export (version 2)
// qui les garde. Toutes les données sont fictives.
package base

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	c "github.com/PiotrGc/candidatures/internal/candidature"
)

func piste(siren, adresse string) Piste {
	return Piste{Siren: siren, Adresse: adresse, Page: "https://" + adresse[len("recrutement@"):] + "/carrieres"}
}

func TestPistes(t *testing.T) {
	b, _ := nouvelle(t)
	jour10 := jour(t, "2026-12-10")
	a, err := b.AjouterPiste(brouillon("Atelier Nord"), piste("123456789", "recrutement@ateliernord.fr"))
	if err != nil {
		t.Fatal(err)
	}
	k, _ := b.AjouterPiste(brouillon("Kestrel"), piste("223456789", "recrutement@kestrel.fr"))
	b.Creer(brouillon("Saisie à la main")) // sans piste
	// Doublons : même SIREN, ou même adresse. Rien n'est créé, pas même la candidature.
	for _, p := range []Piste{piste("123456789", "recrutement@autre.fr"), piste("323456789", "recrutement@kestrel.fr")} {
		if _, err := b.AjouterPiste(brouillon("Doublon"), p); !errors.Is(err, ErrDoublon) {
			t.Errorf("doublon %+v : %v", p, err)
		}
	}
	if cs, _ := b.Lister(); len(cs) != 3 {
		t.Errorf("%d candidatures après les doublons", len(cs))
	}
	if connu, _ := b.SirenConnu("123456789"); !connu {
		t.Error("SIREN connu non trouvé")
	}
	if p, ok, _ := b.PisteDe(a); !ok || p.Adresse != "recrutement@ateliernord.fr" || !p.BrouillonLe.IsZero() {
		t.Errorf("PisteDe : %+v, %v", p, ok)
	}
	if _, ok, err := b.PisteDe(3); ok || err != nil {
		t.Errorf("PisteDe d'une candidature sans piste : %v, %v", ok, err)
	}
	// Le brouillon d'Atelier Nord est rangé : il sort de la liste, et compte pour le jour.
	if err := b.MarquerBrouillon(a, jour10); err != nil {
		t.Fatal(err)
	}
	ps, _ := b.PistesSansBrouillon(10)
	if len(ps) != 1 || ps[0].CandidatureID != k {
		t.Errorf("sans brouillon : %+v", ps)
	}
	if sans, duJour, _ := b.CompterPistes(jour10); sans != 1 || duJour != 1 {
		t.Errorf("CompterPistes = %d, %d", sans, duJour)
	}
	if _, duJour, _ := b.CompterPistes(jour(t, "2026-12-11")); duJour != 0 {
		t.Errorf("le lendemain : %d", duJour)
	}
	// Une piste envoyée (plus « à envoyer ») ne demande plus de brouillon.
	b.ChangerStatut(k, c.Envoyee, jour10)
	if ps, _ := b.PistesSansBrouillon(10); len(ps) != 0 {
		t.Errorf("piste envoyée encore proposée : %+v", ps)
	}
	if err := b.MarquerBrouillon(99, jour10); !errors.Is(err, ErrIntrouvable) {
		t.Errorf("MarquerBrouillon(99) : %v", err)
	}
	// Supprimer la candidature supprime sa piste : le SIREN redevient libre.
	b.Supprimer(a)
	if connu, _ := b.SirenConnu("123456789"); connu {
		t.Error("piste restée après la suppression")
	}
}

func TestPisteContraintes(t *testing.T) {
	b, _ := nouvelle(t)
	for _, p := range []Piste{
		{Siren: "12345678", Adresse: "recrutement@x.fr", Page: "https://x.fr/"},  // 8 chiffres
		{Siren: "12345678A", Adresse: "recrutement@x.fr", Page: "https://x.fr/"}, // une lettre
		{Siren: "123456789", Adresse: "pas-une-adresse", Page: "https://x.fr/"},
		{Siren: "123456789", Adresse: "recrutement@x.fr", Page: "http://x.fr/"}, // pas en https
	} {
		if _, err := b.AjouterPiste(brouillon("X"), p); err == nil {
			t.Errorf("piste acceptée : %+v", p)
		}
	}
}

func TestModele(t *testing.T) {
	b, _ := nouvelle(t)
	m, err := b.LireModele()
	if err != nil || m != (Modele{Plafond: 20}) {
		t.Fatalf("défaut : %+v, %v", m, err)
	}
	if err := b.EnregistrerTexte("Candidature en alternance", "Bonjour,\nchez {entreprise}.", 25); err != nil {
		t.Fatal(err)
	}
	for _, plafond := range []int{0, 451} {
		if err := b.EnregistrerTexte("o", "c", plafond); err == nil {
			t.Errorf("plafond %d accepté", plafond)
		}
	}
	// V1.3 : jusqu'à 450 par jour.
	if err := b.EnregistrerTexte("o", "c", 450); err != nil {
		t.Errorf("plafond 450 refusé : %v", err)
	}
	if m, _ := b.LireModele(); m.Plafond != 450 {
		t.Errorf("plafond relu : %d", m.Plafond)
	}
	b.EnregistrerTexte("Candidature en alternance", "Bonjour,\nchez {entreprise}.", 25)
	if ancien, err := b.RemplacerCV(range26("A"), "CV.pdf"); ancien != "" || err != nil {
		t.Errorf("premier CV : %q, %v", ancien, err)
	}
	if ancien, _ := b.RemplacerCV(range26("B"), "CV 2.pdf"); ancien != range26("A") {
		t.Errorf("ancien CV : %q", ancien)
	}
	if _, err := b.RemplacerCV("../../etc/passwd", "x"); err == nil {
		t.Error("nom de fichier hors du dossier accepté")
	}
	m, _ = b.LireModele()
	if m != (Modele{"Candidature en alternance", "Bonjour,\nchez {entreprise}.", 25, range26("B"), "CV 2.pdf"}) {
		t.Errorf("relu : %+v", m)
	}
}

func TestExportAvecPistes(t *testing.T) {
	src, _ := nouvelle(t)
	a, _ := src.AjouterPiste(brouillon("Atelier Nord"), piste("123456789", "recrutement@ateliernord.fr"))
	src.AjouterPiste(brouillon("Kestrel"), piste("223456789", "recrutement@kestrel.fr"))
	src.MarquerBrouillon(a, jour(t, "2026-12-10"))
	avant, _ := src.Exporter()
	if avant.Version != VersionExport || len(avant.Pistes) != 2 || *avant.Pistes[0].BrouillonLe != "2026-12-10" || avant.Pistes[1].BrouillonLe != nil {
		t.Fatalf("export : %+v", avant.Pistes)
	}
	texte, _ := json.Marshal(avant)
	var lu Export
	json.Unmarshal(texte, &lu)
	dst, _ := nouvelle(t)
	if _, _, err := dst.Restaurer(lu, partout); err != nil {
		t.Fatal(err)
	}
	apres, _ := dst.Exporter()
	apres.ExporteLe = avant.ExporteLe
	if !reflect.DeepEqual(avant, apres) {
		t.Errorf("après :\n%+v\navant :\n%+v", apres, avant)
	}
	// Une piste abîmée, ou des pistes dans un export de version 1 : refusé.
	for nom, abimer := range map[string]func(*Export){
		"siren faux":   func(e *Export) { e.Pistes[0].Siren = "abc" },
		"jour faux":    func(e *Export) { j := "2026-13-45"; e.Pistes[0].BrouillonLe = &j },
		"orpheline":    func(e *Export) { e.Pistes[0].CandidatureID = 99 },
		"pistes en v1": func(e *Export) { e.Version = 1 },
		"page en http": func(e *Export) { e.Pistes[1].Page = "http://kestrel.fr/" },
	} {
		var e Export
		json.Unmarshal(texte, &e)
		abimer(&e)
		d, _ := nouvelle(t)
		if _, _, err := d.Restaurer(e, partout); err == nil {
			t.Errorf("%s : restauration acceptée", nom)
		}
	}
}

// V1.11 : une adresse ne sert qu'à une candidature, saisie à la main ou trouvée par la recherche.
func TestAdressePrise(t *testing.T) {
	b, _ := nouvelle(t)
	b.AjouterPiste(brouillon("Kestrel"), piste("223456789", "recrutement@kestrel.fr"))
	lumen := brouillon("Lumen")
	lumen.Adresse = "rh@lumen.fr"
	id, err := b.Creer(lumen)
	if err != nil {
		t.Fatal(err)
	}
	for _, adresse := range []string{"rh@lumen.fr", "recrutement@kestrel.fr"} {
		autre := brouillon("Autre")
		autre.Adresse = adresse
		if _, err := b.Creer(autre); !errors.Is(err, ErrAdressePrise) {
			t.Errorf("créer avec %s : %v", adresse, err)
		}
		if _, err := b.Modifier(1, autre); adresse == "rh@lumen.fr" && !errors.Is(err, ErrAdressePrise) {
			t.Errorf("modifier avec %s : %v", adresse, err)
		}
	}
	// La recherche ne propose pas une entreprise déjà saisie, quelle que soit la casse.
	if _, err := b.AjouterPiste(brouillon("Lumen"), Piste{Siren: "323456789", Adresse: "RH@Lumen.fr", Page: "https://lumen.fr/"}); !errors.Is(err, ErrDoublon) {
		t.Errorf("piste d'une entreprise déjà saisie : %v", err)
	}
	// Enregistrer sans rien changer marche : sa propre adresse n'est pas « prise ».
	if cand, err := b.Modifier(id, lumen); err != nil || cand.Adresse != "rh@lumen.fr" {
		t.Errorf("modifier sans changer : %+v, %v", cand, err)
	}
}

// La migration n°9 déplace l'instant d'une annulation : sans lui, le suivi referait ce que Piotr a annulé.
func TestMigrationGardeLesAnnulations(t *testing.T) {
	toutes := migrations
	defer func() { migrations = toutes }()
	migrations = toutes[:8]
	chemin := filepath.Join(t.TempDir(), "candidatures.db")
	b := ouvrir(t, chemin)
	if _, err := b.db.Exec(`INSERT INTO candidatures (id, entreprise, poste, type, statut, cree_le, modifie_le)
		VALUES (1, 'Kestrel', 'x', 'stage', 'a_envoyer', '2026-12-01T10:00:00Z', '2026-12-01T10:00:00Z');
		INSERT INTO pistes (candidature_id, siren, adresse, page, brouillon_le, suivi_apres)
		VALUES (1, '223456789', 'rh@kestrel.fr', 'https://kestrel.fr/', '2026-12-01', '2026-12-04T08:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	b.Fermer()
	migrations = toutes
	b = ouvrir(t, chemin)
	defer b.Fermer()
	if ss, err := b.ASuivre(); err != nil || len(ss) != 1 || ss[0].EnvoisApres.Format(time.DateOnly) != "2026-12-04" || ss[0].Depuis.String() != "2026-12-01" {
		t.Errorf("après la migration : %+v, %v", ss, err)
	}
}
