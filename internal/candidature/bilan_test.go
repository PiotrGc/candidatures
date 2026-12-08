// Tests du bilan (V0.3) : la semaine du lundi au dimanche, les réponses et les entretiens, le taux de réponse
// sur 30 jours, les sources ; les entretiens à venir, les dernières réponses ; l'heure d'un entretien.
// Le jeu de test est une semaine fictive (lundi 30/11 → dimanche 06/12/2026), comptée à la main : le bilan
// doit être juste à l'unité (test de passage du plan).
package candidature

import (
	"reflect"
	"testing"
)

// semaineDeTest : 7 candidatures fictives et leur historique.
func semaineDeTest(t *testing.T) ([]Candidature, map[int64][]Passage) {
	j := func(s string) Jour { return jour(t, s) }
	cand := func(id int64, source string, statut Statut, envoi string) Candidature {
		c := Candidature{ID: id, Entreprise: "E", Poste: "P", Type: Stage, Source: source, Statut: statut}
		if envoi != "" {
			c.EnvoyeeLe, c.DernierContact = j(envoi), j(envoi)
		}
		return c
	}
	cs := []Candidature{
		cand(1, "LinkedIn", Envoyee, "2026-11-30"),   // envoyée lundi, pas de réponse
		cand(2, "LinkedIn", Refus, "2026-12-01"),     // envoyée mardi, refus jeudi : 1 réponse
		cand(3, "Indeed", Entretien, "2026-12-02"),   // envoyée mercredi, entretien samedi : 1 réponse, 1 entretien
		cand(4, "", Envoyee, "2026-12-06"),           // envoyée dimanche (dernier jour), source vide
		cand(5, "LinkedIn", Entretien, "2026-11-10"), // envoyée avant, 1er entretien avant, 2e entretien dans la semaine
		cand(6, "Indeed", Refus, "2026-11-20"),       // envoyée avant, refus dans la semaine : 1 réponse
		cand(7, "LinkedIn", AEnvoyer, ""),            // pas envoyée
		cand(8, "Autre site", Envoyee, "2026-11-05"), // envoyée un jour avant la fenêtre de 30 jours du 05/12
	}
	p := func(de, vers Statut, le string) Passage { return Passage{De: de, Vers: vers, Le: j(le)} }
	hist := map[int64][]Passage{
		1: {p("", AEnvoyer, "2026-11-29"), p(AEnvoyer, Envoyee, "2026-11-30")},
		2: {p("", Envoyee, "2026-12-01"), p(Envoyee, Refus, "2026-12-03")},
		3: {p("", Envoyee, "2026-12-02"), {De: Envoyee, Vers: Entretien, Le: j("2026-12-05"), Heure: "14:30"}},
		4: {p("", Envoyee, "2026-12-06")},
		5: {p("", Envoyee, "2026-11-10"), p(Envoyee, Entretien, "2026-11-25"), p(Entretien, Entretien, "2026-12-04")},
		6: {p("", Envoyee, "2026-11-20"), p(Envoyee, Refus, "2026-12-02")},
		7: {p("", AEnvoyer, "2026-12-01")},
		8: {p("", Envoyee, "2026-11-05")},
	}
	return cs, hist
}

