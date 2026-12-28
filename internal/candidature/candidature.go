// Les règles d'une candidature : ses champs et leur validation, ses statuts et les passages permis,
// la date de relance (J+10) et le compteur de la semaine.
// Utilisé par : internal/base (qui valide avant d'écrire et applique Passer dans une transaction), et
// plus tard les écrans (V0.1) et le bilan du samedi (V0.3).
package candidature

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Les réglages de Piotr (CLAUDE.md du projet Alternance) : relancer au bout de 10 jours sans réponse,
// et au moins 5 candidatures par semaine.
const (
	DelaiRelance    = 10
	ObjectifSemaine = 5
)

// Type : stage, alternance ou emploi (les offres d'emploi des années suivantes).
type Type string

const (
	Stage      Type = "stage"
	Alternance Type = "alternance"
	Emploi     Type = "emploi"
)

// Types rend les types, dans l'ordre d'affichage.
func Types() []Type { return []Type{Stage, Alternance, Emploi} }

// LireType lit un type tel qu'il est stocké (« alternance »). Tout autre texte est refusé.
func LireType(s string) (Type, error) {
	for _, t := range Types() {
		if string(t) == s {
			return t, nil
		}
	}
	return "", fmt.Errorf("type inconnu %q", s)
}

// Statut : où en est la candidature. La valeur stockée est en ASCII, sans accent : elle ne change
// jamais, même si le libellé affiché change.
type Statut string

const (
	AEnvoyer  Statut = "a_envoyer"
	Envoyee   Statut = "envoyee"
	Relancee  Statut = "relancee"
	Entretien Statut = "entretien"
	Refus     Statut = "refus"
	Accepte   Statut = "accepte"
)

// Statuts rend les statuts, dans l'ordre du déroulé d'un recrutement.
func Statuts() []Statut { return []Statut{AEnvoyer, Envoyee, Relancee, Entretien, Refus, Accepte} }

var libelles = map[Statut]string{
	AEnvoyer: "À envoyer", Envoyee: "Envoyée", Relancee: "Relancée",
	Entretien: "Entretien", Refus: "Refus", Accepte: "Accepté",
}

// Libelle rend le nom affiché du statut (« À envoyer »).
func (s Statut) Libelle() string { return libelles[s] }

// Termine dit si la candidature a reçu sa réponse finale : plus rien ne peut lui arriver.
func (s Statut) Termine() bool { return s == Refus || s == Accepte }

// LireStatut lit un statut tel qu'il est stocké (« envoyee »). Tout autre texte est refusé.
func LireStatut(s string) (Statut, error) {
	if _, ok := libelles[Statut(s)]; ok {
		return Statut(s), nil
	}
	return "", fmt.Errorf("statut inconnu %q", s)
}

// passages : pour chaque statut, ceux vers lesquels on peut aller. Une relance peut se répéter (relancée →
// relancée), un entretien aussi (plusieurs tours). Refus et accepté sont finaux. Pas de retour en arrière :
// une erreur de saisie se corrige en modifiant la candidature, pas en « dé-envoyant ».
var passages = map[Statut][]Statut{
	AEnvoyer:  {Envoyee},
	Envoyee:   {Relancee, Entretien, Refus, Accepte},
	Relancee:  {Relancee, Entretien, Refus, Accepte},
	Entretien: {Entretien, Refus, Accepte},
}

// PeutPasser dit si une candidature peut passer du statut de au statut vers.
func PeutPasser(de, vers Statut) bool {
	for _, v := range passages[de] {
		if v == vers {
			return true
		}
	}
	return false
}

// ErrPassageInterdit : le passage demandé n'est pas dans la table (ex. refus → relancée).
var ErrPassageInterdit = errors.New("passage de statut interdit")

