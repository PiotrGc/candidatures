// La connexion : le mot de passe (lu dans un fichier secret), la limite d'essais, la session en cookie, et
// le garde (prive) qui renvoie vers la connexion toute requête sans session valide.
// Utilisé par : serveur.go (les routes), cmd/candidatures (LireMotDePasse).
// Les sessions sont gardées par internal/base/sessions.go, qui n'en voit que l'empreinte.
package web

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Les réglages de la connexion, choisis par Piotr le 07/12/2026.
const (
	maxEssais    = 5                   // mauvais mots de passe de suite avant le blocage
	dureeBlocage = 15 * time.Minute    // pendant ce temps, même le bon mot de passe est refusé
	dureeSession = 30 * 24 * time.Hour // une connexion vaut 30 jours, puis il faut se reconnecter
	longueurMin  = 12                  // caractères au moins dans le mot de passe
	tailleMaxMdp = 1024                // octets au plus dans le fichier secret
	nomCookie    = "__Host-session"
)

// Le préfixe « __Host- » du nom du cookie : le navigateur n'accepte ce cookie que s'il est Secure, posé
// par l'app elle-même, sans Domain et pour Path=/. Un autre site, même un sous-domaine, ne peut ni le lire
// ni l'écraser.

// LireMotDePasse lit le mot de passe dans le fichier secret chemin (un secret Docker, comme pour Grafana).
// Le retour à la ligne final, que laissent les éditeurs et `echo`, est retiré. Erreur si le fichier manque,
// fait plus de 1 Kio, ou si le mot de passe est trop court.
func LireMotDePasse(chemin string) (string, error) {
	f, err := os.Open(chemin)
	if err != nil {
		return "", fmt.Errorf("fichier du mot de passe : %w", err)
	}
	defer f.Close()
	// On lit un octet de plus que la limite : s'il est là, le fichier est trop gros.
	contenu, err := io.ReadAll(io.LimitReader(f, tailleMaxMdp+1))
	if err != nil {
		return "", fmt.Errorf("fichier du mot de passe : %w", err)
	}
	if len(contenu) > tailleMaxMdp {
		return "", fmt.Errorf("fichier du mot de passe : plus de %d octets, ce n'est pas un mot de passe", tailleMaxMdp)
	}
	mdp := strings.TrimRight(string(contenu), "\r\n")
	if err := verifierMotDePasse(mdp); err != nil {
		return "", err // jamais le texte lu avec une erreur : il pourrait finir dans un message
	}
	return mdp, nil
}

// verifierMotDePasse refuse un mot de passe trop court ou qui n'est pas du texte UTF-8.
func verifierMotDePasse(mdp string) error {
	if !utf8.ValidString(mdp) {
		return errors.New("le mot de passe n'est pas du texte UTF-8")
	}
	if utf8.RuneCountInString(mdp) < longueurMin {
		return fmt.Errorf("mot de passe trop court : %d caractères au moins", longueurMin)
	}
	return nil
}

// empreinteMotDePasse : le SHA-256 du mot de passe. On compare des empreintes, toujours de 32 octets,
// plutôt que les textes : la comparaison à temps constant ne révèle alors même pas la longueur.
func empreinteMotDePasse(mdp string) [32]byte { return sha256.Sum256([]byte(mdp)) }

// Limiteur compte les mauvais mots de passe. Il est global, pas par adresse IP : l'app n'a qu'un
// utilisateur, et derrière Caddy toutes les requêtes viennent de la même adresse. Il vit en mémoire : un
// redémarrage le remet à zéro (acceptable, redémarrer demande déjà l'accès au PC).
type Limiteur struct {
	mu           sync.Mutex
	echecs       int       // mauvais mots de passe de suite depuis le dernier succès ou blocage
	bloqueJusqua time.Time // zéro si pas de blocage
}

