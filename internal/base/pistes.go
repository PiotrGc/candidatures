// Les pistes (V1.1) : les candidatures créées par la recherche d'entreprises, avec leur SIREN, l'adresse
// trouvée et la page où elle l'a été ; le jour où leur brouillon a été rangé dans Gmail ; et le modèle de
// mail (objet, corps, CV, plafond du jour) réglé par Piotr.
// Utilisé par : internal/web (la recherche, la page des pistes, la fiche, les réglages).
package base

import (
	"database/sql"
	"errors"

	c "github.com/PiotrGc/candidatures/internal/candidature"
)

// ErrDoublon : une piste existe déjà pour cette entreprise (SIREN) ou cette adresse.
var ErrDoublon = errors.New("déjà une piste pour cette entreprise ou cette adresse")

// Piste : ce que la recherche a trouvé pour une candidature.
type Piste struct {
	CandidatureID int64
	Siren         string
	Adresse       string // l'adresse générique de l'entreprise (recrutement, contact)
	Page          string // la page où elle a été trouvée
	BrouillonLe   c.Jour // vide : le brouillon n'a pas encore été rangé
}

// AjouterPiste crée la candidature et sa piste, ensemble. ErrDoublon si le SIREN ou l'adresse sont déjà là.
func (b *Base) AjouterPiste(cand c.Candidature, p Piste) (int64, error) { return b.creer(cand, &p) }

// SirenConnu : une piste existe-t-elle déjà pour ce SIREN ? (Pour ne pas relire le site d'une entreprise
// déjà trouvée.)
func (b *Base) SirenConnu(siren string) (bool, error) {
	var n int
	err := b.db.QueryRow(`SELECT count(*) FROM pistes WHERE siren = ?`, siren).Scan(&n)
	return n > 0, err
}

// PisteDe : la piste de la candidature id, et false si elle n'en a pas (une candidature saisie à la main).
func (b *Base) PisteDe(id int64) (Piste, bool, error) {
	p, err := scannerPiste2(b.db.QueryRow(`SELECT candidature_id, siren, adresse, page, brouillon_le FROM pistes WHERE candidature_id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Piste{}, false, nil
	}
	return p, err == nil, err
}

// PistesSansBrouillon : au plus n pistes encore « à envoyer » dont le brouillon n'a pas été rangé, les plus
// anciennes d'abord.
func (b *Base) PistesSansBrouillon(n int) ([]Piste, error) {
	lignes, err := b.db.Query(`SELECT p.candidature_id, p.siren, p.adresse, p.page, p.brouillon_le FROM pistes p
		JOIN candidatures c ON c.id = p.candidature_id
		WHERE p.brouillon_le IS NULL AND c.statut = 'a_envoyer' ORDER BY p.candidature_id LIMIT ?`, n)
	if err != nil {
		return nil, err
	}
	defer lignes.Close()
	var ps []Piste
	for lignes.Next() {
		p, err := scannerPiste2(lignes)
		if err != nil {
			return nil, err
		}
		ps = append(ps, p)
	}
	return ps, lignes.Err()
}

// CompterPistes : les pistes « à envoyer » sans brouillon, et les brouillons rangés le jour j.
func (b *Base) CompterPistes(j c.Jour) (sansBrouillon, brouillonsDuJour int, err error) {
	err = b.db.QueryRow(`SELECT
		(SELECT count(*) FROM pistes p JOIN candidatures c ON c.id = p.candidature_id WHERE p.brouillon_le IS NULL AND c.statut = 'a_envoyer'),
		(SELECT count(*) FROM pistes WHERE brouillon_le = ?)`, j.String()).Scan(&sansBrouillon, &brouillonsDuJour)
	return
}

// MarquerBrouillon note que le brouillon de la candidature id a été rangé le jour j.
func (b *Base) MarquerBrouillon(id int64, j c.Jour) error {
	res, err := b.db.Exec(`UPDATE pistes SET brouillon_le = ? WHERE candidature_id = ?`, j.String(), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrIntrouvable
	}
	return nil
}

// scannerPiste2 lit une ligne de la table pistes (scannerPiste, lui, lit une pièce jointe).
func scannerPiste2(s scanneur) (Piste, error) {
	var p Piste
	var le sql.NullString
	if err := s.Scan(&p.CandidatureID, &p.Siren, &p.Adresse, &p.Page, &le); err != nil {
		return p, err
	}
	var err error
	p.BrouillonLe, err = jourLu(le)
	return p, err
}

// Modele : le modèle de mail. CVFichier : le nom rangé du CV (pieces.Ranger), vide s'il n'y en a pas.
type Modele struct {
	Objet, Corps     string
	Plafond          int // brouillons par jour, de 1 à 30
	CVFichier, CVNom string
}

// LireModele rend le modèle de mail.
func (b *Base) LireModele() (Modele, error) {
	var m Modele
	var fichier sql.NullString
	err := b.db.QueryRow(`SELECT modele_objet, modele_corps, plafond_brouillons, cv_fichier, cv_nom FROM reglages WHERE id = 1`).
		Scan(&m.Objet, &m.Corps, &m.Plafond, &fichier, &m.CVNom)
	m.CVFichier = fichier.String
	return m, err
}

// EnregistrerTexte remplace l'objet, le corps et le plafond (les CHECK de la table vérifient les tailles et
// le plafond).
func (b *Base) EnregistrerTexte(objet, corps string, plafond int) error {
	_, err := b.db.Exec(`UPDATE reglages SET modele_objet = ?, modele_corps = ?, plafond_brouillons = ? WHERE id = 1`, objet, corps, plafond)
	return err
}

// RemplacerCV enregistre le nouveau CV et rend le nom rangé de l'ancien (vide s'il n'y en avait pas), que
// l'appelant efface du disque.
func (b *Base) RemplacerCV(fichier, nom string) (ancien string, err error) {
	tx, err := b.db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var a sql.NullString
	if err := tx.QueryRow(`SELECT cv_fichier FROM reglages WHERE id = 1`).Scan(&a); err != nil {
		return "", err
	}
	if _, err := tx.Exec(`UPDATE reglages SET cv_fichier = ?, cv_nom = ? WHERE id = 1`, fichier, nom); err != nil {
		return "", err
	}
	return a.String, tx.Commit()
}