func TestFaireBilan(t *testing.T) {
	cs, hist := semaineDeTest(t)
	b := FaireBilan(cs, hist, jour(t, "2026-12-05")) // un samedi
	if b.Lundi.String() != "2026-11-30" || b.Dimanche.String() != "2026-12-06" {
		t.Fatalf("semaine %s → %s", b.Lundi, b.Dimanche)
	}
	// Envoyées : 1, 2, 3, 4 (dimanche compris). Réponses : 2 (refus jeudi), 3 (entretien samedi), 6 (refus
	// mercredi) ; pas 5, dont la première réponse date d'avant. Entretiens : 3 et le 2e tour de 5.
	if b.Envoyees != 4 || b.Reponses != 3 || b.Entretiens != 2 {
		t.Errorf("envoyées %d, réponses %d, entretiens %d ; attendu 4, 3, 2", b.Envoyees, b.Reponses, b.Entretiens)
	}
	// 30 jours, du 06/11 au 05/12 : envoyées 1, 2, 3, 5, 6 (4 est envoyée le 06/12, après) ; avec une réponse
	// au 05/12 : 2, 3, 5, 6 → 4 sur 5.
	if b.Envoyees30 != 5 || b.Reponses30 != 4 || b.Taux30() != "80 %" {
		t.Errorf("30 jours : %d sur %d (%s), attendu 4 sur 5 (80 %%)", b.Reponses30, b.Envoyees30, b.Taux30())
	}
	// À égalité d'envois, par ordre alphabétique : « Autre site » avant « Non précisée ».
	attendu := []LigneSource{{"LinkedIn", 3, 2}, {"Indeed", 2, 2}, {"Autre site", 1, 0}, {"Non précisée", 1, 0}}
	if !reflect.DeepEqual(b.Sources, attendu) {
		t.Errorf("sources %+v\nattendu %+v", b.Sources, attendu)
	}
	if got := (LigneSource{"X", 3, 2}).Taux(); got != "67 %" {
		t.Errorf("taux 2 sur 3 : %q, attendu « 67 %% »", got)
	}
	// Au mercredi 02/12 : 30 jours du 03/11 au 02/12, la n°8 (05/11) entre dans la fenêtre ; les réponses
	// d'après le 02/12 (n°2 le 03/12, n°3 le 05/12) ne comptent pas encore. Envoyées : 1, 2, 3, 5, 6, 8 ;
	// avec une réponse au 02/12 : 5 (25/11) et 6 (02/12) → 2 sur 6.
	if b2 := FaireBilan(cs, hist, jour(t, "2026-12-02")); b2.Envoyees30 != 6 || b2.Reponses30 != 2 {
		t.Errorf("30 jours au 02/12 : %d sur %d, attendu 2 sur 6", b2.Reponses30, b2.Envoyees30)
	}
	// Au 02/12, l'entretien de la n°3 (le 05/12) n'a pas encore eu lieu : Indeed n'a qu'une réponse (la n°6).
	if b2 := FaireBilan(cs, hist, jour(t, "2026-12-02")); b2.Sources[1] != (LigneSource{"Indeed", 2, 1}) {
		t.Errorf("sources au 02/12 : %+v", b2.Sources)
	}
	// Une semaine sans rien : pas de division par zéro.
	vide := FaireBilan(nil, nil, jour(t, "2026-12-05"))
	if vide.Taux30() != "—" || vide.Envoyees != 0 || len(vide.Sources) != 0 {
		t.Errorf("bilan vide : %+v", vide)
	}
}

func TestEntretiensAVenir(t *testing.T) {
	cs, hist := semaineDeTest(t)
	// Le 04/12 : l'entretien de 5 a lieu ce jour-là (compte encore), celui de 3 le 05/12 à 14 h 30.
	got := EntretiensAVenir(cs, hist, jour(t, "2026-12-04"))
	if len(got) != 2 || got[0].ID != 5 || got[1].ID != 3 || got[1].Heure != "14:30" || got[1].Le.String() != "2026-12-05" {
		t.Errorf("entretiens à venir le 04/12 : %+v", got)
	}
	// Le 06/12, les deux sont passés.
	if got := EntretiensAVenir(cs, hist, jour(t, "2026-12-06")); len(got) != 0 {
		t.Errorf("entretiens à venir le 06/12 : %+v", got)
	}
}

func TestDernieresReponses(t *testing.T) {
	cs, hist := semaineDeTest(t)
	// Les refus et acceptations des 14 derniers jours, la plus récente d'abord : 2 (03/12), puis 6 (02/12).
	got := DernieresReponses(cs, hist, jour(t, "2026-12-05"))
	if len(got) != 2 || got[0].ID != 2 || got[1].ID != 6 || got[0].Statut != Refus {
		t.Errorf("dernières réponses : %+v", got)
	}
	if got := DernieresReponses(cs, hist, jour(t, "2026-12-20")); len(got) != 0 {
		t.Errorf("15 jours après : %+v, attendu rien", got)
	}
}

func TestLireHeure(t *testing.T) {
	for entree, attendu := range map[string]string{"": "", "14:30": "14:30", "09:05": "09:05", "00:00": "00:00", "23:59": "23:59"} {
		if got, err := LireHeure(entree); err != nil || got != attendu {
			t.Errorf("LireHeure(%q) = %q, %v", entree, got, err)
		}
	}
	for _, faux := range []string{"24:00", "9:30", "14h30", "14:60", " 14:30", "14:30:00"} {
		if _, err := LireHeure(faux); err == nil {
			t.Errorf("LireHeure(%q) accepté", faux)
		}
	}
}

func TestRangSemaine(t *testing.T) {
	for s, rang := range map[string]int{"2026-11-30": 0, "2026-12-05": 5, "2026-12-06": 6} {
		if got := jour(t, s).RangSemaine(); got != rang {
			t.Errorf("%s : rang %d, attendu %d", s, got, rang)
		}
	}
}