// Candidature : une offre à laquelle Piotr postule ou a postulé.
type Candidature struct {
	ID         int64
	Entreprise string
	Poste      string
	Type       Type
	Lien       string // l'adresse de l'offre (http ou https), ou vide
	Lieu       string
	Source     string // où l'offre a été trouvée : LinkedIn, Indeed, jobboard de l'école…
	Notes      string
	Adresse    string // l'e-mail du recruteur, pour le suivi des mails (V1.11), ou vide ; une piste a la sienne à part
	Statut     Statut
	// EnvoyeeLe : le jour de l'envoi. DernierContact : le jour du dernier message de Piotr (l'envoi, puis
	// chaque relance) ; la prochaine relance se compte à partir de lui.
	EnvoyeeLe      Jour
	DernierContact Jour
	// ReponseLe : le jour du dernier mail reçu de l'entreprise, trouvé par le suivi (V1.9). Vide : aucun. Le statut ne
	// change pas pour autant : c'est Piotr qui lit le mail et choisit « Entretien » ou « Refus ».
	ReponseLe Jour
}

// ReponseALire dit si l'entreprise a écrit depuis le dernier message de Piotr, sans qu'il ait encore choisi la suite.
func (c Candidature) ReponseALire() bool {
	return (c.Statut == Envoyee || c.Statut == Relancee) && !c.ReponseLe.IsZero() && !c.ReponseLe.Avant(c.DernierContact)
}

// Les tailles maximales, en caractères : assez pour tout vrai nom d'entreprise ou adresse d'offre, et une
// borne contre un collage accidentel de plusieurs mégaoctets.
const (
	maxCourt = 200
	maxLien  = 2000
	maxNotes = 10_000

	maxAdresse = 254 // RFC 5321
)

// motifAdresse : une seule adresse, en minuscules et sans accent. Stricte exprès : elle part dans une commande de recherche
// à Gmail, et une adresse mal formée y ferait échouer la recherche de toutes les autres.
var motifAdresse = regexp.MustCompile(`^[a-z0-9._%+'-]+@([a-z0-9-]+\.)+[a-z][a-z0-9-]+$`)

// Valider vérifie les champs et la cohérence des dates. Toute écriture en base passe par elle.
func (c Candidature) Valider() error {
	if strings.TrimSpace(c.Entreprise) == "" {
		return errors.New("l'entreprise est obligatoire")
	}
	if strings.TrimSpace(c.Poste) == "" {
		return errors.New("le poste est obligatoire")
	}
	for nom, v := range map[string]string{"entreprise": c.Entreprise, "poste": c.Poste, "lieu": c.Lieu, "source": c.Source} {
		if err := texteCourt(nom, v); err != nil {
			return err
		}
	}
	if _, err := LireType(string(c.Type)); err != nil {
		return err
	}
	if _, err := LireStatut(string(c.Statut)); err != nil {
		return err
	}
	if err := validerLien(c.Lien); err != nil {
		return err
	}
	if c.Adresse != "" && (len(c.Adresse) > maxAdresse || !motifAdresse.MatchString(c.Adresse)) {
		return errors.New("adresse e-mail invalide : il en faut une seule, comme recrutement@exemple.fr")
	}
	if utf8.RuneCountInString(c.Notes) > maxNotes {
		return fmt.Errorf("notes trop longues (%d caractères au plus)", maxNotes)
	}
	for _, r := range c.Notes {
		if unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' {
			return errors.New("les notes contiennent un caractère de contrôle")
		}
	}
	return c.validerDates()
}

// texteCourt : une ligne de texte, sans caractère de contrôle (ni retour à la ligne, ni octet nul).
func texteCourt(nom, v string) error {
	if utf8.RuneCountInString(v) > maxCourt {
		return fmt.Errorf("%s trop long (%d caractères au plus)", nom, maxCourt)
	}
	for _, r := range v {
		if unicode.IsControl(r) {
			return fmt.Errorf("%s contient un caractère de contrôle", nom)
		}
	}
	return nil
}

