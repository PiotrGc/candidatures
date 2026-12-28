// L'export complet des données (V0.4), et sa restauration dans une base vide. Les données de Piotr ne sont
// jamais enfermées dans l'app : l'export garde chaque ligne telle qu'en base, identifiants et horodatages
// compris, pour qu'une restauration redonne exactement la même chose.
// Utilisé par : internal/web (reglages.go), pour /export.json, /export.csv et la restauration.
//
// Ce qui n'y est pas : le CONTENU des pièces jointes (des fichiers jusqu'à 10 Mo, sur le disque) ; l'export
// en garde la liste. Les fichiers sont sauvés avec le volume (sauvegarde du homelab, V0.6). Ni les sessions,
// ni les réglages d'apparence.
package base

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	c "github.com/PiotrGc/candidatures/internal/candidature"
	"github.com/PiotrGc/candidatures/internal/pieces"
)

// FormatExport et VersionExport : la signature d'un export. Une restauration refuse tout autre fichier.
// La version change quand le format change : 2 depuis la V1.1 (les pistes), 3 depuis la V1.11 (l'adresse d'une
// candidature). Une restauration accepte aussi les versions 1, qui n'a pas de pistes, et 2.
const (
	FormatExport  = "candidatures"
	VersionExport = 3
)

// Export : toutes les données. Un *string vaut null en JSON quand la colonne est NULL en base.
type Export struct {
	Format       string             `json:"format"`
	Version      int                `json:"version"`
	ExporteLe    string             `json:"exporte_le"`
	Candidatures []LigneCandidature `json:"candidatures"`
	Historique   []LigneHistorique  `json:"historique"`
	Pieces       []LignePiece       `json:"pieces"`
	Pistes       []LigneDePiste     `json:"pistes,omitempty"` // V1.1 (version 2)
}

// LigneDePiste : une ligne de la table pistes (V1.1).
type LigneDePiste struct {
	CandidatureID int64   `json:"candidature_id"`
	Siren         string  `json:"siren"`
	Adresse       string  `json:"adresse"`
	Page          string  `json:"page"`
	BrouillonLe   *string `json:"brouillon_le"`
}

// LigneCandidature : une ligne de la table candidatures.
type LigneCandidature struct {
	ID               int64   `json:"id"`
	Entreprise       string  `json:"entreprise"`
	Poste            string  `json:"poste"`
	Type             string  `json:"type"`
	Lien             string  `json:"lien"`
	Lieu             string  `json:"lieu"`
	Source           string  `json:"source"`
	Notes            string  `json:"notes"`
	Adresse          string  `json:"adresse,omitempty"` // V1.11 (version 3)
	Statut           string  `json:"statut"`
	EnvoyeeLe        *string `json:"envoyee_le"`
	DernierContactLe *string `json:"dernier_contact_le"`
	CreeLe           string  `json:"cree_le"`
	ModifieLe        string  `json:"modifie_le"`
}

// LigneHistorique : une ligne de la table historique.
type LigneHistorique struct {
	ID            int64   `json:"id"`
	CandidatureID int64   `json:"candidature_id"`
	De            *string `json:"de"`
	Vers          string  `json:"vers"`
	Le            string  `json:"le"`
	Heure         *string `json:"heure"`
	CreeLe        string  `json:"cree_le"`
}

// LignePiece : une ligne de la table pieces (sans le contenu du fichier).
type LignePiece struct {
	ID            int64  `json:"id"`
	CandidatureID int64  `json:"candidature_id"`
	Sorte         string `json:"sorte"`
	Nom           string `json:"nom"`
	Fichier       string `json:"fichier"`
	Type          string `json:"type"`
	Taille        int64  `json:"taille"`
	CreeLe        string `json:"cree_le"`
}

