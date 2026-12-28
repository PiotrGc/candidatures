// Tests des règles d'une candidature : les statuts et les passages permis, la validation des champs,
// la date de relance (J+10), « à relancer aujourd'hui » et le compteur de la semaine.
package candidature

import (
	"errors"
	"strings"
	"testing"
)

// envoyee rend une candidature valide, envoyée le jour donné.
func envoyee(t *testing.T, le string) Candidature {
	t.Helper()
	c := Candidature{Entreprise: "Atelier Nord", Poste: "Développeur web", Type: Stage, Statut: AEnvoyer}
	c, err := c.Passer(Envoyee, jour(t, le))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// Le tableau complet des passages : chaque paire (de, vers) est soit permise, soit interdite.
func TestPassagesPermis(t *testing.T) {
	permis := map[[2]Statut]bool{
		{AEnvoyer, Envoyee}: true,
		{Envoyee, Relancee}: true, {Envoyee, Entretien}: true, {Envoyee, Refus}: true, {Envoyee, Accepte}: true,
		{Relancee, Relancee}: true, {Relancee, Entretien}: true, {Relancee, Refus}: true, {Relancee, Accepte}: true,
		{Entretien, Entretien}: true, {Entretien, Refus}: true, {Entretien, Accepte}: true,
	}
	for _, de := range Statuts() {
		for _, vers := range Statuts() {
			if got := PeutPasser(de, vers); got != permis[[2]Statut{de, vers}] {
				t.Errorf("PeutPasser(%s, %s) = %v", de, vers, got)
			}
		}
	}
	if len(Statuts()) != 6 {
		t.Errorf("%d statuts, attendu 6", len(Statuts()))
	}
	if PeutPasser("inconnu", Envoyee) || PeutPasser(AEnvoyer, "inconnu") {
		t.Error("un statut inconnu ne passe nulle part")
	}
}

func TestLireStatutEtType(t *testing.T) {
	for _, s := range Statuts() {
		if got, err := LireStatut(string(s)); err != nil || got != s {
			t.Errorf("LireStatut(%q) = %q, %v", s, got, err)
		}
		if s.Libelle() == "" || s.Libelle() == string(s) {
			t.Errorf("%s : pas de libellé en français", s)
		}
	}
	for _, s := range []string{"", "ENVOYEE", "envoyée", "accepté"} {
		if _, err := LireStatut(s); err == nil {
			t.Errorf("LireStatut(%q) accepté", s)
		}
	}
	for _, ty := range Types() {
		if got, err := LireType(string(ty)); err != nil || got != ty {
			t.Errorf("LireType(%q) = %q, %v", ty, got, err)
		}
	}
	if _, err := LireType("cdi"); err == nil {
		t.Error("LireType(cdi) accepté")
	}
	if !Refus.Termine() || !Accepte.Termine() || Entretien.Termine() || Envoyee.Termine() {
		t.Error("Termine : seulement refus et accepté")
	}
}

func TestPasser(t *testing.T) {
	c := envoyee(t, "2026-11-25")
	if c.Statut != Envoyee || c.EnvoyeeLe.String() != "2026-11-25" || c.DernierContact.String() != "2026-11-25" {
		t.Fatalf("après l'envoi : %+v", c)
	}
	// Une relance avance le dernier contact, pas la date d'envoi.
	r, err := c.Passer(Relancee, jour(t, "2026-12-05"))
	if err != nil || r.EnvoyeeLe.String() != "2026-11-25" || r.DernierContact.String() != "2026-12-05" {
		t.Fatalf("relance : %+v, %v", r, err)
	}
	// Passer rend une copie : l'original ne change pas.
	if c.Statut != Envoyee {
		t.Error("Passer a modifié l'original")
	}
	// Un passage interdit est refusé avec ErrPassageInterdit, et rien ne change.
	refus, _ := r.Passer(Refus, jour(t, "2026-12-06"))
	if _, err := refus.Passer(Relancee, jour(t, "2026-12-07")); !errors.Is(err, ErrPassageInterdit) {
		t.Errorf("refus → relancée : %v, attendu ErrPassageInterdit", err)
	}
	// Pas de jour, ou un jour avant le dernier contact : refusé.
	if _, err := c.Passer(Relancee, Jour{}); err == nil {
		t.Error("passage sans jour accepté")
	}
	if _, err := c.Passer(Relancee, jour(t, "2026-11-24")); err == nil {
		t.Error("relance AVANT l'envoi acceptée")
	}
	if _, err := r.Passer(Entretien, jour(t, "2026-12-04")); err == nil {
		t.Error("entretien avant la dernière relance accepté")
	}
	if _, err := r.Passer(Entretien, jour(t, "2026-12-05")); err != nil {
		t.Errorf("entretien le jour de la relance : %v", err)
	}
}

func TestValider(t *testing.T) {
	ok := Candidature{Entreprise: "L'Atelier", Poste: "Dev", Type: Alternance, Statut: AEnvoyer, Lien: "https://exemple.fr/offre?id=1"}
	if err := ok.Valider(); err != nil {
		t.Fatalf("candidature valide refusée : %v", err)
	}
	if err := envoyee(t, "2026-11-25").Valider(); err != nil {
		t.Fatalf("candidature envoyée refusée : %v", err)
	}
	cas := map[string]func(*Candidature){
		"entreprise vide":        func(c *Candidature) { c.Entreprise = "   " },
		"poste vide":             func(c *Candidature) { c.Poste = "" },
		"entreprise trop longue": func(c *Candidature) { c.Entreprise = strings.Repeat("a", 201) },
		"type inconnu":           func(c *Candidature) { c.Type = "cdi" },
		"statut inconnu":         func(c *Candidature) { c.Statut = "perdu" },
		"lien sans http":         func(c *Candidature) { c.Lien = "javascript:alert(1)" },
		"lien ftp":               func(c *Candidature) { c.Lien = "ftp://exemple.fr" },
		"lien sans hôte":         func(c *Candidature) { c.Lien = "https://" },
		"lien trop long":         func(c *Candidature) { c.Lien = "https://exemple.fr/" + strings.Repeat("a", 2000) },
		"deux adresses":          func(c *Candidature) { c.Adresse = "rh@lumen.fr, x@lumen.fr" },
		"adresse sans domaine":   func(c *Candidature) { c.Adresse = "rh@lumen" },
		"adresse accentuée":      func(c *Candidature) { c.Adresse = "hélène@lumen.fr" },
		"adresse en majuscules":  func(c *Candidature) { c.Adresse = "RH@lumen.fr" },
		"adresse trop longue":    func(c *Candidature) { c.Adresse = strings.Repeat("a", 250) + "@lumen.fr" },
		"notes trop longues":     func(c *Candidature) { c.Notes = strings.Repeat("a", 10_001) },
		"à envoyer mais datée":   func(c *Candidature) { c.EnvoyeeLe = Jour{a: 2026, m: 11, j: 25} },
		"envoyée sans date":      func(c *Candidature) { c.Statut = Envoyee },
		"contact avant l'envoi": func(c *Candidature) {
			c.Statut, c.EnvoyeeLe, c.DernierContact = Relancee, Jour{a: 2026, m: 11, j: 25}, Jour{a: 2026, m: 11, j: 24}
		},
		"caractère de contrôle":   func(c *Candidature) { c.Entreprise = "Atelier\x00Nord" },
		"retour à la ligne (nom)": func(c *Candidature) { c.Poste = "Dev\nweb" },
	}
	for nom, casser := range cas {
		c := ok
		casser(&c)
		if err := c.Valider(); err == nil {
			t.Errorf("%s : accepté", nom)
		}
	}
	for _, bonne := range []string{"rh@lumen.fr", "jean-luc.o'brien+stage@jobs.lumen-studio.co.uk"} {
		n := ok
		n.Adresse = bonne
		if err := n.Valider(); err != nil {
			t.Errorf("adresse %q refusée : %v", bonne, err)
		}
	}
	// Les notes peuvent avoir des retours à la ligne et des tabulations, mais pas d'autre caractère de contrôle.
	for _, mauvais := range []string{"a\x00b", "a\x1bb", "a\x7fb"} {
		n := ok
		n.Notes = mauvais
		if err := n.Valider(); err == nil {
			t.Errorf("notes %q acceptées", mauvais)
		}
	}
	// Les notes, elles, peuvent avoir des retours à la ligne.
	n := ok
	n.Notes = "ligne 1\nligne 2"
	if err := n.Valider(); err != nil {
		t.Errorf("notes sur deux lignes refusées : %v", err)
	}
}

func TestRelance(t *testing.T) {
	c := envoyee(t, "2026-11-25")
	if le, ok := c.RelanceLe(DelaiRelance); !ok || le.String() != "2026-12-05" {
		t.Fatalf("RelanceLe = %s, %v ; attendu 2026-12-05", le, ok)
	}
	if le, _ := c.RelanceLe(7); le.String() != "2026-12-02" {
		t.Errorf("délai réglable : %s", le)
	}
	// À relancer à partir du jour J+10 inclus, pas la veille.
	if c.ARelancer(jour(t, "2026-12-04"), DelaiRelance) {
		t.Error("à relancer à J+9")
	}
	if !c.ARelancer(jour(t, "2026-12-05"), DelaiRelance) || !c.ARelancer(jour(t, "2026-12-20"), DelaiRelance) {
		t.Error("pas à relancer à J+10 ou après")
	}
	// Après une relance, le délai repart de la relance.
	r, _ := c.Passer(Relancee, jour(t, "2026-12-05"))
	if r.ARelancer(jour(t, "2026-12-06"), DelaiRelance) {
		t.Error("à relancer le lendemain d'une relance")
	}
	if le, _ := r.RelanceLe(DelaiRelance); le.String() != "2026-12-15" {
		t.Errorf("seconde relance le %s, attendu 2026-12-15", le)
	}
	// Une réponse (entretien, refus, accepté) ou rien d'envoyé : plus de relance.
	for _, vers := range []Statut{Entretien, Refus, Accepte} {
		fin, err := c.Passer(vers, jour(t, "2026-11-30"))
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := fin.RelanceLe(DelaiRelance); ok || fin.ARelancer(jour(t, "2027-01-01"), DelaiRelance) {
			t.Errorf("%s : encore une relance", vers)
		}
	}
	brouillon := Candidature{Entreprise: "A", Poste: "B", Type: Stage, Statut: AEnvoyer}
	if brouillon.ARelancer(jour(t, "2027-01-01"), DelaiRelance) {
		t.Error("une candidature pas envoyée est à relancer")
	}
}

func TestEnvoyeesDansLaSemaine(t *testing.T) {
	var cs []Candidature
	for _, le := range []string{
		"2026-11-29", // dimanche de la semaine d'avant : ne compte pas
		"2026-11-30", // lundi : compte
		"2026-12-02",
		"2026-12-06", // dimanche : compte
		"2026-12-07", // lundi suivant : ne compte pas
	} {
		cs = append(cs, envoyee(t, le))
	}
	// Une candidature pas encore envoyée ne compte pas, même créée cette semaine.
	cs = append(cs, Candidature{Entreprise: "A", Poste: "B", Type: Stage, Statut: AEnvoyer})
	// Une candidature envoyée cette semaine puis refusée compte toujours : elle a été envoyée.
	refus, _ := envoyee(t, "2026-12-01").Passer(Refus, jour(t, "2026-12-03"))
	cs = append(cs, refus)
	if n := EnvoyeesDansLaSemaine(cs, jour(t, "2026-12-05")); n != 4 {
		t.Errorf("semaine du 30/11 : %d envoyées, attendu 4", n)
	}
	if n := EnvoyeesDansLaSemaine(nil, jour(t, "2026-12-05")); n != 0 {
		t.Errorf("aucune candidature : %d", n)
	}
	if ObjectifSemaine != 5 {
		t.Errorf("objectif : %d, attendu 5", ObjectifSemaine)
	}
}
