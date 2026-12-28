// Tests de la modification (V0.1) : Modifiee ne touche qu'aux champs qu'on écrit à la main, et Annuler
// défait le dernier changement de statut en recalculant les dates depuis l'historique.
package candidature

import (
	"errors"
	"testing"
)

// historiqueDe rejoue des passages depuis une candidature à envoyer, et rend la candidature obtenue avec
// son historique complet (la ligne de création d'abord), comme internal/base l'écrirait.
func historiqueDe(t *testing.T, etapes ...Passage) (Candidature, []Passage) {
	t.Helper()
	c := Candidature{Entreprise: "Atelier Nord", Poste: "Développeur web", Type: Stage, Statut: AEnvoyer}
	h := []Passage{{Vers: AEnvoyer, Le: jour(t, "2026-11-30")}}
	for _, e := range etapes {
		var err error
		if c, err = c.Passer(e.Vers, e.Le); err != nil {
			t.Fatal(err)
		}
		h = append(h, Passage{De: h[len(h)-1].Vers, Vers: e.Vers, Le: e.Le})
	}
	return c, h
}

func TestAnnuler(t *testing.T) {
	j := func(s string) Jour { return jour(t, s) }
	cas := []struct {
		nom                  string
		etapes               []Passage
		statut               Statut
		envoyeeLe, contactLe string
	}{
		{"l'envoi : plus aucune date", []Passage{{Vers: Envoyee, Le: j("2026-12-01")}}, AEnvoyer, "", ""},
		{"une relance : le contact revient à l'envoi",
			[]Passage{{Vers: Envoyee, Le: j("2026-12-01")}, {Vers: Relancee, Le: j("2026-12-11")}},
			Envoyee, "2026-12-01", "2026-12-01"},
		{"une deuxième relance : le contact revient à la première",
			[]Passage{{Vers: Envoyee, Le: j("2026-12-01")}, {Vers: Relancee, Le: j("2026-12-11")}, {Vers: Relancee, Le: j("2026-12-21")}},
			Relancee, "2026-12-01", "2026-12-11"},
		{"un entretien : les dates ne bougent pas",
			[]Passage{{Vers: Envoyee, Le: j("2026-12-01")}, {Vers: Relancee, Le: j("2026-12-11")}, {Vers: Entretien, Le: j("2026-12-15")}},
			Relancee, "2026-12-01", "2026-12-11"},
		{"un refus après un entretien",
			[]Passage{{Vers: Envoyee, Le: j("2026-12-01")}, {Vers: Entretien, Le: j("2026-12-05")}, {Vers: Refus, Le: j("2026-12-09")}},
			Entretien, "2026-12-01", "2026-12-01"},
	}
	for _, tc := range cas {
		t.Run(tc.nom, func(t *testing.T) {
			c, h := historiqueDe(t, tc.etapes...)
			avant := c
			got, err := c.Annuler(h)
			if err != nil {
				t.Fatal(err)
			}
			if got.Statut != tc.statut || got.EnvoyeeLe.String() != tc.envoyeeLe || got.DernierContact.String() != tc.contactLe {
				t.Errorf("Annuler = %s, envoyée %q, contact %q ; attendu %s, %q, %q",
					got.Statut, got.EnvoyeeLe, got.DernierContact, tc.statut, tc.envoyeeLe, tc.contactLe)
			}
			if err := got.Valider(); err != nil {
				t.Errorf("le résultat ne passe pas Valider : %v", err)
			}
			if c != avant {
				t.Error("Annuler a modifié l'original au lieu de rendre une copie")
			}
			// Défaire puis refaire le même passage redonne exactement la même candidature.
			dernier := h[len(h)-1]
			if refait, err := got.Passer(dernier.Vers, dernier.Le); err != nil || refait != c {
				t.Errorf("refaire le passage : %+v (%v), attendu %+v", refait, err, c)
			}
		})
	}
}

// Une candidature créée « déjà envoyée » : sa ligne de création porte le jour de l'envoi (internal/base),
// et c'est lui que retrouve l'annulation d'une relance.
func TestAnnulerApresCreationEnvoyee(t *testing.T) {
	envoi, relance := jour(t, "2026-11-20"), jour(t, "2026-12-01")
	c := Candidature{Entreprise: "Kestrel", Poste: "Go", Type: Alternance, Statut: Envoyee, EnvoyeeLe: envoi, DernierContact: envoi}
	c, err := c.Passer(Relancee, relance)
	if err != nil {
		t.Fatal(err)
	}
	h := []Passage{{Vers: Envoyee, Le: envoi}, {De: Envoyee, Vers: Relancee, Le: relance}}
	got, err := c.Annuler(h)
	if err != nil || got.Statut != Envoyee || got.DernierContact != envoi {
		t.Errorf("Annuler = %+v (%v), attendu envoyée, contact %s", got, err, envoi)
	}
}

func TestAnnulerRefuse(t *testing.T) {
	c, h := historiqueDe(t)
	if _, err := c.Annuler(h); !errors.Is(err, ErrRienAAnnuler) {
		t.Errorf("annuler la création : %v, attendu ErrRienAAnnuler", err)
	}
	if _, err := c.Annuler(nil); !errors.Is(err, ErrRienAAnnuler) {
		t.Errorf("annuler sans historique : %v, attendu ErrRienAAnnuler", err)
	}
	// Un historique qui ne finit pas sur le statut actuel : on ne devine pas, on refuse.
	c, h = historiqueDe(t, Passage{Vers: Envoyee, Le: jour(t, "2026-12-01")})
	c.Statut = Relancee
	if _, err := c.Annuler(h); !errors.Is(err, ErrHistoriqueIncoherent) {
		t.Errorf("historique incohérent : %v, attendu ErrHistoriqueIncoherent", err)
	}
}

func TestModifiee(t *testing.T) {
	c, _ := historiqueDe(t, Passage{Vers: Envoyee, Le: jour(t, "2026-12-01")})
	c.ID = 7
	saisie := Candidature{
		ID: 99, Entreprise: "Atelier Sud", Poste: "Dév Go", Type: Alternance, Lien: "https://exemple.fr/o/1",
		Lieu: "Paris", Source: "LinkedIn", Notes: "Relancer Marc", Adresse: "rh@sud.fr",
		// Ce qu'un formulaire trafiqué pourrait envoyer : Modifiee doit l'ignorer.
		Statut: Accepte, EnvoyeeLe: jour(t, "2020-01-01"), DernierContact: jour(t, "2020-01-02"),
	}
	got := c.Modifiee(saisie)
	attendu := c
	attendu.Entreprise, attendu.Poste, attendu.Type, attendu.Lien = "Atelier Sud", "Dév Go", Alternance, "https://exemple.fr/o/1"
	attendu.Lieu, attendu.Source, attendu.Notes, attendu.Adresse = "Paris", "LinkedIn", "Relancer Marc", "rh@sud.fr"
	if got != attendu {
		t.Errorf("Modifiee = %+v\nattendu   %+v", got, attendu)
	}
}

func TestJourDate(t *testing.T) {
	a, m, j := jour(t, "2026-03-29").Date()
	if a != 2026 || m != 3 || j != 29 {
		t.Errorf("Date() = %d %d %d", a, m, j)
	}
}
