// Le formulaire d'une candidature (ajouter et modifier) : le lire dans la requête, le transformer en
// candidature validée, et le préparer pour la fenêtre (feuille.html) avec ce que Piotr avait tapé.
// Utilisé par : pages.go. Les règles elles-mêmes sont dans internal/candidature (Valider) : ici, on ne
// fait que lire les champs et traduire les erreurs pour l'écran.
package web

import (
	"errors"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	c "github.com/PiotrGc/candidatures/internal/candidature"
)

// formulaire : les champs tels qu'ils arrivent, en texte. On les garde tels quels pour les réafficher
// quand une erreur renvoie le formulaire : Piotr ne retape rien.
type formulaire struct {
	Entreprise, Poste, Type, Lien, Lieu, Source, Notes, Adresse string
	Etat                                                        string // création seulement : « a_envoyer » ou « envoyee »
	EnvoyeeLe                                                   string // création seulement : AAAA-MM-JJ, si Etat = envoyee
}

// lireFormulaire lit les champs du formulaire envoyé (déjà analysé par lirePost). Les espaces autour des
// champs d'une ligne sont retirés ; dans les notes, les fins de ligne Windows (\r\n, celles qu'envoient les
// navigateurs) deviennent de simples \n.
func lireFormulaire(r *http.Request) formulaire {
	v := func(nom string) string { return strings.TrimSpace(r.PostFormValue(nom)) }
	return formulaire{
		Entreprise: v("entreprise"), Poste: v("poste"), Type: v("type"), Lien: v("lien"), Lieu: v("lieu"),
		Source: v("source"), Adresse: strings.ToLower(v("adresse")), Etat: v("etat"), EnvoyeeLe: v("envoyee_le"),
		Notes: strings.TrimRight(strings.ReplaceAll(r.PostFormValue("notes"), "\r\n", "\n"), " \n\t"),
	}
}

// depuisCandidature remplit le formulaire avec une candidature existante (pour la modifier).
func depuisCandidature(cand c.Candidature) formulaire {
	return formulaire{Entreprise: cand.Entreprise, Poste: cand.Poste, Type: string(cand.Type), Lien: cand.Lien,
		Lieu: cand.Lieu, Source: cand.Source, Notes: cand.Notes, Adresse: cand.Adresse}
}

// errTypeManquant : aucun type coché (le formulaire en coche toujours un, sauf requête trafiquée).
var errTypeManquant = errors.New("choisis un type : stage, alternance ou emploi")

// champs rend les champs écrits à la main, sans statut ni dates. Seule erreur possible ici : le type.
func (f formulaire) champs() (c.Candidature, error) {
	typ, err := c.LireType(f.Type)
	if err != nil {
		return c.Candidature{}, errTypeManquant
	}
	return c.Candidature{Entreprise: f.Entreprise, Poste: f.Poste, Type: typ, Lien: f.Lien, Lieu: f.Lieu,
		Source: f.Source, Notes: f.Notes, Adresse: f.Adresse}, nil
}

// creation rend la nouvelle candidature, validée : à envoyer, ou déjà envoyée le jour choisi.
func (f formulaire) creation() (c.Candidature, error) {
	cand, err := f.champs()
	if err != nil {
		return cand, err
	}
	switch f.Etat {
	case string(c.AEnvoyer):
		cand.Statut = c.AEnvoyer
	case string(c.Envoyee):
		le, err := c.LireJour(f.EnvoyeeLe)
		if err != nil {
			return cand, errors.New("donne la date d'envoi (jour, mois, année)")
		}
		cand.Statut, cand.EnvoyeeLe, cand.DernierContact = c.Envoyee, le, le
	default:
		return cand, errors.New("dis si la candidature est à envoyer ou déjà envoyée")
	}
	return cand, cand.Valider()
}

// choix : une option d'un groupe de boutons radio (le type, l'état).
type choix struct {
	Valeur, Libelle string
	Coche           bool
}

// feuille : les données de la fenêtre d'ajout ou de modification (gabarits/feuille.html).
type feuille struct {
	Titre    string // « Nouvelle candidature » ou « Modifier »
	Action   string // l'adresse où le formulaire est envoyé
	Retour   string // l'adresse du bouton Annuler (et de la touche Échap)
	Erreur   string
	Valeurs  formulaire
	Types    []choix
	Creation bool    // la création demande en plus l'état (à envoyer, déjà envoyée)
	Etats    []choix // création seulement
	Piste    bool    // une piste a déjà son adresse, trouvée par la recherche : le champ ne s'affiche pas
}

// libellesTypes : le nom affiché de chaque type.
var libellesTypes = map[c.Type]string{c.Stage: "Stage", c.Alternance: "Alternance", c.Emploi: "Emploi"}

// nouvelleFeuille prépare la fenêtre avec les valeurs f. Si aucun type n'est choisi, « Alternance » est coché :
// c'est la recherche principale de Piotr (priorité n°1 de son année).
func nouvelleFeuille(titre, action, retour string, f formulaire, creation bool) *feuille {
	if f.Type == "" {
		f.Type = string(c.Alternance)
	}
	fe := &feuille{Titre: titre, Action: action, Retour: retour, Valeurs: f, Creation: creation}
	for _, t := range c.Types() {
		fe.Types = append(fe.Types, choix{string(t), libellesTypes[t], f.Type == string(t)})
	}
	if creation {
		if f.Etat == "" {
			f.Etat = string(c.AEnvoyer)
		}
		fe.Etats = []choix{
			{string(c.AEnvoyer), "À envoyer", f.Etat == string(c.AEnvoyer)},
			{string(c.Envoyee), "Déjà envoyée", f.Etat == string(c.Envoyee)},
		}
	}
	return fe
}

// phrase met une majuscule au début d'un message d'erreur des règles (« l'entreprise est obligatoire »).
func phrase(err error) string {
	s := err.Error()
	if s == "" {
		return "Erreur inconnue"
	}
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[n:]
}
