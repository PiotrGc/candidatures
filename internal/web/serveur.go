// Package web : le site de l'app (V0.1). La connexion par mot de passe, puis les écrans des candidatures
// (liste, fiche, ajouter, modifier, changer de statut, supprimer), rendus par le serveur avec html/template.
// Ce fichier : l'assemblage. Les routes, les protections communes à toutes les réponses (en-têtes de
// sécurité, CSRF, taille des requêtes) et le serveur HTTP avec ses délais.
// Utilisé par : cmd/candidatures, qui lit la configuration, ouvre la base et lance le serveur.
// Ne touche jamais à SQLite directement : tout passe par internal/base, qui applique les règles.
package web

import (
	"context"
	"errors"
	"html/template"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/PiotrGc/candidatures/internal/base"
	"github.com/PiotrGc/candidatures/internal/brouillons"
	"github.com/PiotrGc/candidatures/internal/pieces"
	"github.com/PiotrGc/candidatures/internal/pistes"
)

// Config : ce dont le site a besoin pour démarrer.
type Config struct {
	Base       *base.Base
	MotDePasse string           // le mot de passe de Piotr, lu dans le fichier secret (LireMotDePasse)
	Maintenant func() time.Time // l'horloge ; nil = time.Now. Les tests la remplacent pour avancer le temps.
	// DossierPieces : le dossier des pièces jointes (V0.2), créé s'il n'existe pas. Obligatoire.
	DossierPieces string
	// Chercheur : la recherche d'entreprises (V1.1). nil : pistes.NouveauNavigateur(), le vrai, prudent.
	Chercheur Chercheur
	// Gmail : le compte où ranger les brouillons (V1.1). Adresse vide : pas de brouillons possibles.
	Gmail brouillons.Compte
	// CleLBA : la clé d'API de La bonne alternance (V1.4) ; vide : cette source n'est pas proposée.
	CleLBA string
	// Ouvrir : la boîte des brouillons. nil en vrai (brouillons.OuvrirBoite, par IMAP) ; un faux dans les tests.
	Ouvrir func(context.Context, brouillons.Compte) (Rangeur, error)
	// JetonVigie : le jeton de vigie, le tableau de bord du terminal (V1.5, api.go) ; vide : pas de route
	// /api/relances (404).
	JetonVigie string
	// SuiviMails : le suivi automatique des mails (V1.9), jusqu'à l'annulation de ce contexte. nil : pas de suivi.
	SuiviMails context.Context
	// Relever : la lecture de Gmail. nil en vrai (brouillons.Relever) ; un faux dans les tests.
	Relever func(ctx context.Context, compte brouillons.Compte, adresses []string, depuis time.Time) (brouillons.Releve, error)
	// LireTexte : le texte d'un mail reçu (V1.10). nil en vrai (brouillons.LireTexte) ; un faux dans les tests.
	LireTexte func(ctx context.Context, compte brouillons.Compte, de string, le time.Time) (string, error)
}

// App : l'état du site. Une seule par programme.
type App struct {
	base       *base.Base
	empreinte  [32]byte // le SHA-256 du mot de passe, pour une comparaison à temps constant (connexion.go)
	maintenant func() time.Time
	limiteur   *Limiteur
	pages      map[string]*template.Template
	statiques  map[string]fichierStatique
	pieces     pieces.Dossier // où sont rangés les fichiers des pièces jointes
	// V1.1 : la recherche d'entreprises et les brouillons Gmail (pistes.go).
	chercheur    Chercheur
	gmail        brouillons.Compte
	ouvrir       func(context.Context, brouillons.Compte) (Rangeur, error)
	cleLBA       string
	recherche    recherche
	brouillonsMu sync.Mutex
	suivi        suivi          // V1.9 (suivi.go)
	attente      sync.WaitGroup // les recherches en arrière-plan (les tests attendent leur fin)
	// V1.5 : le SHA-256 du jeton de vigie (api.go) ; que des zéros : pas de jeton, la route n'existe pas.
	empreinteVigie [32]byte
}

