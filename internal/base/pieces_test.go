// Tests des pièces jointes en base : ajout, liste rangée par sorte, une pièce ne se lit que par sa
// candidature, retrait, et la suppression d'une candidature qui rend les fichiers à effacer.
package base

import (
	"errors"
	"strings"
	"testing"

	"github.com/PiotrGc/candidatures/internal/pieces"
)

// range26 : un nom rangé fictif, de la forme de ceux que tire pieces.Ranger (26 caractères de A-Z et 2-7).
func range26(lettre string) string { return strings.Repeat(lettre, 26) }

func piece(sorte pieces.Sorte, nom, fichier string) Piece {
	return Piece{Sorte: sorte, Nom: nom, Fichier: fichier, Type: pieces.PDF, Taille: 1234}
}

func TestPieces(t *testing.T) {
	b, _ := nouvelle(t)
	id, _ := b.Creer(brouillon("Atelier Nord"))
	autre, _ := b.Creer(brouillon("Kestrel"))
	for _, p := range []Piece{piece(pieces.Offre, "offre.pdf", range26("A")), piece(pieces.CV, "cv.pdf", range26("B")),
		piece(pieces.Autre, "notes.pdf", range26("C")), piece(pieces.CV, "cv-v2.pdf", range26("D"))} {
		if _, err := b.AjouterPiece(id, p); err != nil {
			t.Fatal(err)
		}
	}
	liste, err := b.Pieces(id)
	if err != nil {
		t.Fatal(err)
	}
	var ordre []string
	for _, p := range liste {
		ordre = append(ordre, p.Nom)
	}
	// Rangées par sorte (CV, lettre, offre, autre), puis dans l'ordre d'ajout.
	if strings.Join(ordre, ",") != "cv.pdf,cv-v2.pdf,offre.pdf,notes.pdf" {
		t.Errorf("ordre %v", ordre)
	}
	p := liste[0]
	if p.CandidatureID != id || p.Fichier != range26("B") || p.Type != pieces.PDF || p.Taille != 1234 || p.ID == 0 {
		t.Errorf("pièce relue : %+v", p)
	}

	// Une pièce ne se lit et ne se retire que par SA candidature.
	if _, err := b.Piece(autre, p.ID); !errors.Is(err, ErrIntrouvable) {
		t.Errorf("pièce lue par une autre candidature : %v", err)
	}
	if _, err := b.RetirerPiece(autre, p.ID); !errors.Is(err, ErrIntrouvable) {
		t.Errorf("pièce retirée par une autre candidature : %v", err)
	}
	if relue, err := b.Piece(id, p.ID); err != nil || relue != p {
		t.Errorf("Piece : %+v, %v", relue, err)
	}

	fichier, err := b.RetirerPiece(id, p.ID)
	if err != nil || fichier != range26("B") {
		t.Errorf("RetirerPiece : %q, %v", fichier, err)
	}
	if liste, _ := b.Pieces(id); len(liste) != 3 {
		t.Errorf("%d pièces après un retrait, attendu 3", len(liste))
	}

	// Supprimer la candidature rend les fichiers de ses pièces, pour que l'appelant les efface du disque.
	fichiers, err := b.Supprimer(id)
	if err != nil || strings.Join(fichiers, ",") != range26("D")+","+range26("A")+","+range26("C") {
		t.Errorf("Supprimer : %v, %v", fichiers, err)
	}
	var n int
	b.db.QueryRow("SELECT count(*) FROM pieces").Scan(&n)
	if n != 0 {
		t.Errorf("%d pièces restées en base", n)
	}
	if _, err := b.AjouterPiece(id, piece(pieces.CV, "cv.pdf", range26("E"))); !errors.Is(err, ErrIntrouvable) {
		t.Errorf("pièce ajoutée à une candidature supprimée : %v", err)
	}
}

// La base refuse elle-même une pièce mal formée, même si un jour du code oublie de vérifier.
func TestPiecesContraintes(t *testing.T) {
	b, _ := nouvelle(t)
	id, _ := b.Creer(brouillon("Atelier Nord"))
	for nom, p := range map[string]Piece{
		"nom rangé qui sort du dossier": piece(pieces.CV, "cv.pdf", "../../etc/passwd"),
		"nom rangé en minuscules":       piece(pieces.CV, "cv.pdf", strings.Repeat("a", 26)),
		"sorte inconnue":                piece("photo", "cv.pdf", range26("F")),
		"type inconnu":                  {Sorte: pieces.CV, Nom: "cv.exe", Fichier: range26("G"), Type: "exe", Taille: 1},
		"taille de 11 Mo":               {Sorte: pieces.CV, Nom: "cv.pdf", Fichier: range26("H"), Type: pieces.PDF, Taille: 11 << 20},
		"nom vide":                      piece(pieces.CV, "", range26("I")),
	} {
		if _, err := b.AjouterPiece(id, p); err == nil {
			t.Errorf("%s : accepté", nom)
		}
	}
	// Deux pièces ne partagent jamais le même fichier.
	b.AjouterPiece(id, piece(pieces.CV, "a.pdf", range26("J")))
	if _, err := b.AjouterPiece(id, piece(pieces.CV, "b.pdf", range26("J"))); err == nil {
		t.Error("deux pièces sur le même fichier")
	}
}