// Exporter lit toutes les données, dans une seule transaction : les trois tables sont lues au même instant,
// sans écriture possible entre deux lectures.
func (b *Base) Exporter() (Export, error) {
	e := Export{Format: FormatExport, Version: VersionExport, ExporteLe: b.horodatage(),
		Candidatures: []LigneCandidature{}, Historique: []LigneHistorique{}, Pieces: []LignePiece{}, Pistes: []LigneDePiste{}}
	tx, err := b.db.Begin()
	if err != nil {
		return e, err
	}
	defer tx.Rollback() // une lecture seule : rien à valider
	err = lireLignes(tx, `SELECT id, entreprise, poste, type, lien, lieu, source, notes, adresse, statut, envoyee_le,
		dernier_contact_le, cree_le, modifie_le FROM candidatures ORDER BY id`, func(s scanneur) error {
		var l LigneCandidature
		err := s.Scan(&l.ID, &l.Entreprise, &l.Poste, &l.Type, &l.Lien, &l.Lieu, &l.Source, &l.Notes, &l.Adresse, &l.Statut,
			&l.EnvoyeeLe, &l.DernierContactLe, &l.CreeLe, &l.ModifieLe)
		e.Candidatures = append(e.Candidatures, l)
		return err
	})
	if err != nil {
		return e, err
	}
	err = lireLignes(tx, `SELECT id, candidature_id, de, vers, le, heure, cree_le FROM historique ORDER BY id`,
		func(s scanneur) error {
			var l LigneHistorique
			err := s.Scan(&l.ID, &l.CandidatureID, &l.De, &l.Vers, &l.Le, &l.Heure, &l.CreeLe)
			e.Historique = append(e.Historique, l)
			return err
		})
	if err != nil {
		return e, err
	}
	err = lireLignes(tx, `SELECT id, candidature_id, sorte, nom, fichier, type, taille, cree_le FROM pieces ORDER BY id`,
		func(s scanneur) error {
			var l LignePiece
			err := s.Scan(&l.ID, &l.CandidatureID, &l.Sorte, &l.Nom, &l.Fichier, &l.Type, &l.Taille, &l.CreeLe)
			e.Pieces = append(e.Pieces, l)
			return err
		})
	if err != nil {
		return e, err
	}
	err = lireLignes(tx, `SELECT candidature_id, siren, adresse, page, brouillon_le FROM pistes ORDER BY candidature_id`,
		func(s scanneur) error {
			var l LigneDePiste
			err := s.Scan(&l.CandidatureID, &l.Siren, &l.Adresse, &l.Page, &l.BrouillonLe)
			e.Pistes = append(e.Pistes, l)
			return err
		})
	return e, err
}

// lireLignes passe chaque ligne du résultat de la requête à lire.
func lireLignes(tx *sql.Tx, requete string, lire func(scanneur) error) error {
	lignes, err := tx.Query(requete)
	if err != nil {
		return err
	}
	defer lignes.Close()
	for lignes.Next() {
		if err := lire(lignes); err != nil {
			return err
		}
	}
	return lignes.Err()
}

// Les refus d'une restauration.
var (
	ErrPasUnExport = errors.New("ce fichier n'est pas un export de l'app Candidatures (version 1 à 3)")
	ErrBaseNonVide = errors.New("l'app contient déjà des candidatures : une restauration ne se fait que dans une app vide")
)

