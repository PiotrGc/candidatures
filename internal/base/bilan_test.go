// Tests de la base pour la V0.3 : l'heure d'un entretien (gardée dans l'historique) et l'historique complet,
// lu en une requête pour le bilan et l'accueil.
package base

import (
	"testing"

	c "github.com/PiotrGc/candidatures/internal/candidature"
)

func TestChangerStatutHeure(t *testing.T) {
	b, chemin := nouvelle(t)
	id, _ := b.Creer(brouillon("Banque Lumen"))
	b.ChangerStatut(id, c.Envoyee, jour(t, "2026-11-20"))
	if _, err := b.ChangerStatutHeure(id, c.Entretien, jour(t, "2026-12-08"), "14:30"); err != nil {
		t.Fatal(err)
	}
	// Une heure n'a de sens que pour un entretien, et doit être bien formée.
	if _, err := b.ChangerStatutHeure(id, c.Refus, jour(t, "2026-12-09"), "10:00"); err == nil {
		t.Error("heure acceptée pour un refus")
	}
	if _, err := b.ChangerStatutHeure(id, c.Entretien, jour(t, "2026-12-09"), "14h30"); err == nil {
		t.Error("heure mal formée acceptée")
	}
	// L'heure survit à la réouverture de la base.
	b.Fermer()
	b = ouvrir(t, chemin)
	t.Cleanup(func() { b.Fermer() })
	hist, _ := b.Historique(id)
	if len(hist) != 3 || hist[2].Heure != "14:30" || hist[2].Le.String() != "2026-12-08" || hist[1].Heure != "" {
		t.Errorf("historique : %+v", hist)
	}
	// La base refuse elle-même une heure mal formée.
	if _, err := b.db.Exec(`UPDATE historique SET heure = '25:99' WHERE candidature_id = ?`, id); err == nil {
		t.Error("heure 25:99 acceptée par la base")
	}
}

func TestHistoriqueComplet(t *testing.T) {
	b, _ := nouvelle(t)
	a, _ := b.Creer(brouillon("Atelier Nord"))
	k, _ := b.Creer(brouillon("Kestrel"))
	b.ChangerStatut(a, c.Envoyee, jour(t, "2026-11-25"))
	b.ChangerStatutHeure(a, c.Entretien, jour(t, "2026-12-08"), "09:30")
	tout, err := b.HistoriqueComplet()
	if err != nil {
		t.Fatal(err)
	}
	// Le même historique que Historique, candidature par candidature, dans l'ordre.
	for _, id := range []int64{a, k} {
		seul, _ := b.Historique(id)
		if len(tout[id]) != len(seul) {
			t.Fatalf("candidature %d : %d passages, attendu %d", id, len(tout[id]), len(seul))
		}
		for i := range seul {
			if tout[id][i] != seul[i] {
				t.Errorf("candidature %d, passage %d : %+v, attendu %+v", id, i, tout[id][i], seul[i])
			}
		}
	}
	if len(tout[a]) != 3 || tout[a][2].Heure != "09:30" {
		t.Errorf("historique de %d : %+v", a, tout[a])
	}
}