// Verdict : le résultat d'un essai.
type Verdict struct {
	OK       bool
	Restants int           // essais restants avant le blocage (si !OK et pas bloqué)
	Bloque   time.Duration // > 0 : bloqué, encore pour cette durée ; le mot de passe n'a pas été regardé
}

// Essayer fait un essai de connexion à l'instant maintenant. correct compare le mot de passe ; il n'est
// appelé que si l'app n'est pas bloquée.
// Tout se passe sous le verrou (mu) : vérifier le blocage, comparer, compter. Sans ça, 50 essais envoyés
// en même temps passeraient tous le contrôle avant que le premier échec soit compté (attaque S11 du kit).
func (l *Limiteur) Essayer(maintenant time.Time, correct func() bool) Verdict {
	l.mu.Lock()
	defer l.mu.Unlock()
	if reste := l.bloqueJusqua.Sub(maintenant); reste > 0 {
		return Verdict{Bloque: reste}
	}
	if correct() {
		l.echecs = 0
		return Verdict{OK: true}
	}
	l.echecs++
	if l.echecs >= maxEssais {
		// Blocage : le compteur repart de zéro pour l'après-blocage.
		l.echecs, l.bloqueJusqua = 0, maintenant.Add(dureeBlocage)
		return Verdict{Bloque: dureeBlocage}
	}
	return Verdict{Restants: maxEssais - l.echecs}
}

// pageConnexion affiche le formulaire. Déjà connecté : direction la liste.
func (a *App) pageConnexion(w http.ResponseWriter, r *http.Request) {
	if a.sessionValide(r) {
		http.Redirect(w, r, "/candidatures", http.StatusSeeOther)
		return
	}
	a.rendre(w, http.StatusOK, "connexion", pageConnexion{Titre: "Connexion"})
}

type pageConnexion struct {
	Titre  string
	Erreur string
}

// seConnecter vérifie le mot de passe. Bon : une nouvelle session (30 jours) et direction la liste, jamais
// une adresse donnée dans la requête (pas de redirection ouverte, S19). Mauvais : 401 et le nombre
// d'essais restants. Bloqué : 429 et l'en-tête Retry-After.
func (a *App) seConnecter(w http.ResponseWriter, r *http.Request) {
	if !a.lirePost(w, r) {
		return
	}
	saisie := empreinteMotDePasse(r.PostFormValue("mot_de_passe"))
	maintenant := a.maintenant()
	// subtle.ConstantTimeCompare compare tous les octets, quoi qu'il arrive : le temps de réponse ne dit
	// pas combien d'octets du début étaient bons (attaque temporelle).
	v := a.limiteur.Essayer(maintenant, func() bool {
		return subtle.ConstantTimeCompare(saisie[:], a.empreinte[:]) == 1
	})
	switch {
	case v.Bloque > 0:
		minutes := int(math.Ceil(v.Bloque.Minutes()))
		log.Printf("connexion : bloquée encore %d min", minutes)
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(v.Bloque.Seconds()))))
		a.rendre(w, http.StatusTooManyRequests, "connexion", pageConnexion{Titre: "Connexion",
			Erreur: fmt.Sprintf("Trop d'essais ratés. Réessaie dans %d minute%s.", minutes, pluriel(minutes))})
	case !v.OK:
		log.Printf("connexion : mauvais mot de passe (%d essai%s avant le blocage)", v.Restants, pluriel(v.Restants))
		a.rendre(w, http.StatusUnauthorized, "connexion", pageConnexion{Titre: "Connexion",
			Erreur: fmt.Sprintf("Mot de passe incorrect. Encore %d essai%s avant un blocage de 15 minutes.", v.Restants, pluriel(v.Restants))})
	default:
		if err := a.ouvrirSession(w, maintenant); err != nil {
			a.erreurInterne(w, err)
			return
		}
		http.Redirect(w, r, "/candidatures", http.StatusSeeOther)
	}
}

