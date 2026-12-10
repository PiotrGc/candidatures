// Ouvrir des pages du web, prudemment (V1.1). L'app ouvre des adresses qu'elle n'a pas choisies : le site
// deviné d'une entreprise, puis les liens de ses pages. C'est le risque S14 de la fiche 08 (SSRF) : une
// page piégée pourrait la faire frapper à une adresse interne (le homelab, le tailnet, la box). Donc :
//   - HTTPS seulement, port 443, au plus 3 redirections, 8 s en tout, 1 Mio lu au plus, du HTML seulement ;
//   - l'adresse IP est vérifiée AU MOMENT DE LA CONNEXION (Dialer.Control), après la résolution DNS et pour
//     chaque redirection : un nom qui pointe vers 127.0.0.1, ou qui change entre deux résolutions (« DNS
//     rebinding »), est refusé quand même ;
//   - une requête à la fois, avec une pause, un User-Agent honnête (le nom de l'app et l'URL du dépôt), et
//     robots.txt respecté.
//
// Utilisé par : api.go (l'API recherche-entreprises) et chercheur.go (les sites des entreprises).
package pistes

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Agent : le User-Agent de l'app. Un robot qui dit qui il est et où lire son code.
const Agent = "candidatures/1.1 (+https://github.com/PiotrGc/candidatures)"

// Les limites d'une page.
const (
	tailleMax      = 1 << 20 // 1 Mio : une page d'accueil fait rarement plus ; au-delà, le début suffit
	delaiTotal     = 8 * time.Second
	redirectsMax   = 3
	pauseParDefaut = 700 * time.Millisecond // l'API accepte 7 appels par seconde ; les sites, bien moins
)

// Les erreurs de Lire.
var (
	ErrAdresseInterdite = errors.New("adresse interdite (interne, privée, ou pas en HTTPS sur le port 443)")
	ErrPasDuHTML        = errors.New("pas une page HTML")
	ErrRobots           = errors.New("refusé par robots.txt")
)

// plagesInterdites : en plus des adresses privées, de bouclage et locales au lien (reconnues par netip).
var plagesInterdites = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),       // « ce réseau »
	netip.MustParsePrefix("100.64.0.0/10"),   // le partage d'adresses des opérateurs, et Tailscale
	netip.MustParsePrefix("192.0.0.0/24"),    // réservé (IETF)
	netip.MustParsePrefix("192.0.2.0/24"),    // documentation
	netip.MustParsePrefix("198.18.0.0/15"),   // tests de performance
	netip.MustParsePrefix("198.51.100.0/24"), // documentation
	netip.MustParsePrefix("203.0.113.0/24"),  // documentation
	netip.MustParsePrefix("240.0.0.0/4"),     // réservé, et la diffusion 255.255.255.255
	netip.MustParsePrefix("64:ff9b::/96"),    // NAT64 : une adresse IPv4 cachée dans une IPv6
	netip.MustParsePrefix("64:ff9b:1::/48"),  // NAT64 local
	netip.MustParsePrefix("2002::/16"),       // 6to4 : une adresse IPv4 cachée dans une IPv6
	netip.MustParsePrefix("2001::/32"),       // Teredo, idem
	netip.MustParsePrefix("::/96"),           // IPv4 « compatible » (ancien), idem
	netip.MustParsePrefix("fec0::/10"),       // ancien « site local »
	netip.MustParsePrefix("192.88.99.0/24"),  // ancien relais 6to4
	netip.MustParsePrefix("2001:db8::/32"),   // documentation
}

// AdresseInterdite dit si l'app doit refuser de se connecter à ip : tout ce qui n'est pas une adresse
// publique d'Internet.
func AdresseInterdite(ip netip.Addr) bool {
	ip = ip.Unmap() // « ::ffff:127.0.0.1 » est 127.0.0.1
	if !ip.IsValid() || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() ||
		ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}
	for _, p := range plagesInterdites {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

// autorisee : la règle par défaut, pour une connexion vers ip:port.
func autorisee(ip netip.Addr, port string) bool { return port == "443" && !AdresseInterdite(ip) }

// Navigateur : ouvre des pages une à une. Un seul par app : sa pause et son verrou valent pour toutes les
// recherches.
type Navigateur struct {
	client *http.Client
	pause  time.Duration
	mu     sync.Mutex // une requête à la fois
	robots map[string][]string
}

// NouveauNavigateur : le navigateur de l'app, avec la règle des adresses par défaut.
func NouveauNavigateur() *Navigateur { return nouveau(autorisee, nil, pauseParDefaut) }

// nouveau : le navigateur, avec une autre règle d'adresses et d'autres certificats de confiance (les tests,
// qui servent leurs pages sur 127.0.0.1).
func nouveau(regle func(netip.Addr, string) bool, confiance *tls.Config, pause time.Duration) *Navigateur {
	dialer := &net.Dialer{
		Timeout: 5 * time.Second,
		// Control est appelé juste avant chaque connexion, avec l'adresse IP déjà résolue : c'est le seul
		// endroit où vérifier vaut quelque chose (le nom peut pointer ailleurs entre deux résolutions).
		Control: func(_, adresse string, _ syscall.RawConn) error {
			hote, port, err := net.SplitHostPort(adresse)
			if err != nil {
				return ErrAdresseInterdite
			}
			ip, err := netip.ParseAddr(hote)
			if err != nil || !regle(ip, port) {
				return ErrAdresseInterdite
			}
			return nil
		},
	}
	transport := &http.Transport{
		Proxy:                  nil, // jamais un proxy de l'environnement
		DialContext:            dialer.DialContext,
		TLSHandshakeTimeout:    5 * time.Second,
		ResponseHeaderTimeout:  5 * time.Second,
		MaxResponseHeaderBytes: 64 << 10,
		MaxIdleConns:           4,
		IdleConnTimeout:        30 * time.Second,
		ForceAttemptHTTP2:      true,
	}
	if confiance != nil {
		transport.TLSClientConfig = confiance
	}
	return &Navigateur{
		pause:  pause,
		robots: map[string][]string{},
		client: &http.Client{
			Transport: transport,
			Timeout:   delaiTotal,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) > redirectsMax {
					return fmt.Errorf("plus de %d redirections", redirectsMax)
				}
				if req.URL.Scheme != "https" {
					return ErrAdresseInterdite
				}
				return nil
			},
		},
	}
}

