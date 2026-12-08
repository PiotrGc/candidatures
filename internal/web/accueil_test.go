// Tests de passage de la V0.3, de bout en bout :
//   - une candidature envoyée il y a 10 jours sans réponse apparaît dans « à relancer » ; une fois relancée,
//     elle disparaît ;
//   - le bilan d'une semaine de test est juste à l'unité ;
//   - les 5 lignes du tableau Obsidian sont importées sans perte, et un second import ne crée pas de doublon.
//
// plus : les entretiens à venir avec leur heure, la phrase de la semaine, et le retour à l'accueil.
// L'horloge du test est le lundi 7 décembre 2026, 19 h à Paris (voir nouvelEssai).
package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	c "github.com/PiotrGc/candidatures/internal/candidature"
)

// section rend le morceau de page entre l'ouverture de la section id et la fin de cette section.
func section(t *testing.T, r reponse, id string) string {
	t.Helper()
	debut := strings.Index(r.corps, `id="`+id+`"`)
	if debut < 0 {
		t.Fatalf("section %q absente de la page", id)
	}
	fin := strings.Index(r.corps[debut:], "</section>")
	return r.corps[debut : debut+fin]
}

// envoyerCandidature crée une candidature déjà envoyée, par le formulaire, comme Piotr.
func (e *essai) envoyerCandidature(entreprise, source, le string) {
	e.t.Helper()
	attendre(e.t, "création", e.post("/candidatures", url.Values{"entreprise": {entreprise}, "poste": {"Développeur"},
		"type": {"alternance"}, "etat": {"envoyee"}, "envoyee_le": {le}, "source": {source}}), http.StatusSeeOther, "/candidatures")
}

func TestARelancerPuisRelancee(t *testing.T) {
	e := nouvelEssai(t)
	e.connecter()
	e.envoyerCandidature("Atelier Nord", "LinkedIn", "2026-11-27") // il y a 10 jours : à relancer aujourd'hui
	e.envoyerCandidature("Kestrel", "LinkedIn", "2026-11-28")      // il y a 9 jours : pas encore
	r := e.get("/")
	if r.statut != http.StatusOK {
		t.Fatalf("accueil : %d", r.statut)
	}
	aRelancer := section(t, r, "a-relancer")
	if !strings.Contains(aRelancer, "Atelier Nord") || strings.Contains(aRelancer, "Kestrel") {
		t.Errorf("à relancer : %q", aRelancer)
	}
	// Le bouton « Relancé » de l'accueil : relance aujourd'hui, et revient à l'accueil.
	attendre(t, "relance", e.post("/candidatures/1/statut", url.Values{"vers": {"relancee"}, "le": {"2026-12-07"}, "retour": {"/"}}),
		http.StatusSeeOther, "/")
	if aRelancer := section(t, e.get("/"), "a-relancer"); strings.Contains(aRelancer, "Atelier Nord") {
		t.Errorf("toujours à relancer après la relance : %q", aRelancer)
	}
	// Le retour n'accepte que l'accueil : jamais une adresse donnée par la requête (redirection ouverte, S19).
	attendre(t, "retour piégé", e.post("/candidatures/2/statut", url.Values{"vers": {"relancee"}, "le": {"2026-12-07"},
		"retour": {"https://pirate.example/"}}), http.StatusSeeOther, "/candidatures/2")
}

func TestEntretienAvecHeure(t *testing.T) {
	e := nouvelEssai(t)
	e.connecter()
	e.envoyerCandidature("Banque Lumen", "Indeed", "2026-11-20")
	// Passer à « entretien » le jour de l'entretien (demain), avec l'heure.
	attendre(t, "entretien", e.post("/candidatures/1/statut", url.Values{"vers": {"entretien"}, "le": {"2026-12-08"}, "heure": {"14:30"}}),
		http.StatusSeeOther, "/candidatures/1")
	contient(t, "entretiens à venir", reponse{corps: section(t, e.get("/"), "entretiens")}, "Banque Lumen", "mardi 8 décembre, 14 h 30")
	contient(t, "historique de la fiche", e.get("/candidatures/1"), "8 décembre 2026, 14 h 30")
	// Une heure mal formée : refusée (422), rien ne change.
	if r := e.post("/candidatures/1/statut", url.Values{"vers": {"entretien"}, "le": {"2026-12-09"}, "heure": {"25:00"}}); r.statut != http.StatusUnprocessableEntity {
		t.Errorf("heure 25:00 : %d, attendu 422", r.statut)
	}
	// Une heure tapée puis un autre bouton (refus) : l'heure est ignorée, pas une erreur.
	attendre(t, "refus avec une heure tapée", e.post("/candidatures/1/statut", url.Values{"vers": {"refus"}, "le": {"2026-12-09"}, "heure": {"10:00"}}),
		http.StatusSeeOther, "/candidatures/1")
}

