// Tests de la base SQLite : les réglages (WAL, clés étrangères), les migrations rejouables, une base
// fermée puis rouverte qui redonne exactement les mêmes données, les changements de statut avec leur
// historique, les contraintes, et 20 écritures en parallèle.
package base

import (
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	c "github.com/PiotrGc/candidatures/internal/candidature"
)

// horloge : un instant fixe, pour que les dates de création soient prévisibles.
var horloge = time.Date(2026, 12, 5, 9, 30, 0, 0, time.UTC)

func ouvrir(t *testing.T, chemin string) *Base {
	t.Helper()
	b, err := Ouvrir(chemin)
	if err != nil {
		t.Fatalf("Ouvrir : %v", err)
	}
	b.Maintenant = func() time.Time { return horloge }
	return b
}

func nouvelle(t *testing.T) (*Base, string) {
	t.Helper()
	chemin := filepath.Join(t.TempDir(), "candidatures.db")
	b := ouvrir(t, chemin)
	t.Cleanup(func() { b.Fermer() })
	return b, chemin
}

func jour(t *testing.T, s string) c.Jour {
	t.Helper()
	j, err := c.LireJour(s)
	if err != nil {
		t.Fatal(err)
	}
	return j
}

func brouillon(entreprise string) c.Candidature {
	return c.Candidature{Entreprise: entreprise, Poste: "Développeur", Type: c.Alternance, Statut: c.AEnvoyer}
}

func TestReglages(t *testing.T) {
	b, _ := nouvelle(t)
	for pragma, attendu := range map[string]string{"journal_mode": "wal", "foreign_keys": "1", "busy_timeout": "5000", "temp_store": "2"} {
		var v string
		if err := b.db.QueryRow("PRAGMA " + pragma).Scan(&v); err != nil || v != attendu { // nosemgrep: go.lang.security.audit.database.string-formatted-query.string-formatted-query -- test : la clé PRAGMA vient d'une table écrite en dur
			t.Errorf("PRAGMA %s = %q (%v), attendu %q", pragma, v, err, attendu)
		}
	}
	if v, err := b.Version(); err != nil || v != len(migrations) || v < 1 {
		t.Errorf("version %d (%v), attendu %d", v, err, len(migrations))
	}
}

// Le test de passage : une base fermée puis rouverte redonne exactement les mêmes données, et la
// migration rejouée à l'ouverture ne change rien au schéma.
func TestRouvrirIdentique(t *testing.T) {
	chemin := filepath.Join(t.TempDir(), "candidatures.db")
	b := ouvrir(t, chemin)
	piege := brouillon(`L'Atelier "Nord" 🌙 ; DROP TABLE candidatures; --`)
	piege.Lien, piege.Lieu, piege.Source, piege.Notes = "https://exemple.fr/offre?id=1&x=2", "Paris 11e", "LinkedIn", "ligne 1\nligne 2"
	ids := []int64{}
	for _, cand := range []c.Candidature{piege, brouillon("Kestrel"), brouillon("Banque Lumen")} {
		id, err := b.Creer(cand)
		if err != nil {
			t.Fatalf("Creer : %v", err)
		}
		ids = append(ids, id)
	}
	if _, err := b.ChangerStatut(ids[1], c.Envoyee, jour(t, "2026-11-25")); err != nil {
		t.Fatal(err)
	}
	if _, err := b.ChangerStatut(ids[1], c.Relancee, jour(t, "2026-12-05")); err != nil {
		t.Fatal(err)
	}
	avant, schemaAvant, histAvant := etat(t, b, ids[1])
	if err := b.Fermer(); err != nil {
		t.Fatal(err)
	}

	b2 := ouvrir(t, chemin)
	defer b2.Fermer()
	apres, schemaApres, histApres := etat(t, b2, ids[1])
	if !reflect.DeepEqual(avant, apres) {
		t.Errorf("données différentes après réouverture :\n%+v\n%+v", avant, apres)
	}
	if schemaAvant != schemaApres {
		t.Errorf("schéma changé par la réouverture :\n%s\n%s", schemaAvant, schemaApres)
	}
	if !reflect.DeepEqual(histAvant, histApres) || len(histApres) != 3 {
		t.Errorf("historique : %+v puis %+v (attendu 3 passages)", histAvant, histApres)
	}
	if apres[0].Entreprise != piege.Entreprise || apres[0].Notes != piege.Notes || apres[0].Lien != piege.Lien {
		t.Errorf("texte abîmé : %+v", apres[0])
	}
	if apres[1].Statut != c.Relancee || apres[1].EnvoyeeLe.String() != "2026-11-25" || apres[1].DernierContact.String() != "2026-12-05" {
		t.Errorf("candidature relancée : %+v", apres[1])
	}
}

