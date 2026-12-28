// Lire et écrire les candidatures et leur historique. Toute écriture passe par les règles de
// internal/candidature (Valider, Passer) avant de toucher la base.
// Utilisé par : cmd/candidatures et internal/web (les écrans).
package base

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	c "github.com/PiotrGc/candidatures/internal/candidature"
)

// ErrIntrouvable : aucune candidature avec cet identifiant.
var ErrIntrouvable = errors.New("candidature introuvable")

// ErrAdressePrise : deux candidatures avec la même adresse. Un mail envoyé les ferait passer toutes les deux « envoyée ».
var ErrAdressePrise = errors.New("cette adresse est déjà celle d'une autre candidature : laisse-la vide ici")

// Passage : une ligne de l'historique. Le type vit dans internal/candidature depuis la V0.1 (Annuler en a
// besoin) ; ce nom reste pour ne pas changer le code qui l'utilise.
type Passage = c.Passage

// requeteur : ce qui sait faire une requête, la base entière ou une transaction en cours.
type requeteur interface {
	QueryRow(query string, args ...any) *sql.Row
	Query(query string, args ...any) (*sql.Rows, error)
}

// La dernière colonne (V1.9) : le jour du dernier mail reçu, s'il n'a pas été marqué « vu ».
const colonnes = `id, entreprise, poste, type, lien, lieu, source, notes, adresse, statut, envoyee_le, dernier_contact_le,
	(SELECT jour FROM courriers WHERE candidature_id = candidatures.id AND sorte <> 'vu')`

// horodatage : l'instant présent en UTC, au format RFC 3339, pour cree_le et modifie_le.
func (b *Base) horodatage() string { return b.Maintenant().UTC().Format(time.RFC3339Nano) }

// Creer enregistre une nouvelle candidature et la première ligne de son historique. Rend son identifiant.
// La ligne de création est datée du jour de l'envoi pour une candidature créée « déjà envoyée », sinon du
// jour de la saisie : c'est sur elle que s'appuie Annuler pour retrouver le premier contact.
func (b *Base) Creer(cand c.Candidature) (int64, error) { return b.creer(cand, nil) }

// creer : Creer, et si p n'est pas nil, la ligne de la piste (V1.1), dans la même transaction.
func (b *Base) creer(cand c.Candidature, p *Piste) (int64, error) {
	if err := cand.Valider(); err != nil {
		return 0, err
	}
	instant := b.Maintenant() // lu une seule fois : l'horodatage et le jour ne peuvent pas tomber de part et d'autre de minuit
	maintenant := instant.UTC().Format(time.RFC3339Nano)
	tx, err := b.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback() // sans effet après un Commit réussi
	if err := adresseLibre(tx, cand.Adresse, 0); err != nil {
		return 0, err
	}
	if p != nil && adresseLibre(tx, p.Adresse, 0) != nil {
		return 0, ErrDoublon
	}
	res, err := tx.Exec(`INSERT INTO candidatures (entreprise, poste, type, lien, lieu, source, notes, adresse, statut,
		envoyee_le, dernier_contact_le, cree_le, modifie_le) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		cand.Entreprise, cand.Poste, string(cand.Type), cand.Lien, cand.Lieu, cand.Source, cand.Notes, cand.Adresse,
		string(cand.Statut), jourSQL(cand.EnvoyeeLe), jourSQL(cand.DernierContact), maintenant, maintenant)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	le := c.JourDe(instant)
	if !cand.EnvoyeeLe.IsZero() {
		le = cand.EnvoyeeLe
	}
	if _, err := tx.Exec(`INSERT INTO historique (candidature_id, de, vers, le, cree_le) VALUES (?, NULL, ?, ?, ?)`,
		id, string(cand.Statut), le.String(), maintenant); err != nil {
		return 0, err
	}
	if p != nil {
		if _, err := tx.Exec(`INSERT INTO pistes (candidature_id, siren, adresse, page) VALUES (?, ?, ?, ?)`,
			id, p.Siren, p.Adresse, p.Page); err != nil {
			if strings.Contains(err.Error(), "UNIQUE constraint failed") {
				return 0, ErrDoublon
			}
			return 0, err
		}
	}
	return id, tx.Commit()
}

// adresseLibre rend ErrAdressePrise si une AUTRE candidature que id (0 : une nouvelle) a déjà cette adresse, saisie ou
// trouvée par la recherche.
func adresseLibre(q requeteur, adresse string, id int64) error {
	if adresse == "" {
		return nil
	}
	var prise bool
	err := q.QueryRow(`SELECT EXISTS (SELECT 1 FROM candidatures WHERE adresse = ?1 COLLATE NOCASE AND id <> ?2)
		OR EXISTS (SELECT 1 FROM pistes WHERE adresse = ?1 COLLATE NOCASE AND candidature_id <> ?2)`, adresse, id).Scan(&prise)
	if err == nil && prise {
		return ErrAdressePrise
	}
	return err
}

// Obtenir rend la candidature id, ou ErrIntrouvable.
func (b *Base) Obtenir(id int64) (c.Candidature, error) { return obtenir(b.db, id) }

func obtenir(q requeteur, id int64) (c.Candidature, error) {
	cand, err := scanner(q.QueryRow(`SELECT `+colonnes+` FROM candidatures WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return cand, fmt.Errorf("%w (n°%d)", ErrIntrouvable, id)
	}
	return cand, err
}

