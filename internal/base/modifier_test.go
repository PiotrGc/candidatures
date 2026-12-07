// Tests de la base pour la V0.1 : modifier une candidature, annuler le dernier changement de statut, et
// créer une candidature déjà envoyée. Dans chaque cas, l'historique doit rester d'accord avec la candidature.
package base

import (
	"errors"
	"testing"

	c "github.com/PiotrGc/candidatures/internal/candidature"
)

func TestModifier(t *testing.T) {
	b, _ := nouvelle(t)
	id, _ := b.Creer(brouillon("Atelier Nord"))
	if _, err := b.ChangerStatut(id, c.Envoyee, jour(t, "2026-11-25")); err != nil {
		t.Fatal(err)
	}
	saisie := brouillon("Atelier Sud")
	saisie.Notes, saisie.Lieu = "Rappeler lundi", "Lyon"
	saisie.Statut = c.Accepte // ignoré : le statut ne change que par un passage
	cand, err := b.Modifier(id, saisie)
	if err != nil {
		t.Fatal(err)
	}
	relue, _ := b.Obtenir(id)
	if relue != cand || relue.Entreprise != "Atelier Sud" || relue.Notes != "Rappeler lundi" || relue.Lieu != "Lyon" {
		t.Errorf("relue %+v, rendue %+v", relue, cand)
	}
	if relue.Statut != c.Envoyee || relue.EnvoyeeLe.String() != "2026-11-25" {
		t.Errorf("le statut ou les dates ont bougé : %+v", relue)
	}
	if hist, _ := b.Historique(id); len(hist) != 2 {
		t.Errorf("Modifier a touché l'historique : %+v", hist)
	}

	// Une saisie invalide : refusée, rien n'est écrit.
	saisie.Lien = "javascript:alert(1)"
	if _, err := b.Modifier(id, saisie); err == nil {
		t.Error("lien javascript: accepté par Modifier")
	}
	if relue2, _ := b.Obtenir(id); relue2 != relue {
		t.Errorf("écrit malgré le refus : %+v", relue2)
	}
	if _, err := b.Modifier(9999, brouillon("X")); !errors.Is(err, ErrIntrouvable) {
		t.Errorf("candidature absente : %v", err)
	}
}

func TestAnnulerDernierPassage(t *testing.T) {
	b, _ := nouvelle(t)
	id, _ := b.Creer(brouillon("Atelier Nord"))
	if _, err := b.AnnulerDernierPassage(id); !errors.Is(err, c.ErrRienAAnnuler) {
		t.Errorf("annuler la création : %v, attendu ErrRienAAnnuler", err)
	}
	b.ChangerStatut(id, c.Envoyee, jour(t, "2026-11-25"))
	b.ChangerStatut(id, c.Relancee, jour(t, "2026-12-05"))
	cand, err := b.AnnulerDernierPassage(id)
	if err != nil {
		t.Fatal(err)
	}
	relue, _ := b.Obtenir(id)
	hist, _ := b.Historique(id)
	if relue != cand || relue.Statut != c.Envoyee || relue.DernierContact.String() != "2026-11-25" {
		t.Errorf("après annulation : %+v", relue)
	}
	if len(hist) != 2 || hist[1].Vers != c.Envoyee {
		t.Errorf("la ligne de la relance doit partir : %+v", hist)
	}
	// On peut tout défaire jusqu'à la création, pas plus loin.
	if _, err := b.AnnulerDernierPassage(id); err != nil {
		t.Fatal(err)
	}
	relue, _ = b.Obtenir(id)
	if relue.Statut != c.AEnvoyer || !relue.EnvoyeeLe.IsZero() {
		t.Errorf("après la seconde annulation : %+v", relue)
	}
	if _, err := b.AnnulerDernierPassage(9999); !errors.Is(err, ErrIntrouvable) {
		t.Errorf("candidature absente : %v", err)
	}
}

// Une candidature créée « déjà envoyée » (le 20/11, enregistrée le 05/12) : sa ligne de création porte le
// jour de l'envoi, pas celui de la saisie. Sinon, annuler sa première relance remettrait un faux contact.
func TestCreerDejaEnvoyee(t *testing.T) {
	b, _ := nouvelle(t)
	cand := brouillon("Kestrel")
	cand.Statut, cand.EnvoyeeLe, cand.DernierContact = c.Envoyee, jour(t, "2026-11-20"), jour(t, "2026-11-20")
	id, err := b.Creer(cand)
	if err != nil {
		t.Fatal(err)
	}
	hist, _ := b.Historique(id)
	if len(hist) != 1 || hist[0].Vers != c.Envoyee || hist[0].Le.String() != "2026-11-20" {
		t.Errorf("ligne de création : %+v, attendu envoyée le 2026-11-20", hist)
	}
	b.ChangerStatut(id, c.Relancee, jour(t, "2026-12-01"))
	if relue, err := b.AnnulerDernierPassage(id); err != nil || relue.DernierContact.String() != "2026-11-20" {
		t.Errorf("annuler la relance : %+v (%v)", relue, err)
	}
}
