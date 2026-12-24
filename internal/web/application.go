// La version application (V1.8) : ce qu'il faut pour installer le site sur l'iPhone et sur le PC, avec son icône et sans
// la barre du navigateur (une « PWA », Progressive Web App). Trois morceaux :
//   - statique/app.webmanifest : le nom, l'icône et l'adresse de départ, lus par le navigateur ;
//   - statique/sw.js, servi sur /sw.js : le service worker, qui montre /hors-ligne quand le homelab ne répond pas ;
//   - la page /hors-ligne, publique, sans aucune donnée.
//
// Utilisé par : serveur.go (les deux routes).
package web

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"net/http"
	"time"
)

// politiqueServiceWorker : la CSP de /sw.js seulement. Elle s'applique à ce que le service worker fait lui-même : il doit
// pouvoir demander les pages de l'app (connect-src), ce que la CSP des pages interdit à tout autre script.
const politiqueServiceWorker = "default-src 'none'; connect-src 'self'"

// servirServiceWorker : GET /sw.js. À la racine, pas sous /statique/ : un service worker ne voit que les adresses
// placées sous la sienne. Devant le script, on écrit la version de ce qu'il garde. Quand le CSS ou la page hors ligne
// change, le fichier change aussi, donc le navigateur l'installe de nouveau et refait son cache.
func (a *App) servirServiceWorker(w http.ResponseWriter, r *http.Request) {
	h := sha256.New()
	for _, nom := range []string{"app.css", "app.js", "icone.svg"} {
		h.Write(a.statiques[nom].contenu)
	}
	gabarit, _ := fichiersGabarits.ReadFile("gabarits/hors-ligne.html") // embarqué : chargerPages l'a déjà lu au démarrage
	h.Write(gabarit)
	fmt.Fprintf(h, "%+v", a.apparence()) // la page hors ligne a le thème choisi dans les Réglages

	script := fmt.Appendf(nil, "const VERSION = \"%x\";\n", h.Sum(nil)[:8])
	script = append(script, a.statiques["sw.js"].contenu...)
	w.Header().Set("Content-Type", typesStatiques[".js"])
	w.Header().Set("Content-Security-Policy", politiqueServiceWorker)
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(script))
}

// pageHorsLigne : GET /hors-ligne. Sans session : le service worker la demande dès la page de connexion.
func (a *App) pageHorsLigne(w http.ResponseWriter, r *http.Request) {
	a.rendre(w, http.StatusOK, "hors-ligne", pageErreur{Titre: "Homelab injoignable"})
}