// tailleMaxRequete : 256 Kio au plus par requête. Le plus gros formulaire est celui d'une candidature, avec
// 10 000 caractères de notes ; encodés pour l'envoi (%C3%A9 pour un « é »), ils tiennent dans 120 Kio.
// Au-delà, c'est une erreur ou une attaque : la requête est coupée (413) avant d'être lue en mémoire.
// Les pièces jointes (V0.2, 10 Mio) ont leur propre limite, sur leur seule route : tailleMaxEnvoi.
const tailleMaxRequete = 256 << 10

// tailleMaxEnvoi : un fichier de 10 Mio, plus 64 Kio pour l'enveloppe du formulaire (les séparateurs, la
// sorte, le nom du fichier).
const tailleMaxEnvoi = pieces.TailleMax + 64<<10

// Nouveau prépare le site et rend le gestionnaire de toutes les requêtes. Erreur si la configuration est
// incomplète ou si un gabarit est cassé (vérifié au démarrage, pas à la première visite).
func Nouveau(cfg Config) (http.Handler, error) {
	if cfg.Base == nil {
		return nil, errors.New("web : pas de base")
	}
	if err := verifierMotDePasse(cfg.MotDePasse); err != nil {
		return nil, err
	}
	pages, err := chargerPages()
	if err != nil {
		return nil, err
	}
	statiques, err := chargerStatiques()
	if err != nil {
		return nil, err
	}
	if cfg.DossierPieces == "" {
		return nil, errors.New("web : pas de dossier pour les pièces jointes")
	}
	dossier, err := pieces.OuvrirDossier(cfg.DossierPieces)
	if err != nil {
		return nil, err
	}
	a := &App{
		base: cfg.Base, empreinte: empreinteMotDePasse(cfg.MotDePasse), maintenant: cfg.Maintenant,
		limiteur: &Limiteur{}, pages: pages, statiques: statiques, pieces: dossier,
		chercheur: cfg.Chercheur, gmail: cfg.Gmail, ouvrir: cfg.Ouvrir, cleLBA: cfg.CleLBA,
	}
	if cfg.JetonVigie != "" {
		a.empreinteVigie = empreinteMotDePasse(cfg.JetonVigie)
	}
	if a.chercheur == nil {
		a.chercheur = pistes.NouveauNavigateur()
	}
	if a.ouvrir == nil {
		a.ouvrir = func(ctx context.Context, c brouillons.Compte) (Rangeur, error) {
			b, err := brouillons.OuvrirBoite(ctx, c)
			if err != nil {
				return nil, err // jamais un *Boite nil dans l'interface : il ne vaudrait pas nil
			}
			return b, nil
		}
	}
	if a.maintenant == nil {
		a.maintenant = time.Now
	}
	if cfg.SuiviMails != nil && cfg.Gmail.Adresse != "" {
		a.suivi.relever = cfg.Relever
		if a.suivi.relever == nil {
			a.suivi.relever = brouillons.Relever
		}
		a.suivi.lireTexte = cfg.LireTexte
		if a.suivi.lireTexte == nil {
			a.suivi.lireTexte = brouillons.LireTexte
		}
		a.suivi.demande = make(chan struct{}, 1)
		go a.suivreMails(cfg.SuiviMails)
	}
	return a.routes(), nil
}

