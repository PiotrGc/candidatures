// Le rendu : les gabarits HTML et les fichiers statiques (CSS, JS, icône), embarqués dans le binaire, les
// pages d'erreur, et la mise en forme des dates en français.
// Utilisé par : les pages (pages.go) et la connexion (connexion.go), à travers a.rendre et a.erreur.
package web

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"path"
	"time"

	"github.com/PiotrGc/candidatures/internal/base"
	c "github.com/PiotrGc/candidatures/internal/candidature"
)

// go:embed range les fichiers dans le binaire à la compilation : l'image « scratch » n'a besoin de rien
// d'autre que lui, et un fichier ne peut pas manquer ou changer à côté.
//
//go:embed gabarits/*.html
var fichiersGabarits embed.FS

//go:embed statique/*
var fichiersStatiques embed.FS

// nomsPages : une page = base.html (le squelette) + feuille.html (la fenêtre d'ajout et de modification)
// + onglets.html (la navigation, V0.3)
// + son propre fichier, qui définit le bloc « contenu ».
var nomsPages = []string{"connexion", "liste", "fiche", "confirmer", "erreur", "aujourdhui", "bilan", "importer", "reglages", "pistes", "hors-ligne"}

// chargerPages lit et vérifie tous les gabarits au démarrage. html/template échappe chaque valeur selon
// l'endroit où elle tombe : dans du texte, « < » devient « &lt; » ; dans un href, une adresse
// « javascript: » devient « #ZgotmplZ ». Un nom d'entreprise « <script> » s'affiche donc en texte.
func chargerPages() (map[string]*template.Template, error) {
	pages := make(map[string]*template.Template, len(nomsPages))
	for _, nom := range nomsPages {
		t, err := template.ParseFS(fichiersGabarits, "gabarits/base.html", "gabarits/feuille.html", "gabarits/onglets.html", "gabarits/"+nom+".html")
		if err != nil {
			return nil, fmt.Errorf("gabarit %s : %w", nom, err)
		}
		pages[nom] = t
	}
	return pages, nil
}

// habillage : ce que reçoit base.html. L'apparence choisie dans les Réglages (V0.4), posée sur <html>, et
// les données de la page, passées telles quelles au bloc « contenu ».
type habillage struct {
	Apparence base.Reglages
	Page      any
}