func TestPhraseDeLaSemaine(t *testing.T) {
	e := nouvelEssai(t)
	e.connecter()
	// Lundi 7 décembre, rien d'envoyé : motivant, pas cash.
	contient(t, "semaine vide", e.get("/"), "0 sur 5", "Encore cinq d&#39;ici dimanche")
	// Envoyées la semaine d'avant : elles ne comptent pas.
	for _, nom := range []string{"A", "B", "C"} {
		e.envoyerCandidature(nom, "", "2026-12-04")
	}
	contient(t, "semaine d'avant", e.get("/"), "0 sur 5")
	for _, nom := range []string{"F", "G", "H", "I", "J"} {
		e.envoyerCandidature(nom, "", "2026-12-07")
	}
	contient(t, "objectif tenu", e.get("/"), "5 sur 5", `class="signature"`, "Objectif tenu")
}

func TestPhraseCash(t *testing.T) {
	if got := phraseSemaine(3, jourDe(t, "2026-12-12")); got != "Il t'en reste deux à envoyer avant dimanche soir. Tu te l'es promis." {
		t.Errorf("samedi, 3 sur 5 : %q", got)
	}
	if got := phraseSemaine(4, jourDe(t, "2026-12-13")); got != "Il t'en reste une à envoyer avant ce soir. Tu te l'es promis." {
		t.Errorf("dimanche, 4 sur 5 : %q", got)
	}
	if got := phraseSemaine(1, jourDe(t, "2026-12-09")); got != "Encore quatre d'ici dimanche." {
		t.Errorf("mercredi, 1 sur 5 : %q", got)
	}
	if got := phraseSemaine(6, jourDe(t, "2026-12-09")); got != "6 envoyées cette semaine. Garde ce rythme." {
		t.Errorf("6 sur 5 : %q", got)
	}
}

func jourDe(t *testing.T, s string) c.Jour {
	t.Helper()
	j, err := c.LireJour(s)
	if err != nil {
		t.Fatal(err)
	}
	return j
}

func TestBilanDeLaSemaine(t *testing.T) {
	e := nouvelEssai(t)
	e.connecter()
	// Semaine du 30/11 au 06/12 : 3 envoyées (2 LinkedIn, 1 Indeed), 1 refus, 1 entretien. Une envoyée avant.
	e.envoyerCandidature("Atelier Nord", "LinkedIn", "2026-11-30")
	e.envoyerCandidature("Kestrel", "LinkedIn", "2026-12-01")
	e.envoyerCandidature("Banque Lumen", "Indeed", "2026-12-02")
	e.envoyerCandidature("Opale Santé", "Indeed", "2026-11-20")
	e.post("/candidatures/2/statut", url.Values{"vers": {"refus"}, "le": {"2026-12-03"}})
	e.post("/candidatures/3/statut", url.Values{"vers": {"entretien"}, "le": {"2026-12-05"}, "heure": {"10:00"}})
	r := e.get("/bilan?semaine=2026-12-02") // n'importe quel jour de la semaine
	if r.statut != http.StatusOK {
		t.Fatalf("bilan : %d", r.statut)
	}
	contient(t, "bilan", r, "Du 30 novembre au 6 décembre 2026", "<strong>3 sur 5</strong>",
		"<span>Réponses</span><strong>2</strong>", "<span>Entretiens</span><strong>1</strong>",
		// 30 jours jusqu'au dimanche 06/12 : 4 envoyées, 2 avec une réponse.
		"<strong>50 %</strong>", `href="/bilan?semaine=2026-11-23"`, `href="/bilan?semaine=2026-12-07"`)
	// Le Markdown à coller dans Obsidian.
	contient(t, "markdown", r, "## Bilan de la semaine du 30 novembre au 6 décembre 2026",
		"- Envoyées : 3 sur 5", "- Réponses : 2", "- Entretiens : 1", "- Taux de réponse sur 30 jours : 50 % (2 sur 4)",
		"| LinkedIn | 2 | 1 | 50 % |", "| Indeed | 2 | 1 | 50 % |")
	// La semaine en cours n'a pas de « semaine suivante » ; une date fausse ramène à la semaine en cours.
	if r := e.get("/bilan"); strings.Contains(r.corps, "semaine=2026-12-14") || !strings.Contains(r.corps, "Du 7 au 13 décembre 2026") {
		t.Error("bilan de la semaine en cours : mauvaise semaine ou lien vers le futur")
	}
	contient(t, "date fausse", e.get("/bilan?semaine=n%27importe"), "Du 7 au 13 décembre 2026")
}

