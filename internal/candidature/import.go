// L'import du tableau Obsidian « Suivi candidatures » (V0.3) : Piotr colle la note entière, l'app en tire les
// candidatures. Utilisé par : internal/web (la page Importer). Ne touche pas à la base.
//
// La forme lue est celle de la vraie note :
//   - des sections « ## Stage (…) », « ## Alternance (…) » (ou « ## Emploi ») : elles donnent le type ;
//   - sous chacune, un tableau Markdown dont l'en-tête commence par « Entreprise » : Entreprise | Poste |
//     Lien | Envoyée le | Relance le | Statut | Notes, dans n'importe quel ordre ;
//   - les autres tableaux (le « Compteur ») sont ignorés.
//
// Une ligne fausse ne bloque pas les autres : elle est rendue comme erreur, avec son numéro.
package candidature

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// ErreurImport : une ligne refusée, et pourquoi. Ligne compte à partir de 1 ; 0 = le texte entier.
type ErreurImport struct {
	Ligne   int
	Message string
}

// libellesImport : les statuts tels qu'ils s'écrivent dans la note, avec ou sans accent.
var libellesImport = map[string]Statut{
	"à envoyer": AEnvoyer, "a envoyer": AEnvoyer,
	"envoyée": Envoyee, "envoyee": Envoyee, "envoyé": Envoyee,
	"relancée": Relancee, "relancee": Relancee, "relancé": Relancee,
	"entretien": Entretien,
	"refus":     Refus, "refusée": Refus, "refusé": Refus,
	"accepté": Accepte, "acceptée": Accepte, "accepte": Accepte,
}

// lienMarkdown : un lien écrit [texte](adresse) ; on garde l'adresse. Accepte « [offre](https://a.fr/x) »,
// pas « offre » seul (alors la cellule entière est prise comme adresse, ou refusée par Valider).
var lienMarkdown = regexp.MustCompile(`^\[[^\]]*\]\(([^)]*)\)$`)

// LireTableau lit la note collée et rend les candidatures valides, et une erreur par ligne refusée.
func LireTableau(texte string) ([]Candidature, []ErreurImport) {
	var cs []Candidature
	var erreurs []ErreurImport
	var typ Type
	var colonnes map[string]int // nil hors d'un tableau de candidatures
	vuTableau := false
	for i, brute := range strings.Split(texte, "\n") {
		n := i + 1
		ligne := strings.TrimSpace(strings.TrimSuffix(brute, "\r"))
		switch {
		case strings.HasPrefix(ligne, "#"):
			typ = typeDeSection(ligne)
			colonnes = nil
			continue
		case !strings.HasPrefix(ligne, "|"):
			colonnes = nil // une ligne qui n'est pas du tableau le termine
			continue
		}
		cellules := cellules(ligne)
		if strings.EqualFold(cellules[0], "entreprise") { // l'en-tête d'un tableau de candidatures
			colonnes = map[string]int{}
			for k, nom := range cellules {
				colonnes[strings.ToLower(nom)] = k
			}
			vuTableau = true
			continue
		}
		if colonnes == nil || strings.Trim(ligne, "|-: ") == "" { // un autre tableau, ou la ligne |---|
			continue
		}
		if typ == "" {
			erreurs = append(erreurs, ErreurImport{n, "ligne hors d'une section ## Stage, ## Alternance ou ## Emploi"})
			continue
		}
		val := func(nom string) string {
			if k, ok := colonnes[nom]; ok && k < len(cellules) {
				return cellules[k]
			}
			return ""
		}
		c, err := candidatureDeLigne(typ, val)
		if err == nil {
			err = c.Valider()
		}
		if err != nil {
			erreurs = append(erreurs, ErreurImport{n, err.Error()})
			continue
		}
		cs = append(cs, c)
	}
	if !vuTableau {
		erreurs = append(erreurs, ErreurImport{0, "aucun tableau trouvé : il faut un en-tête « | Entreprise | Poste | … »"})
	}
	return cs, erreurs
}

// typeDeSection lit le type dans un titre « ## Alternance (rentrée 2027) ». Un autre titre : pas de type.
func typeDeSection(titre string) Type {
	t := strings.ToLower(titre)
	for _, typ := range Types() {
		if strings.Contains(t, string(typ)) {
			return typ
		}
	}
	return ""
}