// Lister rend toutes les candidatures, de la plus ancienne à la plus récente.
func (b *Base) Lister() ([]c.Candidature, error) {
	lignes, err := b.db.Query(`SELECT ` + colonnes + ` FROM candidatures ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer lignes.Close()
	var cs []c.Candidature
	for lignes.Next() {
		cand, err := scanner(lignes)
		if err != nil {
			return nil, err
		}
		cs = append(cs, cand)
	}
	return cs, lignes.Err()
}

// ChangerStatut fait passer la candidature id au statut vers, le jour le, et l'écrit dans l'historique.
// Tout se fait dans UNE transaction : lire, vérifier le passage (Passer), écrire. Deux changements
// simultanés ne peuvent donc pas partir du même ancien statut. Rend la candidature mise à jour.
func (b *Base) ChangerStatut(id int64, vers c.Statut, le c.Jour) (c.Candidature, error) {
	return b.ChangerStatutHeure(id, vers, le, "")
}

// ErrHeureHorsEntretien : une heure n'a de sens que pour un entretien (V0.3).
var ErrHeureHorsEntretien = errors.New("une heure ne se donne que pour un entretien")

// ChangerStatutHeure fait comme ChangerStatut, avec l'heure d'un entretien (« 14:30 », ou vide). Le jour le
// est alors celui de l'entretien, qui peut être dans le futur.
// Erreurs en plus : une heure mal formée (candidature.LireHeure), ErrHeureHorsEntretien.
func (b *Base) ChangerStatutHeure(id int64, vers c.Statut, le c.Jour, heure string) (c.Candidature, error) {
	if _, err := c.LireHeure(heure); err != nil {
		return c.Candidature{}, err
	}
	if heure != "" && vers != c.Entretien {
		return c.Candidature{}, ErrHeureHorsEntretien
	}
	tx, err := b.db.Begin()
	if err != nil {
		return c.Candidature{}, err
	}
	defer tx.Rollback()
	avant, err := obtenir(tx, id)
	if err != nil {
		return c.Candidature{}, err
	}
	apres, err := avant.Passer(vers, le)
	if err != nil {
		return c.Candidature{}, err
	}
	if err := apres.Valider(); err != nil {
		return c.Candidature{}, err
	}
	maintenant := b.horodatage()
	if _, err := tx.Exec(`UPDATE candidatures SET statut = ?, envoyee_le = ?, dernier_contact_le = ?, modifie_le = ?
		WHERE id = ?`, string(apres.Statut), jourSQL(apres.EnvoyeeLe), jourSQL(apres.DernierContact), maintenant, id); err != nil {
		return c.Candidature{}, err
	}
	if _, err := tx.Exec(`INSERT INTO historique (candidature_id, de, vers, le, heure, cree_le) VALUES (?, ?, ?, ?, ?, ?)`,
		id, string(avant.Statut), string(vers), le.String(), texteOuNULL(heure), maintenant); err != nil {
		return c.Candidature{}, err
	}
	return apres, tx.Commit()
}

// Historique rend les passages de la candidature id, dans l'ordre.
func (b *Base) Historique(id int64) ([]Passage, error) { return historique(b.db, id) }

func historique(q requeteur, id int64) ([]Passage, error) {
	tout, err := lireHistorique(q, `WHERE candidature_id = ?`, id)
	return tout[id], err
}

// HistoriqueComplet rend l'historique de toutes les candidatures, par identifiant, chacun dans l'ordre. Une
// seule requête, pour le bilan et l'accueil (au lieu d'une par candidature).
func (b *Base) HistoriqueComplet() (map[int64][]Passage, error) { return lireHistorique(b.db, "") }

// lireHistorique lit les lignes d'historique qui passent le filtre (une clause WHERE écrite dans le code,
// jamais un texte venu de l'utilisateur : ses valeurs passent par args).
func lireHistorique(q requeteur, filtre string, args ...any) (map[int64][]Passage, error) {
	lignes, err := q.Query(`SELECT candidature_id, de, vers, le, heure FROM historique `+filtre+` ORDER BY id`, args...)
	if err != nil {
		return nil, err
	}
	defer lignes.Close()
	tout := map[int64][]Passage{}
	for lignes.Next() {
		var id int64
		var de, heure sql.NullString
		var vers, le string
		if err := lignes.Scan(&id, &de, &vers, &le, &heure); err != nil {
			return nil, err
		}
		p := Passage{De: c.Statut(de.String), Vers: c.Statut(vers), Heure: heure.String}
		if p.Le, err = c.LireJour(le); err != nil {
			return nil, err
		}
		tout[id] = append(tout[id], p)
	}
	return tout, lignes.Err()
}

// texteOuNULL : un texte vide devient NULL en base (« pas de valeur »).
func texteOuNULL(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// Modifier remplace les champs écrits à la main de la candidature id (entreprise, poste, type, lien, lieu,
// source, notes, adresse) par ceux de saisie. Le statut et les dates ne bougent pas (voir candidature.Modifiee), et
// l'historique non plus. Lire, valider, écrire : une seule transaction. Rend la candidature mise à jour.
func (b *Base) Modifier(id int64, saisie c.Candidature) (c.Candidature, error) {
	tx, err := b.db.Begin()
	if err != nil {
		return c.Candidature{}, err
	}
	defer tx.Rollback()
	avant, err := obtenir(tx, id)
	if err != nil {
		return c.Candidature{}, err
	}
	apres := avant.Modifiee(saisie)
	if err := apres.Valider(); err != nil {
		return c.Candidature{}, err
	}
	if err := adresseLibre(tx, apres.Adresse, id); err != nil {
		return c.Candidature{}, err
	}
	if _, err := tx.Exec(`UPDATE candidatures SET entreprise = ?, poste = ?, type = ?, lien = ?, lieu = ?, source = ?,
		notes = ?, adresse = ?, modifie_le = ? WHERE id = ?`, apres.Entreprise, apres.Poste, string(apres.Type), apres.Lien,
		apres.Lieu, apres.Source, apres.Notes, apres.Adresse, b.horodatage(), id); err != nil {
		return c.Candidature{}, err
	}
	return apres, tx.Commit()
}

// AnnulerDernierPassage défait le dernier changement de statut de la candidature id : la candidature reprend
// son statut et ses dates d'avant (candidature.Annuler), et la dernière ligne de l'historique est effacée.
// Les deux dans une seule transaction : l'historique et la candidature restent d'accord.
// Erreurs : ErrIntrouvable, candidature.ErrRienAAnnuler (il ne reste que la création).
func (b *Base) AnnulerDernierPassage(id int64) (c.Candidature, error) {
	tx, err := b.db.Begin()
	if err != nil {
		return c.Candidature{}, err
	}
	defer tx.Rollback()
	avant, err := obtenir(tx, id)
	if err != nil {
		return c.Candidature{}, err
	}
	hist, err := historique(tx, id)
	if err != nil {
		return c.Candidature{}, err
	}
	apres, err := avant.Annuler(hist)
	if err != nil {
		return c.Candidature{}, err
	}
	if err := apres.Valider(); err != nil {
		return c.Candidature{}, err
	}
	if _, err := tx.Exec(`UPDATE candidatures SET statut = ?, envoyee_le = ?, dernier_contact_le = ?, modifie_le = ?
		WHERE id = ?`, string(apres.Statut), jourSQL(apres.EnvoyeeLe), jourSQL(apres.DernierContact), b.horodatage(), id); err != nil {
		return c.Candidature{}, err
	}
	// La dernière ligne = celle qui a le plus grand id pour cette candidature (les id ne font que croître).
	if _, err := tx.Exec(`DELETE FROM historique WHERE id = (SELECT max(id) FROM historique WHERE candidature_id = ?)`, id); err != nil {
		return c.Candidature{}, err
	}
	// V1.9 : le suivi des mails ne doit pas refaire ce passage d'après les mêmes envois (courriers.go).
	if avant.Statut == c.Envoyee || avant.Statut == c.Relancee {
		if _, err := tx.Exec(`UPDATE candidatures SET suivi_apres = ? WHERE id = ?`, b.Maintenant().UTC().Format(time.RFC3339), id); err != nil {
			return c.Candidature{}, err
		}
	}
	return apres, tx.Commit()
}

// Supprimer efface la candidature id. Son historique et ses pièces partent avec elle (ON DELETE CASCADE).
// Rend les noms rangés des fichiers de ses pièces : SQLite ne touche pas au disque, c'est à l'appelant de les
// effacer (internal/pieces). Les lire et supprimer dans une seule transaction : aucune pièce ajoutée entre les
// deux ne peut être oubliée.
func (b *Base) Supprimer(id int64) ([]string, error) {
	tx, err := b.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	ps, err := piecesDe(tx, id)
	if err != nil {
		return nil, err
	}
	res, err := tx.Exec(`DELETE FROM candidatures WHERE id = ?`, id)
	if err != nil {
		return nil, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return nil, err
	} else if n == 0 {
		return nil, fmt.Errorf("%w (n°%d)", ErrIntrouvable, id)
	}
	var fichiers []string
	for _, p := range ps {
		fichiers = append(fichiers, p.Fichier)
	}
	return fichiers, tx.Commit()
}

// scanneur : une ligne de résultat, seule (*sql.Row) ou dans une liste (*sql.Rows).
type scanneur interface{ Scan(dest ...any) error }

// scanner lit une ligne de candidature. Le type et le statut sont relus par LireType et LireStatut : une
// valeur inconnue (base abîmée) devient une erreur au lieu d'une candidature fausse.
func scanner(s scanneur) (c.Candidature, error) {
	var cand c.Candidature
	var typ, statut string
	var envoyee, contact, reponse sql.NullString
	if err := s.Scan(&cand.ID, &cand.Entreprise, &cand.Poste, &typ, &cand.Lien, &cand.Lieu, &cand.Source,
		&cand.Notes, &cand.Adresse, &statut, &envoyee, &contact, &reponse); err != nil {
		return cand, err
	}
	var err error
	if cand.Type, err = c.LireType(typ); err != nil {
		return cand, err
	}
	if cand.Statut, err = c.LireStatut(statut); err != nil {
		return cand, err
	}
	if cand.EnvoyeeLe, err = jourLu(envoyee); err != nil {
		return cand, err
	}
	if cand.DernierContact, err = jourLu(contact); err != nil {
		return cand, err
	}
	cand.ReponseLe, err = jourLu(reponse)
	return cand, err
}

// jourSQL : un Jour vers la base (NULL s'il est vide). jourLu : l'inverse.
func jourSQL(j c.Jour) any {
	if j.IsZero() {
		return nil
	}
	return j.String()
}

func jourLu(s sql.NullString) (c.Jour, error) {
	if !s.Valid {
		return c.Jour{}, nil
	}
	return c.LireJour(s.String)
}