// Le tableau de test a la forme de la vraie note Obsidian, avec des données fictives.
const noteObsidian = `# Suivi des candidatures

## Stage (été 2027)
| Entreprise | Poste | Lien | Envoyée le | Relance le | Statut | Notes |
|---|---|---|---|---|---|---|
| Atelier Nord | Stage dév. web (Paris) | [offre](https://www.linkedin.com/jobs/view/1) |  |  | à envoyer | Bac+2/3 |
| Studio Ferrant | Stage fullstack (Lyon) | [offre](https://fr.indeed.com/viewjob?jk=2) | 25/11/2026 |  | envoyée | Relancer par mail |

## Alternance (rentrée 2027)
| Entreprise | Poste | Lien | Envoyée le | Relance le | Statut | Notes |
|---|---|---|---|---|---|---|
| Kestrel | Dév. Go (Saint-Denis) | [offre](https://www.linkedin.com/jobs/view/3) |  |  | à envoyer | Trajet à vérifier |
| Banque Lumen | Ingénieur cloud (Paris) | [offre](https://exemple.fr/o/4) | 20/11/2026 |  | entretien |  |
| Opale Santé | Data (Paris) |  | 16/11/2026 |  | refus | Réponse type |

## Compteur
| Semaine | Envoyées | Réponses | Entretiens |
|---|---|---|---|
|  |  |  |  |
`

func TestImportDuTableauObsidian(t *testing.T) {
	e := nouvelEssai(t)
	e.connecter()
	contient(t, "page d'import", e.get("/importer"), `name="texte"`, "Importer")
	r := e.post("/importer", url.Values{"texte": {noteObsidian}})
	if r.statut != http.StatusOK {
		t.Fatalf("import : %d", r.statut)
	}
	contient(t, "résultat", r, "5 candidatures importées", "0 déjà dans l'app")
	liste, _ := e.base.Lister()
	if len(liste) != 5 {
		t.Fatalf("%d candidatures en base, attendu 5", len(liste))
	}
	// Sans perte : tout ce que dit la ligne est là.
	studio := liste[1]
	if studio.Entreprise != "Studio Ferrant" || studio.Poste != "Stage fullstack (Lyon)" || studio.Type != c.Stage ||
		studio.Lien != "https://fr.indeed.com/viewjob?jk=2" || studio.Source != "Indeed" || studio.Notes != "Relancer par mail" ||
		studio.Statut != c.Envoyee || studio.EnvoyeeLe.String() != "2026-11-25" {
		t.Errorf("Studio Ferrant importée : %+v", studio)
	}
	if liste[3].Type != c.Alternance || liste[3].Statut != c.Entretien {
		t.Errorf("Banque Lumen importée : %+v", liste[3])
	}
	// Le second import ne crée rien.
	r = e.post("/importer", url.Values{"texte": {noteObsidian}})
	contient(t, "second import", r, "0 candidature importée", "5 déjà dans l'app")
	if liste, _ := e.base.Lister(); len(liste) != 5 {
		t.Errorf("%d candidatures après le second import, attendu 5", len(liste))
	}
	// Les lignes refusées sont dites, avec leur numéro.
	r = e.post("/importer", url.Values{"texte": {"## Stage\n| Entreprise | Poste | Lien | Envoyée le | Relance le | Statut | Notes |\n|---|---|---|---|---|---|---|\n| Nouvelle | Dév |  | 31/02/2026 |  | envoyée |  |\n"}})
	contient(t, "erreur d'import", r, "Ligne 4", "date invalide")
}
