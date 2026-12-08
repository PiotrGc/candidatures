// Le bilan (V0.3) : ce qui s'est passé dans une semaine (du lundi au dimanche), le taux de réponse sur
// 30 jours, ce qui marche par source ; et pour l'accueil, les entretiens à venir et les dernières réponses.
// Utilisé par : internal/web (l'accueil et la page Bilan). Des fonctions pures : on leur donne les
// candidatures et leur historique (internal/base), elles rendent des nombres.
//
// Les définitions, choisies par Piotr le 08/12/2026 :
//   - une réponse, c'est un passage vers entretien, refus ou accepté ;
//   - « réponses de la semaine » : les candidatures dont la PREMIÈRE réponse tombe dans la semaine (un
//     2e entretien n'est pas une nouvelle réponse) ;
//   - « entretiens de la semaine » : chaque passage vers entretien daté de la semaine (chaque tour compte) ;
//   - le taux de réponse : parmi les candidatures envoyées dans les 30 derniers jours, la part qui a eu une
//     réponse. Sur la semaine seule, il serait trompeur (une réponse arrive souvent une autre semaine).
package candidature

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// estReponse dit si un passage vers ce statut est une réponse de l'entreprise.
func estReponse(s Statut) bool { return s == Entretien || s == Refus || s == Accepte }

// LigneSource : ce qu'a donné une source (LinkedIn, Indeed…), depuis le début.
type LigneSource struct {
	Source             string
	Envoyees, Reponses int
}

// Taux rend la part des envoyées qui ont eu une réponse, en pourcentage arrondi (« 67 % »).
func (l LigneSource) Taux() string { return pourcent(l.Reponses, l.Envoyees) }

// Bilan : les chiffres d'une semaine.
type Bilan struct {
	Lundi, Dimanche                Jour
	Envoyees, Reponses, Entretiens int
	Envoyees30, Reponses30         int // les 30 jours qui finissent le jour du bilan
	Sources                        []LigneSource
}

// Taux30 rend le taux de réponse sur 30 jours (« 38 % »), ou « — » sans envoi.
func (b Bilan) Taux30() string { return pourcent(b.Reponses30, b.Envoyees30) }

// pourcent : n sur total en pourcentage, arrondi au plus proche ; « — » si total vaut 0.
func pourcent(n, total int) string {
	if total == 0 {
		return "—"
	}
	return fmt.Sprintf("%d %%", (200*n+total)/(2*total)) // (100n/total) arrondi, en entiers
}

// FaireBilan calcule le bilan de la semaine du jour j. Le taux sur 30 jours s'arrête à j : pour la semaine
// en cours, j est aujourd'hui ; pour une semaine passée, son dimanche.
// hist : l'historique de chaque candidature, par identifiant, dans l'ordre (internal/base.HistoriqueComplet).
func FaireBilan(cs []Candidature, hist map[int64][]Passage, j Jour) Bilan {
	b := Bilan{Lundi: j.Lundi(), Envoyees: EnvoyeesDansLaSemaine(cs, j)}
	b.Dimanche = b.Lundi.Plus(6)
	dansLaSemaine := func(d Jour) bool { return !d.Avant(b.Lundi) && !b.Dimanche.Avant(d) }
	debut30 := j.Plus(-29)
	parSource := map[string]*LigneSource{}

	for _, c := range cs {
		// La première réponse déjà arrivée le jour j : un entretien prévu plus tard (son jour est celui de
		// l'entretien) n'est pas encore une réponse, ni pour la semaine, ni pour le taux, ni pour les sources.
		premiere := Jour{}
		for _, p := range hist[c.ID] {
			if !estReponse(p.Vers) {
				continue
			}
			if p.Vers == Entretien && dansLaSemaine(p.Le) {
				b.Entretiens++ // les entretiens de la semaine, même à venir : c'est leur jour qui compte
			}
			if !j.Avant(p.Le) {
				if premiere.IsZero() {
					premiere = p.Le
				}
			}
		}
		if !premiere.IsZero() && dansLaSemaine(premiere) {
			b.Reponses++
		}
		if c.EnvoyeeLe.IsZero() {
			continue
		}
		if !c.EnvoyeeLe.Avant(debut30) && !j.Avant(c.EnvoyeeLe) {
			b.Envoyees30++
			if !premiere.IsZero() {
				b.Reponses30++
			}
		}
		nom := strings.TrimSpace(c.Source)
		if nom == "" {
			nom = "Non précisée"
		}
		if parSource[nom] == nil {
			parSource[nom] = &LigneSource{Source: nom}
		}
		parSource[nom].Envoyees++
		if !premiere.IsZero() {
			parSource[nom].Reponses++
		}
	}
	for _, l := range parSource {
		b.Sources = append(b.Sources, *l)
	}
	// La source qui a reçu le plus d'envois d'abord ; à égalité, par ordre alphabétique (un ordre stable).
	sort.Slice(b.Sources, func(i, k int) bool {
		if b.Sources[i].Envoyees != b.Sources[k].Envoyees {
			return b.Sources[i].Envoyees > b.Sources[k].Envoyees
		}
		return b.Sources[i].Source < b.Sources[k].Source
	})
	return b
}