// validerLien : vide, ou une vraie adresse http(s) avec un hôte. Refuse « javascript: » et les autres
// schémas, qui deviendraient dangereux une fois affichés en lien cliquable.
func validerLien(lien string) error {
	if lien == "" {
		return nil
	}
	if len(lien) > maxLien {
		return fmt.Errorf("lien trop long (%d caractères au plus)", maxLien)
	}
	// url.Parse refuse aussi les caractères de contrôle (retour à la ligne, octet nul…).
	u, err := url.Parse(lien)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("lien invalide : il faut une adresse en http:// ou https://")
	}
	return nil
}

// validerDates : une candidature à envoyer n'a pas de date ; une candidature envoyée ou relancée a ses deux
// dates ; le dernier contact n'est jamais avant l'envoi.
func (c Candidature) validerDates() error {
	switch c.Statut {
	case AEnvoyer:
		if !c.EnvoyeeLe.IsZero() || !c.DernierContact.IsZero() {
			return errors.New("une candidature à envoyer n'a pas encore de date d'envoi")
		}
	case Envoyee, Relancee:
		if c.EnvoyeeLe.IsZero() || c.DernierContact.IsZero() {
			return errors.New("une candidature envoyée a une date d'envoi")
		}
	}
	if !c.DernierContact.IsZero() && (c.EnvoyeeLe.IsZero() || c.DernierContact.Avant(c.EnvoyeeLe)) {
		return errors.New("le dernier contact ne peut pas être avant l'envoi")
	}
	return nil
}

// Passer rend une COPIE de la candidature passée au statut vers, le jour le. L'original ne change pas.
// L'envoi fixe la date d'envoi et le dernier contact ; une relance avance le dernier contact.
func (c Candidature) Passer(vers Statut, le Jour) (Candidature, error) {
	if le.IsZero() {
		return c, errJourVide
	}
	if !PeutPasser(c.Statut, vers) {
		return c, fmt.Errorf("%w : %s → %s", ErrPassageInterdit, c.Statut.Libelle(), vers.Libelle())
	}
	if !c.DernierContact.IsZero() && le.Avant(c.DernierContact) {
		return c, fmt.Errorf("le %s est avant le dernier contact (%s)", le, c.DernierContact)
	}
	switch vers {
	case Envoyee:
		c.EnvoyeeLe, c.DernierContact = le, le
	case Relancee:
		c.DernierContact = le
	}
	c.Statut = vers
	return c, nil
}

// RelanceLe rend le jour où relancer : le dernier contact + delai jours. false s'il n'y a rien à relancer
// (pas encore envoyée, ou une réponse est arrivée : entretien, refus, accepté, ou un mail à lire).
func (c Candidature) RelanceLe(delai int) (Jour, bool) {
	if (c.Statut != Envoyee && c.Statut != Relancee) || c.DernierContact.IsZero() || c.ReponseALire() {
		return Jour{}, false
	}
	return c.DernierContact.Plus(delai), true
}

// ARelancer dit si la candidature est à relancer le jour aujourdhui : la date de relance est atteinte
// (ce jour-là compris) ou dépassée.
func (c Candidature) ARelancer(aujourdhui Jour, delai int) bool {
	le, ok := c.RelanceLe(delai)
	return ok && !aujourdhui.Avant(le)
}

// EnvoyeesDansLaSemaine compte les candidatures envoyées dans la semaine (lundi → dimanche) du jour j.
// Une candidature envoyée puis refusée compte toujours : elle a bien été envoyée cette semaine-là.
func EnvoyeesDansLaSemaine(cs []Candidature, j Jour) int {
	lundi := j.Lundi()
	dimanche := lundi.Plus(6)
	n := 0
	for _, c := range cs {
		if !c.EnvoyeeLe.IsZero() && !c.EnvoyeeLe.Avant(lundi) && !dimanche.Avant(c.EnvoyeeLe) {
			n++
		}
	}
	return n
}