// rendre écrit la page nom avec ses données et le code statut. La page est d'abord rendue en mémoire :
// si un gabarit échoue au milieu, Piotr voit une erreur 500 propre, pas une demi-page.
func (a *App) rendre(w http.ResponseWriter, statut int, nom string, donnees any) {
	var tampon bytes.Buffer
	if err := a.pages[nom].ExecuteTemplate(&tampon, "base", habillage{a.apparence(), donnees}); err != nil {
		a.erreurInterne(w, fmt.Errorf("rendu de %s : %w", nom, err))
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(statut)
	w.Write(tampon.Bytes()) // nosemgrep: go.lang.security.audit.xss.no-direct-write-to-responsewriter.no-direct-write-to-responsewriter -- page rendue par html/template, déjà échappée
}

// pageErreur : les données de la page d'erreur.
type pageErreur struct {
	Titre   string
	Message string
}

// erreur affiche une page d'erreur lisible, dans le style de l'app.
func (a *App) erreur(w http.ResponseWriter, statut int, titre, message string) {
	var tampon bytes.Buffer
	if err := a.pages["erreur"].ExecuteTemplate(&tampon, "base", habillage{a.apparence(), pageErreur{titre, message}}); err != nil {
		log.Printf("rendu de la page d'erreur : %v", err)
		http.Error(w, titre, statut)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(statut)
	w.Write(tampon.Bytes()) // nosemgrep: go.lang.security.audit.xss.no-direct-write-to-responsewriter.no-direct-write-to-responsewriter -- page rendue par html/template, déjà échappée
}

// erreurInterne : une panne côté serveur (base, gabarit). Le détail va dans le journal, jamais dans la
// page : il pourrait dire des choses sur la machine.
func (a *App) erreurInterne(w http.ResponseWriter, err error) {
	log.Printf("erreur interne : %v", err)
	a.erreur(w, http.StatusInternalServerError, "Erreur du serveur", "Quelque chose a planté de mon côté. Réessaie ; si ça recommence, regarde le journal de l'app.")
}

// introuvable : une adresse inconnue (404).
func (a *App) introuvable(w http.ResponseWriter, r *http.Request) {
	a.erreur(w, http.StatusNotFound, "Page introuvable", "Cette adresse ne mène nulle part.")
}

// refusAutreOrigine : la réponse de CrossOriginProtection (403) quand un formulaire vient d'un autre site.
func (a *App) refusAutreOrigine(w http.ResponseWriter, r *http.Request) {
	log.Printf("requête d'une autre origine refusée : %s %q", r.Method, r.URL.Path)
	a.erreur(w, http.StatusForbidden, "Refusé", "Ce formulaire vient d'un autre site. Rien n'a été enregistré.")
}

// fichierStatique : un fichier de statique/, son type et son ETag (une empreinte de son contenu).
type fichierStatique struct {
	contenu []byte
	typ     string
	etag    string
}

// typesStatiques : le type de chaque extension de statique/. Écrit ici, pas demandé à mime.TypeByExtension :
// celui-ci lit /etc/mime.types, que l'image « scratch » n'a pas, et ne connaît alors ni .woff2 ni .txt
// (l'app refusait de démarrer dans l'image, V0.5). Ici, le même type partout, quelle que soit la machine.
var typesStatiques = map[string]string{
	".css":         "text/css; charset=utf-8",
	".js":          "text/javascript; charset=utf-8",
	".svg":         "image/svg+xml",
	".png":         "image/png",
	".webmanifest": "application/manifest+json",
	".woff2":       "font/woff2",
	".txt":         "text/plain; charset=utf-8",
}

// chargerStatiques lit les fichiers statiques et calcule leur ETag une fois pour toutes.
func chargerStatiques() (map[string]fichierStatique, error) {
	noms, err := fs.Glob(fichiersStatiques, "statique/*")
	if err != nil {
		return nil, err
	}
	fichiers := make(map[string]fichierStatique, len(noms))
	for _, nom := range noms {
		contenu, err := fichiersStatiques.ReadFile(nom)
		if err != nil {
			return nil, err
		}
		typ := typesStatiques[path.Ext(nom)]
		if typ == "" {
			return nil, fmt.Errorf("statique %s : type inconnu", nom)
		}
		h := sha256.Sum256(contenu)
		fichiers[path.Base(nom)] = fichierStatique{contenu, typ, `"` + hex.EncodeToString(h[:8]) + `"`}
	}
	return fichiers, nil
}

// servirStatique sert un fichier de statique/. « Cache-Control: no-cache » : le navigateur garde le fichier
// mais redemande à chaque fois s'il a changé, en envoyant l'ETag (If-None-Match). S'il n'a pas changé : 304,
// sans le contenu. Une nouvelle version de l'app est donc prise tout de suite, sans nom de fichier à changer.
// http.ServeContent fait ce travail (If-None-Match, HEAD, Range) en lisant l'en-tête ETag posé avant lui.
func (a *App) servirStatique(w http.ResponseWriter, r *http.Request) {
	f, ok := a.statiques[r.PathValue("fichier")]
	if !ok {
		a.introuvable(w, r)
		return
	}
	w.Header().Set("Content-Type", f.typ)
	w.Header().Set("ETag", f.etag)
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(f.contenu))
}

var nomsMois = [...]string{"janvier", "février", "mars", "avril", "mai", "juin", "juillet", "août",
	"septembre", "octobre", "novembre", "décembre"}

// dateCourte : « 25/11/2026 », ou un tiret cadratin s'il n'y a pas de date. Pour les colonnes du tableau.
func dateCourte(j c.Jour) string {
	if j.IsZero() {
		return "—"
	}
	a, m, d := j.Date()
	return fmt.Sprintf("%02d/%02d/%d", d, m, a)
}

// dateLongue : « 25 novembre 2026 » (« 1er décembre » pour le premier du mois). Pour la fiche.
func dateLongue(j c.Jour) string {
	if j.IsZero() {
		return "—"
	}
	a, m, d := j.Date()
	jour := fmt.Sprint(d)
	if d == 1 {
		jour = "1er"
	}
	return fmt.Sprintf("%s %s %d", jour, nomsMois[m-1], a)
}
