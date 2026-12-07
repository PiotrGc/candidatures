// Le parcours complet d'une candidature dans les écrans : l'ajouter, la retrouver avec les filtres, changer
// son statut, annuler une erreur, la modifier (sans toucher au statut), la supprimer. Plus les erreurs de
// saisie, qui rouvrent le formulaire avec un message et ce qui avait été tapé.
package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	c "github.com/PiotrGc/candidatures/internal/candidature"
)

func contient(t *testing.T, quoi string, r reponse, morceaux ...string) {
	t.Helper()
	for _, m := range morceaux {
		if !strings.Contains(r.corps, m) {
			t.Errorf("%s : %q absent de la page", quoi, m)
		}
	}
}

func absent(t *testing.T, quoi string, r reponse, morceaux ...string) {
	t.Helper()
	for _, m := range morceaux {
		if strings.Contains(r.corps, m) {
			t.Errorf("%s : %q ne devrait pas être dans la page", quoi, m)
		}
	}
}

func TestParcours(t *testing.T) {
	e := nouvelEssai(t)
	e.connecter()

	// La liste vide dit quoi faire.
	contient(t, "liste vide", e.get("/candidatures"), "Aucune candidature pour l'instant")
	// La fenêtre d'ajout : la liste derrière, la date d'envoi proposée = aujourd'hui (à Paris).
	contient(t, "fenêtre d'ajout", e.get("/candidatures/nouvelle"), "Nouvelle candidature", `value="2026-12-07"`, "data-feuille")

	// Ajouter : une à envoyer (stage), une déjà envoyée le 25/11 (alternance).
	attendre(t, "ajout 1", e.post("/candidatures", url.Values{"entreprise": {"Atelier Nord"}, "poste": {"Développeur web"},
		"type": {"stage"}, "etat": {"a_envoyer"}, "lien": {"https://exemple.fr/offres/1"}, "source": {"LinkedIn"}}), http.StatusSeeOther, "/candidatures")
	attendre(t, "ajout 2", e.post("/candidatures", url.Values{"entreprise": {"Kestrel Logistique"}, "poste": {"Développeur Go"},
		"type": {"alternance"}, "etat": {"envoyee"}, "envoyee_le": {"2026-11-25"}, "notes": {"Ligne 1\r\nLigne 2"}}), http.StatusSeeOther, "/candidatures")
	kestrel, _ := e.base.Obtenir(2)
	if kestrel.Statut != c.Envoyee || kestrel.EnvoyeeLe.String() != "2026-11-25" || kestrel.Notes != "Ligne 1\nLigne 2" {
		t.Errorf("candidature déjà envoyée : %+v", kestrel)
	}

	// La liste : les deux, la plus récente en haut ; Kestrel est à relancer (25/11 + 10 jours = 05/12).
	r := e.get("/candidatures")
	contient(t, "liste", r, "Atelier Nord", "Kestrel Logistique", "05/12/2026", "à relancer", `href="https://exemple.fr/offres/1"`)
	if strings.Index(r.corps, "Kestrel") > strings.Index(r.corps, "Atelier Nord") {
		t.Error("la plus récente n'est pas en haut")
	}
	// Les filtres : par type, par statut, par recherche (sans tenir compte des majuscules).
	r = e.get("/candidatures?type=stage")
	contient(t, "filtre stage", r, "Atelier Nord")
	absent(t, "filtre stage", r, "Kestrel")
	r = e.get("/candidatures?statut=envoyee")
	contient(t, "filtre envoyée", r, "Kestrel")
	absent(t, "filtre envoyée", r, "Atelier Nord")
	r = e.get("/candidatures?q=KESTREL")
	contient(t, "recherche", r, "Kestrel")
	absent(t, "recherche", r, "Atelier Nord")
	contient(t, "aucun résultat", e.get("/candidatures?type=emploi"), "Rien ne correspond à ces filtres")
	// Un filtre inconnu est ignoré, pas une erreur.
	contient(t, "filtre inconnu", e.get("/candidatures?type=cdi&statut=perdu"), "Atelier Nord", "Kestrel")
	// Les liens de filtre gardent les autres filtres.
	contient(t, "liens de filtre", e.get("/candidatures?type=stage"), `href="/candidatures?statut=envoyee&amp;type=stage"`)

	// La fiche d'Atelier Nord : à envoyer, le seul passage possible est « Envoyée », en bouton plein.
	r = e.get("/candidatures/1")
	contient(t, "fiche", r, "Atelier Nord", "Développeur web · Stage", `value="envoyee" class="bouton plein"`, "exemple.fr")
	absent(t, "fiche à envoyer", r, `value="refus"`, "Annuler le dernier changement")

	// Changer de statut : envoyée le 01/12, puis relancée le 07/12.
	attendre(t, "envoi", e.post("/candidatures/1/statut", url.Values{"vers": {"envoyee"}, "le": {"2026-12-01"}}), http.StatusSeeOther, "/candidatures/1")
	attendre(t, "relance", e.post("/candidatures/1/statut", url.Values{"vers": {"relancee"}, "le": {"2026-12-07"}}), http.StatusSeeOther, "/candidatures/1")
	contient(t, "fiche relancée", e.get("/candidatures/1"), "Relancée", "1er décembre 2026", "7 décembre 2026", "17 décembre 2026", "Annuler le dernier changement (Relancée)")

	// Les erreurs de statut : la fiche revient (422) avec un message, rien ne change.
	for nom, champs := range map[string]url.Values{
		"passage interdit":      {"vers": {"a_envoyer"}, "le": {"2026-12-07"}},
		"date avant le contact": {"vers": {"entretien"}, "le": {"2026-11-01"}},
		"date mal faite":        {"vers": {"entretien"}, "le": {"07/12/2026"}},
		"statut inconnu":        {"vers": {"embauche"}, "le": {"2026-12-07"}},
	} {
		r := e.post("/candidatures/1/statut", champs)
		if r.statut != http.StatusUnprocessableEntity || !strings.Contains(r.corps, `class="erreur" role="alert"`) {
			t.Errorf("%s : %d, attendu 422 avec un message", nom, r.statut)
		}
	}
	if cand, _ := e.base.Obtenir(1); cand.Statut != c.Relancee || cand.DernierContact.String() != "2026-12-07" {
		t.Errorf("la candidature a changé malgré les erreurs : %+v", cand)
	}

	// Annuler la relance : retour à « envoyée », contact au 01/12, la ligne d'historique part.
	attendre(t, "annuler", e.post("/candidatures/1/annuler", nil), http.StatusSeeOther, "/candidatures/1")
	cand, _ := e.base.Obtenir(1)
	hist, _ := e.base.Historique(1)
	if cand.Statut != c.Envoyee || cand.DernierContact.String() != "2026-12-01" || len(hist) != 2 {
		t.Errorf("après annulation : %+v, %d lignes d'historique", cand, len(hist))
	}
	// Annuler jusqu'à la création, puis plus rien à annuler (422).
	e.post("/candidatures/1/annuler", nil)
	if r := e.post("/candidatures/1/annuler", nil); r.statut != http.StatusUnprocessableEntity {
		t.Errorf("annuler la création : %d, attendu 422", r.statut)
	}

	// Modifier : la fenêtre est pré-remplie ; l'envoi change les champs, pas le statut ni les dates, même
	// si la requête en contient.
	contient(t, "fenêtre de modification", e.get("/candidatures/2/modifier"), `value="Kestrel Logistique"`, "Ligne 1\nLigne 2", `value="alternance" checked`)
	attendre(t, "modifier", e.post("/candidatures/2/modifier", url.Values{"entreprise": {"Kestrel"}, "poste": {"Dév Go"},
		"type": {"emploi"}, "lieu": {"Lyon"}, "statut": {"accepte"}, "vers": {"accepte"}, "envoyee_le": {"2020-01-01"}, "etat": {"a_envoyer"}}), http.StatusSeeOther, "/candidatures/2")
	kestrel, _ = e.base.Obtenir(2)
	if kestrel.Entreprise != "Kestrel" || kestrel.Type != c.Emploi || kestrel.Lieu != "Lyon" || kestrel.Notes != "" ||
		kestrel.Statut != c.Envoyee || kestrel.EnvoyeeLe.String() != "2026-11-25" {
		t.Errorf("après modification : %+v", kestrel)
	}
	if hist, _ := e.base.Historique(2); len(hist) != 1 {
		t.Errorf("la modification a touché l'historique : %+v", hist)
	}

	// Les erreurs de saisie : 422, la fenêtre rouverte avec le message et ce qui avait été tapé.
	r = e.post("/candidatures/2/modifier", url.Values{"entreprise": {"  "}, "poste": {"Poste gardé"}, "type": {"stage"}})
	if r.statut != http.StatusUnprocessableEntity {
		t.Errorf("modifier sans entreprise : %d", r.statut)
	}
	contient(t, "erreur de modification", r, "L&#39;entreprise est obligatoire", `value="Poste gardé"`, "data-feuille")
	r = e.post("/candidatures", url.Values{"entreprise": {"Studio"}, "poste": {"Fullstack"}, "type": {"stage"}, "etat": {"envoyee"}, "envoyee_le": {""}})
	contient(t, "date d'envoi manquante", r, "Donne la date d&#39;envoi", `value="Studio"`)
	r = e.post("/candidatures", url.Values{"entreprise": {"Studio"}, "poste": {"Fullstack"}, "etat": {"a_envoyer"}})
	contient(t, "type manquant", r, "Choisis un type")
	if liste, _ := e.base.Lister(); len(liste) != 2 {
		t.Errorf("%d candidatures après des saisies refusées, attendu 2", len(liste))
	}

	// Supprimer : d'abord une confirmation, puis la candidature et son historique partent.
	contient(t, "confirmation", e.get("/candidatures/1/supprimer"), "Supprimer Atelier Nord ?", "Ça ne se défait pas")
	attendre(t, "supprimer", e.post("/candidatures/1/supprimer", nil), http.StatusSeeOther, "/candidatures")
	if r := e.get("/candidatures/1"); r.statut != http.StatusNotFound {
		t.Errorf("fiche supprimée : %d, attendu 404", r.statut)
	}
	if r := e.post("/candidatures/1/supprimer", nil); r.statut != http.StatusNotFound {
		t.Errorf("seconde suppression : %d, attendu 404", r.statut)
	}
	// Des identifiants qui n'en sont pas : 404, jamais une erreur du serveur.
	for _, chemin := range []string{"/candidatures/0", "/candidatures/-3", "/candidatures/abc", "/candidatures/99999999999999999999"} {
		if r := e.get(chemin); r.statut != http.StatusNotFound {
			t.Errorf("%s : %d, attendu 404", chemin, r.statut)
		}
	}
}

// Le résumé de la liste : le compteur de la semaine (lundi 07/12 → dimanche 13/12) et les relances.
func TestResumeDeLaListe(t *testing.T) {
	e := nouvelEssai(t)
	e.connecter()
	for i, le := range []string{"2026-12-06", "2026-12-07", "2026-12-07"} { // dimanche (semaine d'avant), lundi, lundi
		e.post("/candidatures", url.Values{"entreprise": {"E" + string(rune('A'+i))}, "poste": {"P"}, "type": {"stage"}, "etat": {"envoyee"}, "envoyee_le": {le}})
	}
	e.post("/candidatures", url.Values{"entreprise": {"Vieille"}, "poste": {"P"}, "type": {"stage"}, "etat": {"envoyee"}, "envoyee_le": {"2026-11-20"}})
	contient(t, "résumé", e.get("/candidatures"), "<strong>2 sur 5</strong>", "<span>À relancer</span><strong>1</strong>")
}
