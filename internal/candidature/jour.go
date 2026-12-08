// Package candidature contient les règles de l'app, sans base de données ni HTTP : des fonctions pures,
// faciles à tester. Ce fichier : Jour, une date du calendrier sans heure (« le 25 novembre »).
// Utilisé par : candidature.go (dates d'envoi et de relance), internal/base (stockage en texte AAAA-MM-JJ).
//
// Pourquoi pas time.Time ? Une candidature est envoyée UN JOUR, pas à une heure précise. Avec un instant,
// « envoi + 10 jours » tomberait une heure trop tôt ou trop tard en traversant un changement d'heure, et
// « aujourd'hui » dépendrait du fuseau du serveur (UTC dans le conteneur). Ici, un jour reste un jour,
// et « aujourd'hui » se lit toujours à l'heure de Paris.
package candidature

import (
	"errors"
	"fmt"
	"time"
	_ "time/tzdata" // la base des fuseaux, embarquée : l'image « scratch » n'a pas de /usr/share/zoneinfo
)

// Paris : le fuseau où vit Piotr. Toutes les questions « quel jour sommes-nous ? » passent par lui.
var Paris = mustLoadLocation("Europe/Paris")

func mustLoadLocation(nom string) *time.Location {
	loc, err := time.LoadLocation(nom)
	if err != nil {
		panic(err) // impossible : la base des fuseaux est embarquée dans le binaire (time/tzdata)
	}
	return loc
}

// Jour est une date du calendrier. La valeur zéro (Jour{}) veut dire « pas de date ».
type Jour struct {
	a int        // année
	m time.Month // mois
	j int        // jour du mois
}

// formatJour : le format d'échange et de stockage, celui de la norme ISO 8601 (2026-12-05).
const formatJour = "2006-01-02"

// LireJour lit « AAAA-MM-JJ ». Tout le reste est refusé : un 30 février, un jour sur un chiffre, des espaces…
func LireJour(s string) (Jour, error) {
	t, err := time.Parse(formatJour, s)
	if err != nil || t.Format(formatJour) != s || t.Year() < 1 {
		return Jour{}, fmt.Errorf("date invalide %q (attendu AAAA-MM-JJ)", s)
	}
	return Jour{t.Year(), t.Month(), t.Day()}, nil
}

// JourDe rend le jour qu'il est à Paris à l'instant t (quel que soit le fuseau de t).
func JourDe(t time.Time) Jour {
	a, m, j := t.In(Paris).Date()
	return Jour{a, m, j}
}

// Date rend l'année, le mois et le jour du mois : pour les écrans, qui affichent « 25/11/2026 ».
func (d Jour) Date() (annee int, mois time.Month, jour int) { return d.a, d.m, d.j }

// IsZero dit si le Jour est vide (« pas de date »).
func (d Jour) IsZero() bool { return d.a == 0 }

func (d Jour) String() string {
	if d.IsZero() {
		return ""
	}
	return fmt.Sprintf("%04d-%02d-%02d", d.a, d.m, d.j)
}

// temps : le jour à midi UTC, pour les calculs. Midi et UTC : aucun changement d'heure ne peut le
// faire glisser sur la veille ou le lendemain.
func (d Jour) temps() time.Time { return time.Date(d.a, d.m, d.j, 12, 0, 0, 0, time.UTC) }

// Plus rend le jour n jours plus tard (ou plus tôt si n < 0). time.Date normalise : le 32 décembre
// devient le 1er janvier.
func (d Jour) Plus(n int) Jour {
	t := time.Date(d.a, d.m, d.j+n, 12, 0, 0, 0, time.UTC)
	return Jour{t.Year(), t.Month(), t.Day()}
}

// Compare rend -1 si d est avant o, 0 si c'est le même jour, +1 s'il est après.
func (d Jour) Compare(o Jour) int { return d.temps().Compare(o.temps()) }

// Avant dit si d est strictement avant o.
func (d Jour) Avant(o Jour) bool { return d.Compare(o) < 0 }

// Lundi rend le lundi de la semaine de d. Une semaine va du lundi au dimanche (norme ISO 8601).
// time.Weekday compte depuis le dimanche (0) : (jour + 6) % 7 donne le nombre de jours depuis lundi.
func (d Jour) Lundi() Jour { return d.Plus(-d.RangSemaine()) }

// RangSemaine rend la place du jour dans sa semaine : 0 le lundi, 5 le samedi, 6 le dimanche.
func (d Jour) RangSemaine() int { return (int(d.temps().Weekday()) + 6) % 7 }

// errJourVide : un passage de statut doit dire quel jour il a eu lieu.
var errJourVide = errors.New("il faut une date")