// obtenir : une requête GET, sans les règles de robots.txt. Rend le corps (1 Mio au plus) et l'adresse
// finale (après les redirections).
func (n *Navigateur) obtenir(ctx context.Context, adresse, accepte string) ([]byte, *url.URL, int, string, error) {
	u, err := url.Parse(adresse)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return nil, nil, 0, "", ErrAdresseInterdite
	}
	n.mu.Lock()
	defer func() {
		time.Sleep(n.pause) // la pause, avant de rendre la main à la requête suivante
		n.mu.Unlock()
	}()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, nil, 0, "", err
	}
	req.Header.Set("User-Agent", Agent)
	req.Header.Set("Accept", accepte)
	req.Header.Set("Accept-Language", "fr")
	res, err := n.client.Do(req)
	if err != nil {
		return nil, nil, 0, "", err
	}
	defer res.Body.Close()
	corps, err := io.ReadAll(io.LimitReader(res.Body, tailleMax))
	return corps, res.Request.URL, res.StatusCode, res.Header.Get("Content-Type"), err
}

// Lire : une page HTML. Refusée si robots.txt de son site l'interdit à l'app, si elle ne répond pas 200,
// ou si ce n'est pas du HTML.
func (n *Navigateur) Lire(ctx context.Context, adresse string) (string, *url.URL, error) {
	u, err := url.Parse(adresse)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return "", nil, ErrAdresseInterdite
	}
	if err := n.permis(ctx, u); err != nil {
		return "", nil, err
	}
	corps, finale, statut, typ, err := n.obtenir(ctx, adresse, "text/html")
	switch {
	case err != nil:
		return "", nil, err
	case statut != http.StatusOK:
		return "", nil, fmt.Errorf("réponse %d", statut)
	case !strings.Contains(strings.ToLower(typ), "text/html"):
		return "", nil, ErrPasDuHTML
	}
	// Une redirection peut avoir mené ailleurs : robots.txt de l'arrivée compte aussi.
	if finale.Host != u.Host {
		if err := n.permis(ctx, finale); err != nil {
			return "", nil, err
		}
	}
	return string(corps), finale, nil
}

// permis : robots.txt du site autorise-t-il l'app à lire cette page ? Lu une fois par site (RFC 9309) :
//   - 200 : ses règles ; 4xx (pas de robots.txt) : tout est permis ;
//   - 5xx, ou le site ne répond pas : rien n'est permis (et on ne relit pas un site mort) ;
//   - le délai de la recherche est passé : pas de décision gardée pour ce site.
func (n *Navigateur) permis(ctx context.Context, u *url.URL) error {
	n.mu.Lock()
	interdits, connu := n.robots[u.Host]
	n.mu.Unlock()
	if !connu {
		corps, _, statut, _, err := n.obtenir(ctx, "https://"+u.Host+"/robots.txt", "text/plain")
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case err != nil:
			n.mu.Lock()
			n.robots[u.Host] = []string{"/"} // un site injoignable : pas la peine de le relire
			n.mu.Unlock()
			return err // la vraie raison (adresse interdite, site mort), plutôt que « robots.txt »
		case statut >= 500:
			interdits = []string{"/"}
		case statut == http.StatusOK:
			interdits = LireRobots(string(corps), "candidatures")
		}
		n.mu.Lock()
		n.robots[u.Host] = interdits
		n.mu.Unlock()
	}
	chemin := u.EscapedPath()
	if chemin == "" {
		chemin = "/"
	}
	for _, i := range interdits {
		if strings.HasPrefix(chemin, i) {
			return ErrRobots
		}
	}
	return nil
}

// LireRobots : les débuts de chemin interdits à l'agent nom par ce robots.txt. Le groupe qui le nomme
// l'emporte sur le groupe « * ». Assez de protocole pour être poli (Disallow), sans jokers ni Allow.
func LireRobots(texte, nom string) []string {
	groupes := map[string][]string{}
	var agents []string
	enAgents := false
	s := bufio.NewScanner(strings.NewReader(texte))
	for s.Scan() {
		ligne, _, _ := strings.Cut(s.Text(), "#")
		cle, valeur, ok := strings.Cut(ligne, ":")
		if !ok {
			continue
		}
		cle, valeur = strings.ToLower(strings.TrimSpace(cle)), strings.TrimSpace(valeur)
		switch cle {
		case "user-agent":
			if !enAgents {
				agents = nil
			}
			agents = append(agents, strings.ToLower(valeur))
			enAgents = true
		case "disallow":
			enAgents = false
			for _, a := range agents {
				if _, ok := groupes[a]; !ok {
					groupes[a] = []string{}
				}
				if valeur != "" {
					groupes[a] = append(groupes[a], valeur)
				}
			}
		default:
			enAgents = false
		}
	}
	if g, ok := groupes[strings.ToLower(nom)]; ok {
		return g
	}
	return groupes["*"]
}