// etat : la liste, le schéma (tables et index) et l'historique d'une candidature.
func etat(t *testing.T, b *Base, id int64) ([]c.Candidature, string, []Passage) {
	t.Helper()
	liste, err := b.Lister()
	if err != nil {
		t.Fatal(err)
	}
	var schema string
	if err := b.db.QueryRow(`SELECT group_concat(sql, ';') FROM (SELECT sql FROM sqlite_schema WHERE sql IS NOT NULL ORDER BY name)`).Scan(&schema); err != nil {
		t.Fatal(err)
	}
	hist, err := b.Historique(id)
	if err != nil {
		t.Fatal(err)
	}
	return liste, schema, hist
}

func TestMigrationsRejouables(t *testing.T) {
	b, _ := nouvelle(t)
	for range 3 {
		if err := b.migrer(); err != nil {
			t.Fatalf("migration rejouée : %v", err)
		}
	}
	if v, _ := b.Version(); v != len(migrations) {
		t.Errorf("version %d après trois migrations rejouées, attendu %d", v, len(migrations))
	}
	// Les fichiers sont numérotés dans l'ordre, à partir de 1, sans trou.
	for i, m := range migrations {
		if m.numero != i+1 {
			t.Errorf("migration n°%d en position %d", m.numero, i+1)
		}
	}
}

// Une base créée par une version plus récente de l'app est refusée, plutôt qu'abîmée par une ancienne.
func TestBaseTropRecente(t *testing.T) {
	b, chemin := nouvelle(t)
	if _, err := b.db.Exec("PRAGMA user_version = 999"); err != nil {
		t.Fatal(err)
	}
	b.Fermer()
	if b2, err := Ouvrir(chemin); err == nil {
		b2.Fermer()
		t.Fatal("base de version 999 acceptée")
	}
}

func TestChangerStatut(t *testing.T) {
	b, _ := nouvelle(t)
	id, err := b.Creer(brouillon("Atelier Nord"))
	if err != nil {
		t.Fatal(err)
	}
	cand, err := b.ChangerStatut(id, c.Envoyee, jour(t, "2026-11-25"))
	if err != nil || cand.Statut != c.Envoyee || cand.EnvoyeeLe.String() != "2026-11-25" {
		t.Fatalf("envoi : %+v, %v", cand, err)
	}
	// Un passage interdit : refusé, et ni le statut ni l'historique ne bougent.
	if _, err := b.ChangerStatut(id, c.AEnvoyer, jour(t, "2026-11-26")); !errors.Is(err, c.ErrPassageInterdit) {
		t.Fatalf("envoyée → à envoyer : %v, attendu ErrPassageInterdit", err)
	}
	relue, _ := b.Obtenir(id)
	hist, _ := b.Historique(id)
	if relue.Statut != c.Envoyee || len(hist) != 2 {
		t.Errorf("après un refus : statut %s, %d passages (attendu envoyée, 2)", relue.Statut, len(hist))
	}
	if hist[0].De != "" || hist[0].Vers != c.AEnvoyer || hist[1].De != c.AEnvoyer || hist[1].Vers != c.Envoyee || hist[1].Le.String() != "2026-11-25" {
		t.Errorf("historique : %+v", hist)
	}
	if _, err := b.ChangerStatut(9999, c.Envoyee, jour(t, "2026-11-25")); !errors.Is(err, ErrIntrouvable) {
		t.Errorf("candidature absente : %v, attendu ErrIntrouvable", err)
	}
	if _, err := b.Obtenir(9999); !errors.Is(err, ErrIntrouvable) {
		t.Errorf("Obtenir absente : %v", err)
	}
}

func TestCreerRefuseInvalide(t *testing.T) {
	b, _ := nouvelle(t)
	if _, err := b.Creer(brouillon("   ")); err == nil {
		t.Fatal("entreprise vide acceptée")
	}
	// Un lien « javascript: » : la base l'accepterait (c'est du texte), seul Valider le refuse.
	piege := brouillon("Atelier Nord")
	piege.Lien = "javascript:alert(1)"
	if _, err := b.Creer(piege); err == nil {
		t.Fatal("lien javascript: accepté")
	}
	if liste, _ := b.Lister(); len(liste) != 0 {
		t.Errorf("%d candidatures écrites malgré le refus", len(liste))
	}
}

