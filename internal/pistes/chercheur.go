// Trouver le site d'une entreprise, puis une adresse où lui écrire (V1.1).
// Utilisé par : la recherche de pistes (internal/web), une entreprise à la fois.
package pistes

import (
	"context"
	"net/url"
	"strings"
)

// Piste : une entreprise à qui écrire, avec l'adresse trouvée et la page où elle l'a été (Piotr peut
// vérifier d'où elle vient).
type Piste struct {
	Entreprise
	Site, Adresse, Page string
}

// lecteur : ce qui sait lire une page (le Navigateur ; une fausse version dans les tests).
type lecteur interface {
	Lire(ctx context.Context, adresse string) (string, *url.URL, error)
}

// cheminsCourants : des pages à essayer même si l'accueil n'y mène pas par un lien.
var cheminsCourants = []string{"/contact", "/nous-contacter", "/carrieres", "/recrutement", "/mentions-legales"}

// pagesMax : au plus 6 pages par entreprise (l'accueil compris) : assez pour trouver une adresse, peu pour le site.
const pagesMax = 6

// TrouverPiste : le site de e (deviné à partir de son nom, et accepté seulement si sa page porte ce nom),
// puis la meilleure adresse de ses pages utiles. false si l'un ou l'autre manque.
func TrouverPiste(ctx context.Context, l lecteur, e Entreprise) (Piste, bool) {
	for _, domaine := range DomainesPossibles(e.Nom, e.Sigle) {
		if ctx.Err() != nil {
			return Piste{}, false
		}
		accueil, site, err := l.Lire(ctx, "https://"+domaine+"/")
		// Une redirection vers un autre site (un annuaire, un domaine parqué) qui citerait l'entreprise ne
		// compte pas : le site d'arrivée doit porter le même nom que le domaine deviné (atelier-nord.fr peut
		// mener à atelier-nord.com, jamais à annuaire.fr). Relecture Go, V1.1.
		if err != nil || nomDuDomaine(site.Hostname()) != nomDuDomaine(domaine) ||
			!(PageDeLEntreprise(accueil, e.Nom) || (e.Sigle != "" && PageDeLEntreprise(accueil, e.Sigle))) {
			continue
		}
		return chercherAdresse(ctx, l, e, accueil, site)
	}
	return Piste{}, false
}

// chercherAdresse lit l'accueil puis les pages utiles, et garde la meilleure adresse (recrutement d'abord).
func chercherAdresse(ctx context.Context, l lecteur, e Entreprise, accueil string, site *url.URL) (Piste, bool) {
	racine := DomaineRacine(site.Hostname())
	meilleure, page := "", ""
	essayer := func(html, adresse string) {
		for _, a := range AdressesDe(html, racine) {
			if meilleure == "" || Rang(a) < Rang(meilleure) || (Rang(a) == Rang(meilleure) && len(a) < len(meilleure)) {
				meilleure, page = a, adresse
			}
			break // AdressesDe trie déjà : la première de la page est sa meilleure
		}
	}
	essayer(accueil, site.String())
	pages := PagesUtiles(accueil, site, pagesMax-1)
	for _, c := range cheminsCourants {
		if len(pages) >= pagesMax-1 {
			break
		}
		if u, err := site.Parse(c); err == nil && !contient(pages, u.String()) {
			pages = append(pages, u.String())
		}
	}
	for _, p := range pages {
		if ctx.Err() != nil || (meilleure != "" && Rang(meilleure) == 0) {
			break // une adresse de recrutement : on ne trouvera pas mieux
		}
		if html, finale, err := l.Lire(ctx, p); err == nil && DomaineRacine(finale.Hostname()) == racine {
			essayer(html, finale.String())
		}
	}
	if meilleure == "" {
		return Piste{}, false
	}
	accueilSite := url.URL{Scheme: site.Scheme, Host: site.Host, Path: "/"}
	return Piste{Entreprise: e, Site: accueilSite.String(), Adresse: meilleure, Page: page}, true
}

// nomDuDomaine : « www.atelier-nord.fr » → « atelier-nord » (le domaine racine sans son extension).
func nomDuDomaine(hote string) string {
	nom, _, _ := strings.Cut(DomaineRacine(hote), ".")
	return nom
}

func contient(liste []string, s string) bool {
	for _, x := range liste {
		if x == s {
			return true
		}
	}
	return false
}
