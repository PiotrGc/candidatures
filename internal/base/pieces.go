// Les pièces jointes en base : leur nom rangé sur le disque, leur nom d'origine, leur sorte, leur type et
// leur taille. Une pièce se lit et se retire toujours AVEC l'identifiant de sa candidature : l'adresse
// /candidatures/1/pieces/7 ne peut pas servir la pièce 7 si elle appartient à la candidature 2.
// Utilisé par : internal/web (la fiche, l'envoi, le téléchargement, le retrait).
// Ne touche pas au disque : c'est internal/pieces qui range et efface les fichiers.
package base

import (
	"database/sql"
	"errors"
	"fmt"

	"github.com/PiotrGc/candidatures/internal/pieces"
)

// Piece : une pièce jointe d'une candidature.
type Piece struct {
	ID            int64
	CandidatureID int64
	Sorte         pieces.Sorte
	Nom           string // le nom d'origine, nettoyé (pieces.NomAffiche) : pour l'affichage seulement
	Fichier       string // le nom rangé sur le disque (pieces.Ranger)
	Type          pieces.Type
	Taille        int64 // en octets
}

// AjouterPiece enregistre une pièce de la candidature candidatureID. Rend son identifiant.
// Erreur ErrIntrouvable si la candidature n'existe pas.
func (b *Base) AjouterPiece(candidatureID int64, p Piece) (int64, error) {
	tx, err := b.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if _, err := obtenir(tx, candidatureID); err != nil {
		return 0, err
	}
	res, err := tx.Exec(`INSERT INTO pieces (candidature_id, sorte, nom, fichier, type, taille, cree_le)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, candidatureID, string(p.Sorte), p.Nom, p.Fichier, string(p.Type), p.Taille, b.horodatage())
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

const colonnesPiece = `id, candidature_id, sorte, nom, fichier, type, taille`

// Pieces rend les pièces de la candidature, rangées par sorte (CV, lettre, offre, autre) puis par ordre d'ajout.
func (b *Base) Pieces(candidatureID int64) ([]Piece, error) { return piecesDe(b.db, candidatureID) }

func piecesDe(q requeteur, candidatureID int64) ([]Piece, error) {
	lignes, err := q.Query(`SELECT `+colonnesPiece+` FROM pieces WHERE candidature_id = ?
		ORDER BY CASE sorte WHEN 'cv' THEN 1 WHEN 'lettre' THEN 2 WHEN 'offre' THEN 3 ELSE 4 END, id`, candidatureID)
	if err != nil {
		return nil, err
	}
	defer lignes.Close()
	var ps []Piece
	for lignes.Next() {
		p, err := scannerPiece(lignes)
		if err != nil {
			return nil, err
		}
		ps = append(ps, p)
	}
	return ps, lignes.Err()
}

// Piece rend la pièce pieceID de la candidature candidatureID, ou ErrIntrouvable (y compris si la pièce
// existe mais appartient à une autre candidature).
func (b *Base) Piece(candidatureID, pieceID int64) (Piece, error) {
	p, err := scannerPiece(b.db.QueryRow(`SELECT `+colonnesPiece+` FROM pieces WHERE id = ? AND candidature_id = ?`,
		pieceID, candidatureID))
	if errors.Is(err, sql.ErrNoRows) {
		return p, fmt.Errorf("%w (pièce n°%d)", ErrIntrouvable, pieceID)
	}
	return p, err
}

// RetirerPiece efface la ligne de la pièce et rend le nom de son fichier, que l'appelant efface du disque.
// Erreur ErrIntrouvable si la pièce n'est pas à cette candidature.
func (b *Base) RetirerPiece(candidatureID, pieceID int64) (string, error) {
	var fichier string
	err := b.db.QueryRow(`DELETE FROM pieces WHERE id = ? AND candidature_id = ? RETURNING fichier`,
		pieceID, candidatureID).Scan(&fichier)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("%w (pièce n°%d)", ErrIntrouvable, pieceID)
	}
	return fichier, err
}

// scannerPiece lit une ligne de pièce. La sorte et le type sont relus par leurs fonctions : une valeur
// inconnue (base abîmée) devient une erreur.
func scannerPiece(s scanneur) (Piece, error) {
	var p Piece
	var sorte, typ string
	if err := s.Scan(&p.ID, &p.CandidatureID, &sorte, &p.Nom, &p.Fichier, &typ, &p.Taille); err != nil {
		return p, err
	}
	var err error
	if p.Sorte, err = pieces.LireSorte(sorte); err != nil {
		return p, err
	}
	p.Type, err = pieces.LireType(typ)
	return p, err
}