// Restaurer remet les données d'un export dans la base, qui doit être vide : une restauration ne mélange
// jamais deux jeux de données. Tout ou rien, dans une seule transaction.
// Chaque valeur est vérifiée deux fois : par les CHECK et les clés étrangères de la base, puis par les règles
// de l'app (Valider, les dates, les statuts), après écriture et avant validation. Une seule ligne fausse
// annule tout.
// fichierPresent dit si le fichier d'une pièce est sur le disque : une pièce dont le fichier manque n'est pas
// restaurée (elle mènerait à un téléchargement impossible). Rend le nombre de candidatures restaurées et
// les noms des pièces laissées de côté, pour que Piotr sache lesquelles joindre de nouveau.
func (b *Base) Restaurer(e Export, fichierPresent func(fichier string) bool) (candidatures int, piecesSansFichier []string, err error) {
	if e.Format != FormatExport || e.Version < 1 || e.Version > VersionExport || (e.Version == 1 && len(e.Pistes) > 0) {
		return 0, nil, ErrPasUnExport
	}
	tx, err := b.db.Begin()
	if err != nil {
		return 0, nil, err
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRow(`SELECT count(*) FROM candidatures`).Scan(&n); err != nil {
		return 0, nil, err
	}
	if n > 0 {
		return 0, nil, ErrBaseNonVide
	}
	for _, l := range e.Candidatures {
		// Un identifiant 0 ou négatif passerait la base, mais l'app ne sait pas l'ouvrir (lireID) : refusé.
		if l.ID < 1 {
			return 0, nil, fmt.Errorf("candidature : identifiant %d invalide", l.ID)
		}
		if err := verifierHorodatages(l.CreeLe, l.ModifieLe); err != nil {
			return 0, nil, fmt.Errorf("candidature n°%d : %w", l.ID, err)
		}
		if _, err := tx.Exec(`INSERT INTO candidatures (id, entreprise, poste, type, lien, lieu, source, notes,
			adresse, statut, envoyee_le, dernier_contact_le, cree_le, modifie_le) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			l.ID, l.Entreprise, l.Poste, l.Type, l.Lien, l.Lieu, l.Source, l.Notes, l.Adresse, l.Statut, l.EnvoyeeLe,
			l.DernierContactLe, l.CreeLe, l.ModifieLe); err != nil {
			return 0, nil, fmt.Errorf("candidature n°%d : %w", l.ID, err)
		}
	}
	for _, l := range e.Historique {
		if l.ID < 1 {
			return 0, nil, fmt.Errorf("historique : identifiant %d invalide", l.ID)
		}
		if err := verifierPassage(l); err != nil {
			return 0, nil, fmt.Errorf("historique n°%d : %w", l.ID, err)
		}
		if _, err := tx.Exec(`INSERT INTO historique (id, candidature_id, de, vers, le, heure, cree_le)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, l.ID, l.CandidatureID, l.De, l.Vers, l.Le, l.Heure, l.CreeLe); err != nil {
			return 0, nil, fmt.Errorf("historique n°%d : %w", l.ID, err)
		}
	}
	for _, l := range e.Pieces {
		if l.ID < 1 {
			return 0, nil, fmt.Errorf("pièce : identifiant %d invalide", l.ID)
		}
		if err := verifierPiece(l); err != nil {
			return 0, nil, fmt.Errorf("pièce n°%d : %w", l.ID, err)
		}
		if !fichierPresent(l.Fichier) {
			piecesSansFichier = append(piecesSansFichier, l.Nom)
			continue
		}
		if _, err := tx.Exec(`INSERT INTO pieces (id, candidature_id, sorte, nom, fichier, type, taille, cree_le)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, l.ID, l.CandidatureID, l.Sorte, l.Nom, l.Fichier, l.Type, l.Taille,
			l.CreeLe); err != nil {
			return 0, nil, fmt.Errorf("pièce n°%d : %w", l.ID, err)
		}
	}
	for _, l := range e.Pistes {
		if l.CandidatureID < 1 {
			return 0, nil, fmt.Errorf("piste : candidature %d invalide", l.CandidatureID)
		}
		if l.BrouillonLe != nil {
			if _, err := c.LireJour(*l.BrouillonLe); err != nil {
				return 0, nil, fmt.Errorf("piste de la candidature n°%d : %w", l.CandidatureID, err)
			}
		}
		// Les CHECK de la table vérifient le SIREN (9 chiffres), l'adresse et la page (https).
		if _, err := tx.Exec(`INSERT INTO pistes (candidature_id, siren, adresse, page, brouillon_le) VALUES (?, ?, ?, ?, ?)`,
			l.CandidatureID, l.Siren, l.Adresse, l.Page, l.BrouillonLe); err != nil {
			return 0, nil, fmt.Errorf("piste de la candidature n°%d : %w", l.CandidatureID, err)
		}
	}
	// L'historique de chaque candidature, relu comme l'app le lit : il existe, et son dernier passage mène à
	// son statut. Sinon Annuler et l'accueil, qui s'appuient sur lui, se tromperaient.
	hist, err := lireHistorique(tx, "")
	if err != nil {
		return 0, nil, err
	}
	// Les candidatures relues comme l'app les lit : type, statut et dates relus, puis les règles de Valider.
	lignes, err := tx.Query(`SELECT ` + colonnes + ` FROM candidatures`)
	if err != nil {
		return 0, nil, err
	}
	defer lignes.Close()
	for lignes.Next() {
		cand, err := scanner(lignes)
		if err == nil {
			err = cand.Valider()
		}
		if h := hist[cand.ID]; err == nil && (len(h) == 0 || h[len(h)-1].Vers != cand.Statut) {
			err = errors.New("l'historique ne mène pas à son statut")
		}
		if err != nil {
			return 0, nil, fmt.Errorf("candidature n°%d : %w", cand.ID, err)
		}
	}
	if err := lignes.Err(); err != nil {
		return 0, nil, err
	}
	if err := tx.Commit(); err != nil {
		return 0, nil, err
	}
	return len(e.Candidatures), piecesSansFichier, nil
}

// verifierHorodatages : des instants RFC 3339, comme ceux qu'écrit l'app.
func verifierHorodatages(hs ...string) error {
	for _, h := range hs {
		if _, err := time.Parse(time.RFC3339Nano, h); err != nil {
			return errors.New("horodatage invalide") // sans la valeur : elle peut faire des Mo
		}
	}
	return nil
}

// verifierPassage : des statuts connus, un vrai jour, une heure HH:MM pour un entretien seulement.
func verifierPassage(l LigneHistorique) error {
	if l.De != nil {
		if _, err := c.LireStatut(*l.De); err != nil {
			return err
		}
	}
	vers, err := c.LireStatut(l.Vers)
	if err != nil {
		return err
	}
	if _, err := c.LireJour(l.Le); err != nil {
		return err
	}
	if l.Heure != nil {
		if vers != c.Entretien {
			return ErrHeureHorsEntretien
		}
		if _, err := c.LireHeure(*l.Heure); err != nil {
			return err
		}
	}
	return verifierHorodatages(l.CreeLe)
}

// verifierPiece : une sorte et un nom rangé que l'app connaît (le type et la taille : les CHECK de la base). Le nom rangé est vérifié avant
// toute question au disque : il ne peut pas désigner un fichier hors du dossier.
func verifierPiece(l LignePiece) error {
	if _, err := pieces.LireSorte(l.Sorte); err != nil {
		return err
	}
	if !pieces.NomRangeValide(l.Fichier) {
		return pieces.ErrNomRange
	}
	return verifierHorodatages(l.CreeLe)
}