// RDV : un entretien à venir, pour l'accueil.
type RDV struct {
	ID    int64 // la candidature
	Le    Jour
	Heure string // « 14:30 », ou vide si elle n'a pas été donnée
}

// EntretiensAVenir rend les entretiens d'aujourd'hui (jour j compris) et des jours suivants, le plus proche
// d'abord. Un entretien, c'est le dernier passage d'une candidature encore au statut « entretien » : son jour
// est celui de l'entretien (Piotr le donne en passant la candidature à « entretien »).
func EntretiensAVenir(cs []Candidature, hist map[int64][]Passage, j Jour) []RDV {
	var rdv []RDV
	for _, c := range cs {
		h := hist[c.ID]
		if c.Statut != Entretien || len(h) == 0 {
			continue
		}
		if d := h[len(h)-1]; d.Vers == Entretien && !d.Le.Avant(j) {
			rdv = append(rdv, RDV{c.ID, d.Le, d.Heure})
		}
	}
	sort.Slice(rdv, func(i, k int) bool {
		if c := rdv[i].Le.Compare(rdv[k].Le); c != 0 {
			return c < 0
		}
		return rdv[i].Heure < rdv[k].Heure // « 09:30 » < « 14:00 » : l'ordre du texte est celui des heures
	})
	return rdv
}

// Reponse : une réponse finale récente, pour l'accueil.
type Reponse struct {
	ID     int64
	Statut Statut // Refus ou Accepte
	Le     Jour
}

// DernieresReponses rend les refus et acceptations reçus dans les 14 derniers jours (jour j compris), la
// plus récente d'abord. Les entretiens n'y sont pas : ils ont leur propre liste.
func DernieresReponses(cs []Candidature, hist map[int64][]Passage, j Jour) []Reponse {
	debut := j.Plus(-13) // 14 jours, le jour j compris
	var rs []Reponse
	for _, c := range cs {
		h := hist[c.ID]
		if !c.Statut.Termine() || len(h) == 0 {
			continue
		}
		if d := h[len(h)-1]; d.Vers == c.Statut && !d.Le.Avant(debut) && !j.Avant(d.Le) {
			rs = append(rs, Reponse{c.ID, c.Statut, d.Le})
		}
	}
	sort.Slice(rs, func(i, k int) bool { return rs[k].Le.Avant(rs[i].Le) })
	return rs
}

// LireHeure lit une heure « HH:MM » sur 24 heures (« 14:30 », celle que donne le champ heure du navigateur),
// ou vide. Tout le reste est refusé : « 9:30 », « 14h30 », « 24:00 ».
func LireHeure(s string) (string, error) {
	if s == "" {
		return "", nil
	}
	if t, err := time.Parse("15:04", s); err != nil || t.Format("15:04") != s {
		return "", errors.New("heure invalide (attendu HH:MM, par exemple 14:30)")
	}
	return s, nil
}