// routes : chaque adresse et ce qui y répond. Les motifs « MÉTHODE /chemin/{id} » sont ceux du routeur de
// la bibliothèque standard (Go 1.22) ; {id} se lit avec r.PathValue("id"). Quand deux motifs conviennent,
// le plus précis gagne : /candidatures/nouvelle passe avant /candidatures/{id}.
func (a *App) routes() http.Handler {
	mux := http.NewServeMux()

	// Publiques : la connexion et les fichiers CSS, JS et l'icône (sans donnée, déjà publics dans le dépôt).
	mux.HandleFunc("GET /connexion", a.pageConnexion)
	mux.HandleFunc("POST /connexion", a.seConnecter)
	mux.HandleFunc("GET /statique/{fichier}", a.servirStatique)
	// V1.8 : l'app installée (application.go). Publiques aussi, et sans aucune donnée.
	mux.HandleFunc("GET /sw.js", a.servirServiceWorker)
	mux.HandleFunc("GET /hors-ligne", a.pageHorsLigne)
	// V1.5 : l'API de vigie, protégée par son propre jeton (api.go), pas par la session.
	mux.HandleFunc("GET /api/relances", a.apiRelances)

	// Tout le reste demande une session (a.prive). Le motif « / » attrape aussi les adresses inconnues : sans
	// session, elles renvoient vers la connexion comme les autres, et ne disent pas ce qui existe ou non.
	mux.Handle("/", a.prive(a.introuvable))
	mux.Handle("GET /{$}", a.prive(a.accueil))
	mux.Handle("GET /bilan", a.prive(a.bilan))
	mux.Handle("GET /importer", a.prive(a.pageImporter))
	mux.Handle("POST /importer", a.prive(a.importer))
	mux.Handle("POST /deconnexion", a.prive(a.seDeconnecter))
	mux.Handle("GET /reglages", a.prive(a.pageDesReglages))
	mux.Handle("POST /reglages", a.prive(a.enregistrerReglages))
	mux.Handle("GET /reglages/{section}", a.prive(a.sectionDesReglages))
	mux.Handle("POST /reglages/restaurer", a.prive(a.restaurer))
	mux.Handle("GET /export.json", a.prive(a.exporterJSON))
	mux.Handle("POST /reglages/modele", a.prive(a.enregistrerModele))
	mux.Handle("POST /reglages/cv", a.prive(a.envoyerCV))
	mux.Handle("GET /pistes", a.prive(a.pageDesPistes))
	mux.Handle("POST /pistes", a.prive(a.lancerRecherche))
	mux.Handle("POST /pistes/brouillons", a.prive(a.preparerBrouillons))
	mux.Handle("POST /candidatures/{id}/brouillon", a.prive(a.brouillonDe))
	mux.Handle("GET /export.csv", a.prive(a.exporterCSV))
	mux.Handle("GET /candidatures", a.prive(a.liste))
	mux.Handle("POST /candidatures", a.prive(a.creer))
	mux.Handle("GET /candidatures/nouvelle", a.prive(a.nouvelle))
	mux.Handle("GET /candidatures/{id}", a.prive(a.fiche))
	mux.Handle("GET /candidatures/{id}/modifier", a.prive(a.pageModifier))
	mux.Handle("POST /candidatures/{id}/modifier", a.prive(a.modifier))
	mux.Handle("POST /candidatures/{id}/statut", a.prive(a.changerStatut))
	mux.Handle("POST /candidatures/{id}/annuler", a.prive(a.annuler))
	mux.Handle("POST /candidatures/{id}/mail-vu", a.prive(a.mailVu))
	mux.Handle("POST /mails", a.prive(a.verifierMails))
	mux.Handle("GET /candidatures/{id}/supprimer", a.prive(a.pageSupprimer))
	mux.Handle("POST /candidatures/{id}/supprimer", a.prive(a.supprimer))
	mux.Handle("POST /candidatures/{id}/pieces", a.prive(a.joindre))
	mux.Handle("GET /candidatures/{id}/pieces/{piece}", a.prive(a.telecharger))
	mux.Handle("GET /candidatures/{id}/pieces/{piece}/retirer", a.prive(a.pageRetirer))
	mux.Handle("POST /candidatures/{id}/pieces/{piece}/retirer", a.prive(a.retirer))

	// CrossOriginProtection (Go 1.25) : la protection contre le CSRF, quand un autre site fait envoyer un
	// formulaire à l'app par le navigateur de Piotr, avec ses cookies. Elle refuse (403) toute requête qui
	// écrit (POST…) venue d'une autre origine. Elle le sait par l'en-tête Sec-Fetch-Site que posent les
	// navigateurs récents, ou à défaut en comparant l'en-tête Origin à l'adresse demandée. Les lectures
	// (GET, HEAD) passent : elles ne changent rien. Elle entoure TOUT, connexion comprise : un autre site ne
	// peut pas non plus connecter Piotr à son insu.
	cop := http.NewCrossOriginProtection()
	cop.SetDenyHandler(http.HandlerFunc(a.refusAutreOrigine))
	return entetesDeSecurite(limiterTaille(cop.Handler(mux)))
}

