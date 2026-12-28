// Modifier une candidature (V0.1) : changer les champs écrits à la main, et défaire le dernier changement
// de statut quand il a été fait par erreur.
// Utilisé par : internal/base (Modifier et AnnulerDernierPassage, dans une transaction), puis les écrans.
//
// Pourquoi pas « modifier le statut » directement ? Le statut et les dates ne bougent que par des passages
// (Passer), et chaque passage laisse une ligne d'historique. Si on pouvait écrire un statut à la main,
// l'historique dirait une chose et la candidature une autre. Pour corriger une erreur, on défait donc le
// dernier passage : la ligne d'historique part, et les dates sont recalculées depuis celles qui restent.
package candidature

import (
	"errors"
	"fmt"
)

// Passage : une ligne de l'historique des statuts. De est vide pour la ligne de création.
type Passage struct {
	De    Statut
	Vers  Statut
	Le    Jour
	Heure string // « 14:30 » pour un entretien (V0.3), vide sinon ; lue par LireHeure
}

// ErrRienAAnnuler : l'historique n'a que la ligne de création. Une création ne se défait pas, elle se
// supprime.
var ErrRienAAnnuler = errors.New("aucun changement de statut à annuler")

// ErrHistoriqueIncoherent : la dernière ligne de l'historique ne mène pas au statut actuel. Ça ne devrait
// jamais arriver (la base écrit les deux dans la même transaction) : on refuse plutôt que de deviner.
var ErrHistoriqueIncoherent = errors.New("l'historique ne correspond pas au statut actuel")

// Modifiee rend une COPIE de la candidature avec les champs écrits à la main pris dans saisie : entreprise,
// poste, type, lien, lieu, source, notes et adresse. L'identifiant, le statut et les dates restent ceux de c, même si
// saisie en contient d'autres (un formulaire trafiqué, par exemple) : ils ne changent que par Passer et
// Annuler, pour que l'historique reste juste. Le résultat n'est pas validé : c'est à l'appelant de le faire.
func (c Candidature) Modifiee(saisie Candidature) Candidature {
	c.Entreprise, c.Poste, c.Type = saisie.Entreprise, saisie.Poste, saisie.Type
	c.Lien, c.Lieu, c.Source, c.Notes, c.Adresse = saisie.Lien, saisie.Lieu, saisie.Source, saisie.Notes, saisie.Adresse
	return c
}

// Annuler rend une COPIE de la candidature telle qu'elle était avant son dernier passage.
// historique : toutes ses lignes, dans l'ordre, la création d'abord ; la dernière est celle qu'on défait.
// C'est l'inverse de Passer :
//   - le statut redevient celui d'avant (De) ;
//   - défaire l'envoi efface les deux dates ;
//   - défaire une relance remet le dernier contact au jour du contact précédent : la relance d'avant, ou
//     sinon l'envoi ;
//   - défaire un entretien, un refus ou un accepté ne touche pas aux dates (Passer n'y avait pas touché).
//
// Erreurs : ErrRienAAnnuler (il ne reste que la création), ErrHistoriqueIncoherent.
func (c Candidature) Annuler(historique []Passage) (Candidature, error) {
	if len(historique) < 2 {
		return c, ErrRienAAnnuler
	}
	dernier := historique[len(historique)-1]
	if dernier.Vers != c.Statut || dernier.De == "" {
		return c, fmt.Errorf("%w (dernière ligne : %s, statut : %s)", ErrHistoriqueIncoherent, dernier.Vers, c.Statut)
	}
	c.Statut = dernier.De
	switch dernier.Vers {
	case Envoyee:
		c.EnvoyeeLe, c.DernierContact = Jour{}, Jour{}
	case Relancee:
		c.DernierContact = contactAvant(historique[:len(historique)-1], c.EnvoyeeLe)
	}
	return c, nil
}

// contactAvant cherche, en partant de la fin, la dernière ligne qui a été un contact de Piotr (un envoi ou
// une relance) et rend son jour. Sans aucune, rend parDefaut (le jour de l'envoi).
// La ligne de création compte aussi : une candidature créée « déjà envoyée » a pour ligne de création
// (vide → envoyée, le jour de l'envoi). C'est internal/base qui l'écrit ainsi.
func contactAvant(lignes []Passage, parDefaut Jour) Jour {
	for i := len(lignes) - 1; i >= 0; i-- {
		if v := lignes[i].Vers; v == Envoyee || v == Relancee {
			return lignes[i].Le
		}
	}
	return parDefaut
}