// ouvrirSession tire un jeton au hasard, en garde l'empreinte en base, et le donne au navigateur en cookie.
func (a *App) ouvrirSession(w http.ResponseWriter, maintenant time.Time) error {
	// rand.Text (crypto/rand, Go 1.24) : 26 caractères en base 32, soit 128 bits de hasard. Impossible à deviner.
	jeton := rand.Text()
	if err := a.base.PurgerSessions(maintenant); err != nil {
		log.Printf("purge des sessions expirées : %v", err) // du ménage : la connexion continue
	}
	expire := maintenant.Add(dureeSession)
	if err := a.base.CreerSession(empreinteJeton(jeton), expire); err != nil {
		return err
	}
	// HttpOnly : le JavaScript de la page ne peut pas lire le cookie (même une faille XSS ne le vole pas).
	// Secure : envoyé seulement en HTTPS (et sur localhost pour les essais).
	// SameSite=Strict : jamais envoyé quand la requête part d'un autre site ; c'est une seconde barrière
	// contre le CSRF, en plus de CrossOriginProtection.
	http.SetCookie(w, &http.Cookie{
		Name: nomCookie, Value: jeton, Path: "/", Expires: expire, MaxAge: int(dureeSession.Seconds()),
		HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode,
	})
	return nil
}

// empreinteJeton : le SHA-256 du jeton, en hexadécimal. C'est elle qui va en base, jamais le jeton.
// Un simple SHA-256 suffit (pas besoin d'un hachage lent comme pour un mot de passe) : le jeton est déjà
// 128 bits de hasard, impossible à retrouver par essais.
func empreinteJeton(jeton string) string {
	h := sha256.Sum256([]byte(jeton))
	return hex.EncodeToString(h[:])
}

// sessionValide dit si la requête porte le cookie d'une session qui existe et n'a pas expiré.
func (a *App) sessionValide(r *http.Request) bool {
	cookie, err := r.Cookie(nomCookie)
	if err != nil || cookie.Value == "" {
		return false
	}
	ok, err := a.base.SessionValide(empreinteJeton(cookie.Value), a.maintenant())
	if err != nil {
		log.Printf("session : %v", err)
		return false
	}
	return ok
}

// prive entoure une page qui demande d'être connecté. Sans session valide : 303 vers /connexion, quelle que
// soit la méthode, sans rien exécuter. Avec : la page, et « Cache-Control: no-store » pour qu'aucune donnée
// de candidature ne reste dans un cache (navigateur, proxy).
func (a *App) prive(page http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !a.sessionValide(r) {
			http.Redirect(w, r, "/connexion", http.StatusSeeOther)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		page(w, r)
	})
}

// seDeconnecter supprime la session en base et efface le cookie (MaxAge < 0 : « à supprimer tout de suite »).
func (a *App) seDeconnecter(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(nomCookie); err == nil {
		if err := a.base.SupprimerSession(empreinteJeton(cookie.Value)); err != nil {
			a.erreurInterne(w, err)
			return
		}
	}
	http.SetCookie(w, &http.Cookie{Name: nomCookie, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode})
	http.Redirect(w, r, "/connexion", http.StatusSeeOther)
}

// lirePost lit le formulaire envoyé. Trop gros (limiterTaille) : 413 ; mal formé : 400. Rend false si une
// réponse d'erreur est déjà partie.
func (a *App) lirePost(w http.ResponseWriter, r *http.Request) bool {
	if err := r.ParseForm(); err != nil {
		var tropGros *http.MaxBytesError
		if errors.As(err, &tropGros) {
			a.erreur(w, http.StatusRequestEntityTooLarge, "Trop gros", "Ce formulaire dépasse 256 Kio. Raccourcis les notes.")
		} else {
			a.erreur(w, http.StatusBadRequest, "Formulaire illisible", "Le formulaire envoyé est mal formé.")
		}
		return false
	}
	return true
}

// pluriel rend « s » au-delà de 1.
func pluriel(n int) string {
	if n > 1 {
		return "s"
	}
	return ""
}
