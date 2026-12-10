// Package pistes : trouver des entreprises à qui écrire (V1.1). Ce fichier : les règles, sans réseau.
// Lire les adresses d'une page, garder les bonnes (une adresse générique de l'entreprise : recrutement,
// RH, contact), écarter les autres (nominatives, noreply, dpo, presse…), et deviner le nom de domaine de
// l'entreprise à partir de son nom.
// Utilisé par : chercheur.go, qui ouvre les pages (web.go) et appelle ces règles.
//
// Ce que ce code ne fait PAS, exprès (décision de Piotr, 10/12/2026) : décoder les adresses qu'une
// entreprise cache aux robots (Cloudflare, attribut data-cfemail). Elle a choisi de ne pas les donner.
package pistes

import (
	"net/url"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

// motifAdresse : une adresse e-mail dans du texte. Volontairement simple : le domaine est revérifié ensuite.
var motifAdresse = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9\-]+(?:\.[A-Za-z0-9\-]+)*\.[A-Za-z]{2,}`)

// Les débuts d'adresse : à préférer (recrutement), acceptables (contact générique), ou refusés (jamais
// une boîte qui ne lit pas, ni une boîte de données personnelles, de presse ou de comptabilité).
var (
	prioritaires = []string{"recrut", "rh", "drh", "job", "carriere", "career", "candidature", "talent", "alternance", "emploi", "stage"}
	generiques   = []string{"contact", "info", "hello", "bonjour", "accueil", "agence", "bienvenue"}
	refuses      = []string{"dpo", "rgpd", "gdpr", "privacy", "abuse", "noreply", "no-reply", "donotreply", "ne-pas-repondre",
		"webmaster", "postmaster", "hostmaster", "security", "securite", "presse", "press", "media", "compta", "factur",
		"invoice", "billing", "support", "sav", "legal", "juridique", "sales", "vente", "commercial", "marketing", "achat"}
)

// commencePar dit si s commence par l'un des préfixes.
func commencePar(s string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// DomaineRacine : « www.atelier-nord.fr » → « atelier-nord.fr » ; « paris.atelier.co.uk » → « atelier.co.uk ».
func DomaineRacine(hote string) string {
	hote = strings.ToLower(strings.TrimSuffix(strings.SplitN(hote, ":", 2)[0], "."))
	parties := strings.Split(hote, ".")
	n := len(parties)
	if n >= 3 && len(parties[n-1]) == 2 && (parties[n-2] == "co" || parties[n-2] == "com" || parties[n-2] == "gouv") {
		return strings.Join(parties[n-3:], ".")
	}
	if n >= 2 {
		return strings.Join(parties[n-2:], ".")
	}
	return hote
}

// motifNominatif : « prenom.nom », « p.nom », « prenom-nom » : l'adresse d'une personne. Le RGPD protège ses
// données ; on n'écrit qu'à des adresses d'entreprise. Un début connu (recrut…, contact…) n'en est pas une.
var motifNominatif = regexp.MustCompile(`^[a-z]+[._-][a-z]+$`)

func estNominative(local string) bool {
	if commencePar(local, prioritaires) || commencePar(local, generiques) {
		return false
	}
	return motifNominatif.MatchString(local)
}

// AdresseAcceptable : une adresse bien formée, sur le domaine du site de l'entreprise, ni nominative, ni
// refusée. domaine : le domaine racine du site (DomaineRacine).
func AdresseAcceptable(adresse, domaine string) bool {
	adresse = strings.ToLower(strings.TrimSpace(adresse))
	if motifAdresse.FindString(adresse) != adresse {
		return false
	}
	local, dom, _ := strings.Cut(adresse, "@")
	if strings.ContainsAny(local, "%+") || commencePar(local, refuses) || estNominative(local) {
		return false
	}
	// Une « adresse » qui finit par .png ou .js est un nom de fichier (logo@2x.png), pas une boîte.
	switch dom[strings.LastIndex(dom, ".")+1:] {
	case "png", "jpg", "jpeg", "gif", "svg", "webp", "css", "js":
		return false
	}
	return DomaineRacine(dom) == domaine
}

// Rang : 0 pour une adresse de recrutement, 1 pour une adresse générique, 2 pour le reste. Le plus petit gagne.
func Rang(adresse string) int {
	local, _, _ := strings.Cut(strings.ToLower(adresse), "@")
	switch {
	case commencePar(local, prioritaires):
		return 0
	case commencePar(local, generiques):
		return 1
	default:
		return 2
	}
}

var motifMailto = regexp.MustCompile(`(?i)mailto:([^"'?\s>]+)`)

// AdressesDe : les adresses acceptables d'une page HTML, sans doublon, triées de la meilleure à la moins
// bonne. Une adresse est lue en clair dans le texte ou dans un lien « mailto: ». Rien n'est décodé.
func AdressesDe(html, domaine string) []string {
	vues := map[string]bool{}
	var bonnes []string
	ajouter := func(a string) {
		a = strings.ToLower(strings.TrimSpace(a))
		if !vues[a] && AdresseAcceptable(a, domaine) {
			vues[a] = true
			bonnes = append(bonnes, a)
		}
	}
	// « mailto:recrutement%40x.fr » : décodé (c'est l'encodage normal d'un lien, pas un masque).
	for _, m := range motifMailto.FindAllStringSubmatch(html, -1) {
		if a, err := url.PathUnescape(m[1]); err == nil {
			ajouter(a)
		}
	}
	for _, a := range motifAdresse.FindAllString(html, -1) {
		ajouter(a)
	}
	sort.SliceStable(bonnes, func(i, j int) bool {
		if Rang(bonnes[i]) != Rang(bonnes[j]) {
			return Rang(bonnes[i]) < Rang(bonnes[j])
		}
		return len(bonnes[i]) < len(bonnes[j])
	})
	return bonnes
}

// motsDePages : un lien dont le texte ou l'adresse contient l'un de ces mots mène peut-être à une adresse.
var motsDePages = []string{"contact", "carri", "career", "recrut", "rejoign", "join", "job", "emploi", "mention", "legal"}

// motifLien : les liens d'une page (attribut href, et le texte du lien).
var motifLien = regexp.MustCompile(`(?is)<a\s[^>]*href\s*=\s*["']([^"']+)["'][^>]*>(.*?)</a>`)

// PagesUtiles : jusqu'à max pages du même site (même domaine racine, en https) dont le lien parle de
// contact, de carrières ou de mentions légales. base : l'adresse de la page lue.
func PagesUtiles(html string, base *url.URL, max int) []string {
	racine := DomaineRacine(base.Hostname())
	vues := map[string]bool{}
	var pages []string
	for _, m := range motifLien.FindAllStringSubmatch(html, -1) {
		texte := strings.ToLower(m[1] + " " + m[2])
		utile := false
		for _, mot := range motsDePages {
			if strings.Contains(texte, mot) {
				utile = true
				break
			}
		}
		lien, err := base.Parse(strings.TrimSpace(m[1]))
		if !utile || err != nil || lien.Scheme != "https" || DomaineRacine(lien.Hostname()) != racine {
			continue
		}
		lien.Fragment = ""
		if s := lien.String(); !vues[s] {
			vues[s] = true
			pages = append(pages, s)
			if len(pages) == max {
				break
			}
		}
	}
	return pages
}

// motsJuridiques : des mots du nom d'une entreprise qui ne sont pas dans son nom de domaine.
var motsJuridiques = map[string]bool{"sas": true, "sasu": true, "sarl": true, "eurl": true, "sa": true, "sci": true,
	"snc": true, "et": true, "de": true, "des": true, "du": true, "la": true, "le": true, "les": true, "groupe": true,
	"group": true, "france": true, "holding": true, "societe": true, "ste": true, "compagnie": true, "cie": true}

// sansAccents : « Société Générale » → « societe generale ». Les lettres accentuées du français suffisent :
// un nom de domaine n'en contient pas.
var sansAccents = strings.NewReplacer("à", "a", "â", "a", "ä", "a", "á", "a", "ç", "c", "é", "e", "è", "e", "ê", "e",
	"ë", "e", "î", "i", "ï", "i", "í", "i", "ô", "o", "ö", "o", "ó", "o", "ù", "u", "û", "u", "ü", "u", "ú", "u",
	"ÿ", "y", "œ", "oe", "æ", "ae")

func plat(s string) string { return sansAccents.Replace(strings.ToLower(s)) }

// MotsDuNom : les mots qui comptent dans le nom d'une entreprise (« ATELIER NORD SAS » → atelier, nord).
func MotsDuNom(nom string) []string {
	var mots []string
	for _, m := range strings.FieldsFunc(plat(nom), func(r rune) bool { return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9') }) {
		if !motsJuridiques[m] {
			mots = append(mots, m)
		}
	}
	return mots
}

// DomainesPossibles : les noms de domaine à essayer pour une entreprise, du plus probable au moins
// probable : son sigle d'abord s'il en a un (« ONISEP » → onisep.fr), puis son nom (« atelier-nord.fr »,
// « ateliernord.fr »), en .fr puis en .com.
func DomainesPossibles(nom string, sigle ...string) []string {
	mots := MotsDuNom(nom)
	var candidats []string
	for _, s := range sigle {
		if m := MotsDuNom(s); len(m) > 0 {
			candidats = append(candidats, strings.Join(m, ""))
		}
	}
	candidats = append(candidats, strings.Join(mots, "-"), strings.Join(mots, ""))
	if len(mots) > 2 { // un nom long : ses deux premiers mots (« Sopra Steria Infrastructure… » → soprasteria)
		candidats = append(candidats, strings.Join(mots[:2], ""))
	}
	var bases []string
	for _, b := range candidats {
		lettres := len(strings.ReplaceAll(b, "-", "")) // « a-b » : 2 lettres, trop court pour être un nom
		if lettres >= 3 && len(b) <= 40 && !contient(bases, b) {
			bases = append(bases, b)
		}
	}
	var domaines []string
	for _, ext := range []string{".fr", ".com"} {
		for _, b := range bases {
			domaines = append(domaines, b+ext)
		}
	}
	return domaines
}

// PageDeLEntreprise : la page parle-t-elle bien de cette entreprise ? Son nom (sans espaces ni accents) doit
// y être, et ce ne doit pas être une page de nom de domaine à vendre.
func PageDeLEntreprise(html, nom string) bool {
	// Les adresses e-mail d'abord retirées : « contact@atelier-nord.fr » ne prouve pas que la page parle
	// d'Atelier Nord (elle peut être celle d'un autre, qui la cite).
	texte := plat(motifAdresse.ReplaceAllString(html, " "))
	for _, a := range []string{"domain is for sale", "domaine est a vendre", "domaine a vendre", "buy this domain", "hugedomains", "sedo.com"} {
		if strings.Contains(texte, a) {
			return false
		}
	}
	colle := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return r
		}
		return -1
	}, texte)
	mots := MotsDuNom(nom)
	if jeton := strings.Join(mots, ""); len(jeton) >= 3 && strings.Contains(colle, jeton) {
		return true
	}
	// Un nom long : ses deux premiers mots suffisent, s'ils font au moins 6 lettres (« soprasteria »).
	return len(mots) > 2 && len(mots[0]+mots[1]) >= 6 && strings.Contains(colle, mots[0]+mots[1])
}