// Les contraintes SQL tiennent même si un jour du code oublie Valider : la base refuse elle-même.
func TestContraintesSQL(t *testing.T) {
	b, _ := nouvelle(t)
	for nom, requete := range map[string]string{
		"statut inconnu":      `INSERT INTO candidatures (entreprise, poste, type, statut, cree_le, modifie_le) VALUES ('A', 'B', 'stage', 'perdu', 'x', 'x')`,
		"type inconnu":        `INSERT INTO candidatures (entreprise, poste, type, statut, cree_le, modifie_le) VALUES ('A', 'B', 'cdi', 'a_envoyer', 'x', 'x')`,
		"date mal faite":      `INSERT INTO candidatures (entreprise, poste, type, statut, envoyee_le, cree_le, modifie_le) VALUES ('A', 'B', 'stage', 'envoyee', '25/11/2026', 'x', 'x')`,
		"entreprise vide":     `INSERT INTO candidatures (entreprise, poste, type, statut, cree_le, modifie_le) VALUES ('  ', 'B', 'stage', 'a_envoyer', 'x', 'x')`,
		"historique orphelin": `INSERT INTO historique (candidature_id, vers, le, cree_le) VALUES (424242, 'envoyee', '2026-11-25', 'x')`,
	} {
		if _, err := b.db.Exec(requete); err == nil {
			t.Errorf("%s : accepté par la base", nom)
		}
	}
}

func TestSupprimerEnCascade(t *testing.T) {
	b, _ := nouvelle(t)
	id, _ := b.Creer(brouillon("Atelier Nord"))
	b.ChangerStatut(id, c.Envoyee, jour(t, "2026-11-25"))
	if _, err := b.Supprimer(id); err != nil {
		t.Fatal(err)
	}
	var n int
	b.db.QueryRow("SELECT count(*) FROM historique").Scan(&n)
	if n != 0 {
		t.Errorf("%d passages restés après la suppression", n)
	}
	if _, err := b.Supprimer(id); !errors.Is(err, ErrIntrouvable) {
		t.Errorf("seconde suppression : %v, attendu ErrIntrouvable", err)
	}
}

// 20 goroutines créent et envoient chacune une candidature en même temps : aucune erreur « base
// verrouillée », rien de perdu.
func TestEcrituresParalleles(t *testing.T) {
	b, _ := nouvelle(t)
	var wg sync.WaitGroup
	erreurs := make(chan error, 40)
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			id, err := b.Creer(brouillon("Entreprise " + string(rune('A'+i))))
			if err != nil {
				erreurs <- err
				return
			}
			if _, err := b.ChangerStatut(id, c.Envoyee, jour(t, "2026-12-01")); err != nil {
				erreurs <- err
			}
		}()
	}
	wg.Wait()
	close(erreurs)
	for err := range erreurs {
		t.Error(err)
	}
	liste, _ := b.Lister()
	var n int
	b.db.QueryRow("SELECT count(*) FROM historique").Scan(&n)
	if len(liste) != 20 || n != 40 {
		t.Errorf("%d candidatures et %d passages, attendu 20 et 40", len(liste), n)
	}
	if got := c.EnvoyeesDansLaSemaine(liste, jour(t, "2026-12-05")); got != 20 {
		t.Errorf("semaine : %d envoyées, attendu 20", got)
	}
}

// La copie (V0.6, sauvegarde) : une base à part, identique, écrite pendant que la base est ouverte ; jamais
// par-dessus un fichier qui existe.
func TestCopierVers(t *testing.T) {
	b, chemin := nouvelle(t)
	id, _ := b.Creer(brouillon("Atelier Nord"))
	if _, err := b.ChangerStatut(id, c.Envoyee, jour(t, "2026-12-01")); err != nil {
		t.Fatal(err)
	}
	b.Creer(brouillon("Kestrel"))
	avant, _ := b.Exporter()
	copie := filepath.Join(filepath.Dir(chemin), "copie.db")
	if err := b.CopierVers(copie); err != nil {
		t.Fatal(err)
	}
	// La base d'origine continue d'écrire : la copie n'en sait rien.
	b.Creer(brouillon("Après la copie"))
	c2 := ouvrir(t, copie)
	defer c2.Fermer()
	apres, _ := c2.Exporter()
	if !reflect.DeepEqual(avant, apres) || len(apres.Candidatures) != 2 || len(apres.Historique) != 3 {
		t.Errorf("copie :\n%+v\norigine avant la copie :\n%+v", apres, avant)
	}
	if err := b.CopierVers(copie); err == nil || !strings.Contains(err.Error(), "existe déjà") {
		t.Errorf("copie par-dessus un fichier : %v", err)
	}
	if err := b.CopierVers("x.db?mode=ro"); err == nil {
		t.Error("chemin avec « ? » accepté")
	}
}