// politiqueContenu : la CSP (Content Security Policy). Le navigateur refuse tout ce qu'elle ne permet pas.
//   - default-src 'none' : rien par défaut ;
//   - script-src, style-src, img-src 'self' : seulement les fichiers servis par l'app. Pas de 'unsafe-inline' :
//     un <script> ou un style="…" écrit dans la page ne s'exécute pas, même si une donnée piégée y arrivait ;
//   - form-action 'self' : les formulaires ne peuvent envoyer que vers l'app ;
//   - frame-ancestors 'none' : aucun site ne peut afficher l'app dans un cadre (clickjacking, S18) ;
//   - base-uri 'none' : une balise <base> injectée ne peut pas détourner les liens relatifs.
//   - manifest-src 'self' : la fiche de l'app installable (V1.8, application.go) ;
//   - font-src 'self' : la police Cinzel du moment signature (V0.3), servie par l'app, jamais par un CDN.
const politiqueContenu = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; font-src 'self'; manifest-src 'self'; " +
	"form-action 'self'; frame-ancestors 'none'; base-uri 'none'"

// entetesDeSecurite pose les en-têtes de sécurité sur CHAQUE réponse, même une erreur ou un fichier CSS.
func entetesDeSecurite(suivant http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", politiqueContenu)
		h.Set("X-Content-Type-Options", "nosniff") // le navigateur croit le Content-Type, ne devine jamais
		h.Set("X-Frame-Options", "DENY")           // frame-ancestors, pour les navigateurs plus anciens
		h.Set("Referrer-Policy", "no-referrer")    // un lien vers une offre ne dit pas d'où on vient
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		// HSTS : une fois venu en HTTPS (Caddy, V0.6), le navigateur refuse le HTTP pendant un an. Ignoré en HTTP.
		h.Set("Strict-Transport-Security", "max-age=31536000")
		suivant.ServeHTTP(w, r)
	})
}

// limiterTaille coupe le corps de chaque requête à tailleMaxRequete. http.MaxBytesReader ne lit rien
// d'avance : c'est la lecture du formulaire (ParseForm) qui échoue au-delà, avec une *http.MaxBytesError.
// Seuls l'envoi d'une pièce (POST …/pieces) et la restauration d'un export (POST /reglages/restaurer, V0.4)
// ont droit à tailleMaxEnvoi. Une autre adresse finissant par /pieces ne mène à rien (404, ou la connexion
// sans session) : son corps n'est jamais lu.
func limiterTaille(suivant http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		limite := int64(tailleMaxRequete)
		if r.Method == http.MethodPost && (strings.HasSuffix(r.URL.Path, "/pieces") || r.URL.Path == "/reglages/restaurer" || r.URL.Path == "/reglages/cv") {
			limite = tailleMaxEnvoi
		}
		r.Body = http.MaxBytesReader(w, r.Body, limite)
		suivant.ServeHTTP(w, r)
	})
}

// NouveauServeur rend le serveur HTTP, avec des délais partout. Sans eux, un client qui envoie ses en-têtes
// un octet par minute (attaque « Slowloris ») garderait une connexion ouverte pour toujours.
//   - ReadHeaderTimeout 5 s : pour recevoir les en-têtes ;
//   - ReadTimeout 15 s : pour toute la requête, corps compris ;
//   - WriteTimeout 30 s : pour écrire la réponse ;
//   - IdleTimeout 2 min : une connexion gardée ouverte (keep-alive) sans requête est fermée ;
//   - MaxHeaderBytes 16 Kio : les en-têtes de l'app (dont le cookie) font quelques centaines d'octets.
func NouveauServeur(adresse string, h http.Handler) *http.Server {
	return &http.Server{
		Addr:              adresse,
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    16 << 10,
		ErrorLog:          log.Default(),
	}
}
