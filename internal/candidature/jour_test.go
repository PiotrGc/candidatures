// Tests de Jour : une date du calendrier (sans heure), lue à l'heure de Paris, et ses calculs
// (ajouter des jours, trouver le lundi de la semaine), y compris autour des changements d'heure.
package candidature

import (
	"testing"
	"time"
)

func jour(t *testing.T, s string) Jour {
	t.Helper()
	j, err := LireJour(s)
	if err != nil {
		t.Fatalf("LireJour(%q) : %v", s, err)
	}
	return j
}

func TestLireJour(t *testing.T) {
	if j := jour(t, "2026-12-05"); j.String() != "2026-12-05" {
		t.Errorf("String() = %q", j.String())
	}
	for _, s := range []string{"", "2026-02-30", "2026-13-01", "05/12/2026", "2026-12-5", " 2026-12-05", "2026-12-05T10:00:00Z", "0000-01-01"} {
		if _, err := LireJour(s); err == nil {
			t.Errorf("LireJour(%q) accepté, attendu une erreur", s)
		}
	}
	if !(Jour{}).IsZero() || jour(t, "2026-12-05").IsZero() {
		t.Error("IsZero : seul le Jour vide est zéro")
	}
}

// JourDe donne le jour qu'il est À PARIS, pas en UTC : à 0 h 30 à Paris, il est encore la veille en UTC.
// Les quatre cas encadrent les deux changements d'heure (25/10/2026 et 28/03/2027).
func TestJourDeParis(t *testing.T) {
	cas := []struct{ utc, attendu string }{
		{"2026-10-24T22:30:00Z", "2026-10-25"}, // 0 h 30 heure d'été (UTC+2), le jour du passage à l'hiver
		{"2026-10-25T22:30:00Z", "2026-10-25"}, // 23 h 30 heure d'hiver (UTC+1) : toujours le 25
		{"2027-03-27T23:30:00Z", "2027-03-28"}, // 0 h 30 heure d'hiver, le jour du passage à l'été
		{"2027-03-28T22:30:00Z", "2027-03-29"}, // 0 h 30 heure d'été
		{"2026-12-05T23:59:59Z", "2026-12-06"},
	}
	for _, c := range cas {
		ts, err := time.Parse(time.RFC3339, c.utc)
		if err != nil {
			t.Fatal(err)
		}
		if got := JourDe(ts).String(); got != c.attendu {
			t.Errorf("JourDe(%s) = %s, attendu %s", c.utc, got, c.attendu)
		}
	}
}

func TestPlusEtComparaison(t *testing.T) {
	cas := []struct {
		depart string
		n      int
		arrive string
	}{
		{"2026-10-20", 10, "2026-10-30"}, // traverse le passage à l'heure d'hiver
		{"2027-03-25", 10, "2027-04-04"}, // traverse le passage à l'heure d'été
		{"2026-12-28", 10, "2027-01-07"}, // change d'année
		{"2028-02-25", 5, "2028-03-01"},  // 2028 est bissextile
		{"2026-12-05", 0, "2026-12-05"},
		{"2026-12-05", -5, "2026-11-30"},
	}
	for _, c := range cas {
		if got := jour(t, c.depart).Plus(c.n).String(); got != c.arrive {
			t.Errorf("%s + %d jours = %s, attendu %s", c.depart, c.n, got, c.arrive)
		}
	}
	a, b := jour(t, "2026-12-05"), jour(t, "2026-12-06")
	if !a.Avant(b) || b.Avant(a) || a.Avant(a) {
		t.Error("Avant : strictement avant")
	}
	if a.Compare(b) >= 0 || b.Compare(a) <= 0 || a.Compare(a) != 0 {
		t.Error("Compare : -1, 0, +1")
	}
}

// Lundi rend le lundi de la semaine (lundi → dimanche, comme en France et dans la norme ISO 8601).
func TestLundi(t *testing.T) {
	cas := map[string]string{
		"2026-12-05": "2026-11-30", // samedi
		"2026-12-06": "2026-11-30", // dimanche : encore la même semaine
		"2026-12-07": "2026-12-07", // lundi : lui-même
		"2026-11-30": "2026-11-30",
		"2027-01-01": "2026-12-28", // vendredi d'une semaine à cheval sur deux années
		"2026-10-25": "2026-10-19", // dimanche du passage à l'heure d'hiver
	}
	for j, l := range cas {
		if got := jour(t, j).Lundi().String(); got != l {
			t.Errorf("Lundi(%s) = %s, attendu %s", j, got, l)
		}
	}
}