// cellules découpe une ligne « | a | b \| c | » en cellules sans espaces autour. Une barre précédée d'un
// antislash (\|) fait partie du texte (c'est ainsi que Markdown l'écrit dans une cellule).
func cellules(ligne string) []string {
	const remplacant = "\x00" // un caractère qui ne peut pas être dans le texte collé d'un tableau
	// Une seule barre retirée de chaque côté : « || Poste | » garde sa première cellule vide (relecture Go).
	ligne = strings.ReplaceAll(strings.TrimSuffix(strings.TrimPrefix(ligne, "|"), "|"), `\|`, remplacant)
	morceaux := strings.Split(ligne, "|")
	for k, m := range morceaux {
		morceaux[k] = strings.TrimSpace(strings.ReplaceAll(m, remplacant, "|"))
	}
	return morceaux
}

// candidatureDeLigne construit la candidature d'une ligne. Les dates suivent le statut : une candidature à
// envoyer n'en a pas ; sinon la date d'envoi est le premier contact, et une relancée prend sa date de relance
// (colonne « Relance le ») comme dernier contact.
func candidatureDeLigne(typ Type, val func(string) string) (Candidature, error) {
	c := Candidature{Entreprise: val("entreprise"), Poste: val("poste"), Type: typ, Notes: val("notes")}
	c.Lien = val("lien")
	if m := lienMarkdown.FindStringSubmatch(c.Lien); m != nil {
		c.Lien = m[1]
	}
	c.Source = sourceDuLien(c.Lien)
	envoi, err := lireDate(val("envoyée le"))
	if err != nil {
		return c, err
	}
	relance, err := lireDate(val("relance le"))
	if err != nil {
		return c, err
	}
	statut := strings.ToLower(val("statut"))
	switch s, ok := libellesImport[statut]; {
	case ok:
		c.Statut = s
	case statut == "" && envoi.IsZero():
		c.Statut = AEnvoyer
	case statut == "":
		c.Statut = Envoyee
	default:
		return c, fmt.Errorf("statut inconnu « %s »", val("statut"))
	}
	if c.Statut != AEnvoyer {
		c.EnvoyeeLe, c.DernierContact = envoi, envoi
		if c.Statut == Relancee && !relance.IsZero() {
			c.DernierContact = relance
		}
	}
	return c, nil
}

// lireDate lit « 25/11/2026 » (ou « 5/1/2027 ») ou « 2026-11-25 », ou rien. Un 31 février est refusé.
func lireDate(s string) (Jour, error) {
	if s == "" {
		return Jour{}, nil
	}
	if !strings.Contains(s, "/") {
		return LireJour(s)
	}
	t, err := time.Parse("2/1/2006", s) // « 2 » et « 1 » : jour et mois sur 1 ou 2 chiffres
	if err != nil {
		return Jour{}, fmt.Errorf("date invalide « %s » (attendu JJ/MM/AAAA)", s)
	}
	return JourDe(time.Date(t.Year(), t.Month(), t.Day(), 12, 0, 0, 0, Paris)), nil
}

// sites : la source déduite du site de l'offre. La note n'a pas de colonne Source ; un site inconnu laisse
// la source vide.
var sites = map[string]string{
	"linkedin.com": "LinkedIn", "indeed.com": "Indeed", "welcometothejungle.com": "Welcome to the Jungle",
	"labonnealternance.apprentissage.beta.gouv.fr": "La Bonne Alternance", "hellowork.com": "HelloWork",
}

func sourceDuLien(lien string) string {
	u, err := url.Parse(lien)
	if err != nil {
		return ""
	}
	hote := strings.ToLower(u.Hostname())
	for site, nom := range sites {
		if hote == site || strings.HasSuffix(hote, "."+site) {
			return nom
		}
	}
	return ""
}

// Cle reconnaît une candidature déjà là : même entreprise, même poste et même type (un stage et une
// alternance au même intitulé sont deux offres), sans tenir compte des majuscules ni des espaces en trop.
// C'est elle qui évite les doublons quand on importe deux fois la même note.
func Cle(c Candidature) string {
	normal := func(s string) string { return strings.Join(strings.Fields(strings.ToLower(s)), " ") }
	return normal(c.Entreprise) + "|" + normal(c.Poste) + "|" + string(c.Type)
}
