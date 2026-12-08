// Tests de l'import du tableau Obsidian « Suivi candidatures » (V0.3). Le tableau de test a la MÊME forme que
// le vrai (sections ## Stage et ## Alternance, 7 colonnes, liens [offre](…), un tableau « Compteur » à
// ignorer), mais des données fictives : jamais de vraie candidature dans le dépôt.
package candidature

import (
	"strings"
	"testing"
)

const tableauDeTest = `# Suivi des candidatures

**Statuts :** à envoyer · envoyée · relancée · entretien · refus · accepté

## Stage (été 2027, 6 semaines)
| Entreprise | Poste | Lien | Envoyée le | Relance le | Statut | Notes |
|---|---|---|---|---|---|---|
| Atelier Nord | Stage dév. outil de planification (Paris) | [offre](https://www.linkedin.com/jobs/view/1111111111) |  |  | à envoyer | Bac+2/3, durée non indiquée |
| Studio Ferrant | Stage Fullstack \| React | [offre](https://fr.indeed.com/viewjob?jk=abc) | 25/11/2026 | 05/12/2026 | relancée | Relancé par mail |

## Alternance (rentrée 2027, 1 semaine sur 2)
| Entreprise | Poste | Lien | Envoyée le | Relance le | Statut | Notes |
|---|---|---|---|---|---|---|
| Kestrel Logistique | Dév. Go, Kubernetes (Saint-Denis) | https://www.welcometothejungle.com/fr/jobs/xyz | 2026-11-20 |  | envoyée | Contact : RH |
| Banque Lumen | Ingénieur cloud (Paris) |  | 18/11/2026 |  | Entretien |  |
| Opale Santé | Data (Paris) | [offre](https://exemple.fr/o/7) | 16/11/2026 |  | refus | Réponse type |

## Compteur
| Semaine | Envoyées | Réponses | Entretiens |
|---|---|---|---|
|  |  |  |  |
`

func TestLireTableau(t *testing.T) {
	cs, erreurs := LireTableau(tableauDeTest)
	if len(erreurs) != 0 {
		t.Fatalf("erreurs : %+v", erreurs)
	}
	if len(cs) != 5 {
		t.Fatalf("%d candidatures lues, attendu 5", len(cs))
	}
	j := func(s string) Jour { return jour(t, s) }
	attendu := []Candidature{
		{Entreprise: "Atelier Nord", Poste: "Stage dév. outil de planification (Paris)", Type: Stage,
			Lien: "https://www.linkedin.com/jobs/view/1111111111", Source: "LinkedIn", Notes: "Bac+2/3, durée non indiquée", Statut: AEnvoyer},
		// « \| » dans une cellule est une barre verticale du texte, pas un séparateur de colonnes.
		{Entreprise: "Studio Ferrant", Poste: "Stage Fullstack | React", Type: Stage, Lien: "https://fr.indeed.com/viewjob?jk=abc",
			Source: "Indeed", Notes: "Relancé par mail", Statut: Relancee, EnvoyeeLe: j("2026-11-25"), DernierContact: j("2026-12-05")},
		{Entreprise: "Kestrel Logistique", Poste: "Dév. Go, Kubernetes (Saint-Denis)", Type: Alternance,
			Lien: "https://www.welcometothejungle.com/fr/jobs/xyz", Source: "Welcome to the Jungle", Notes: "Contact : RH",
			Statut: Envoyee, EnvoyeeLe: j("2026-11-20"), DernierContact: j("2026-11-20")},
		{Entreprise: "Banque Lumen", Poste: "Ingénieur cloud (Paris)", Type: Alternance, Statut: Entretien,
			EnvoyeeLe: j("2026-11-18"), DernierContact: j("2026-11-18")},
		{Entreprise: "Opale Santé", Poste: "Data (Paris)", Type: Alternance, Lien: "https://exemple.fr/o/7", Notes: "Réponse type",
			Statut: Refus, EnvoyeeLe: j("2026-11-16"), DernierContact: j("2026-11-16")},
	}
	for i := range attendu {
		if cs[i] != attendu[i] {
			t.Errorf("ligne %d :\n lue     %+v\n attendue %+v", i+1, cs[i], attendu[i])
		}
		if err := cs[i].Valider(); err != nil {
			t.Errorf("ligne %d ne passe pas Valider : %v", i+1, err)
		}
	}
}

func TestLireTableauErreurs(t *testing.T) {
	texte := `| Entreprise | Poste | Lien | Envoyée le | Relance le | Statut | Notes |
|---|---|---|---|---|---|---|
| Sans section | Dév |  |  |  | à envoyer |  |
## Stage
| Entreprise | Poste | Lien | Envoyée le | Relance le | Statut | Notes |
|---|---|---|---|---|---|---|
| Date fausse | Dév |  | 31/02/2026 |  | envoyée |  |
| Statut inconnu | Dév |  |  |  | perdu |  |
| Envoyée sans date | Dév |  |  |  | envoyée |  |
|  | Sans entreprise |  |  |  | à envoyer |  |
| Lien piégé | Dév | [offre](javascript:alert(1)) |  |  | à envoyer |  |
| Bonne | Dév |  |  |  |  |  |
`
	cs, erreurs := LireTableau(texte)
	if len(cs) != 1 || cs[0].Entreprise != "Bonne" || cs[0].Statut != AEnvoyer {
		t.Errorf("lues : %+v, attendu seulement « Bonne », à envoyer", cs)
	}
	var lignes []int
	for _, e := range erreurs {
		lignes = append(lignes, e.Ligne)
		if e.Message == "" {
			t.Errorf("ligne %d : erreur sans message", e.Ligne)
		}
	}
	if len(lignes) != 6 || lignes[0] != 3 || lignes[5] != 11 {
		t.Errorf("erreurs aux lignes %v, attendu 3, 7, 8, 9, 10, 11", lignes)
	}
	if _, erreurs := LireTableau("rien qui ressemble à un tableau"); len(erreurs) != 1 {
		t.Errorf("texte sans tableau : %+v, attendu une erreur qui le dit", erreurs)
	}
}

// Cle sert à reconnaître une candidature déjà importée : même entreprise et même poste, sans tenir compte
// des majuscules ni des espaces en trop.
func TestCle(t *testing.T) {
	a := Candidature{Entreprise: "Atelier Nord", Poste: "Stage dév. web"}
	b := Candidature{Entreprise: "  atelier   NORD ", Poste: "stage DÉV. web"}
	if Cle(a) != Cle(b) {
		t.Errorf("%q et %q devraient être la même clé", Cle(a), Cle(b))
	}
	if Cle(a) == Cle(Candidature{Entreprise: "Atelier Nord", Poste: "Stage dév. mobile"}) {
		t.Error("deux postes différents ont la même clé")
	}
	if Cle(Candidature{Entreprise: "Atelier Nord", Poste: "Stage dév. web", Type: Stage}) ==
		Cle(Candidature{Entreprise: "Atelier Nord", Poste: "Stage dév. web", Type: Alternance}) {
		t.Error("le même poste en stage et en alternance a la même clé")
	}
	if strings.Contains(Cle(a), "  ") {
		t.Error("espaces en double dans la clé")
	}
}
