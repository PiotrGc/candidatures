// Le texte d'UN mail reçu (V1.10), pour que Piotr réponde « oui », « non » ou « relance » sans quitter l'app. Choix de
// Piotr du 25/12/2026 : l'app peut lire ce texte, quand il ouvre la fiche, et ne le garde nulle part (ni base, ni fichier,
// ni journal). Le reste du suivi (suivi.go) ne lit toujours que des en-têtes.
//
// Utilisé par : internal/web/suivi.go (la fiche).
package brouillons

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"net/textproto"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
)

const (
	delaiTexte = 10 * time.Second // Piotr attend la page
	// shortcut: seul le début du mail est demandé, assez pour un texte placé avant les pièces jointes, comme partout ;
	// lire BODYSTRUCTURE si un jour un vrai mail arrive dans l'autre sens.
	debutDuMail = 256 << 10
	texteMax    = 20_000 // caractères affichés
	emboitesMax = 5      // un multipart dans un multipart dans…
)

// Les raisons de ne pas montrer un texte.
var (
	ErrMailIntrouvable = errors.New("ce mail n'est plus dans Gmail")
	ErrSansTexte       = errors.New("ce mail n'a pas de texte lisible")
)

// LireTexte retrouve le mail reçu de cette adresse à cet instant (ce que le suivi a noté) et rend son texte.
func LireTexte(ctx context.Context, c Compte, de string, le time.Time) (texte string, err error) {
	defer func() { err = sansAdresse(err) }()
	ctx, annuler := context.WithTimeout(ctx, delaiTexte)
	defer annuler()
	b, dossiers, err := connecter(ctx, c)
	if err != nil {
		return "", err
	}
	defer b.Fermer()
	defer context.AfterFunc(ctx, func() { b.conn.SetDeadline(time.Now()) })()
	if err := b.s.examiner(dossierRecus(dossiers)); err != nil {
		return "", err
	}
	// La veille : SINCE compte en jours, au fuseau du serveur.
	uids, err := b.s.uids([]string{"FROM " + chaine(de)}, le.AddDate(0, 0, -1))
	if err != nil {
		return "", err
	}
	for _, uid := range uids {
		trouve := false
		err := b.s.lireEntetes(uid, "FROM", func(arrivee time.Time, _ string, h mail.Header) {
			as := adressesDe(h, "From")
			trouve = len(as) > 0 && strings.EqualFold(as[0], de) && arrivee.Equal(le)
		})
		if err != nil {
			return "", err
		}
		if !trouve {
			continue // un autre mail de la même personne : son texte n'est pas demandé
		}
		var brut []byte
		err = b.s.fetch(uid, fmt.Sprintf("BODY.PEEK[]<0.%d>", debutDuMail), func(_ time.Time, _ string, contenu []byte) { brut = contenu })
		if err != nil {
			return "", err
		}
		return texteDuMail(brut)
	}
	return "", ErrMailIntrouvable
}

// texteDuMail rend le texte d'un mail brut, éventuellement coupé : la version simple, sinon la version HTML sans balises.
func texteDuMail(brut []byte) (string, error) {
	m, err := mail.ReadMessage(bytes.NewReader(brut))
	if err != nil {
		return "", ErrSansTexte
	}
	simple, enHTML := parties(textproto.MIMEHeader(m.Header), m.Body, 0)
	texte := aerer(simple)
	if texte == "" {
		texte = aerer(sansBalises(enHTML))
	}
	if texte == "" {
		return "", ErrSansTexte
	}
	return texte, nil
}

// parties descend dans le mail et rend le premier texte simple et le premier texte HTML. Les pièces jointes sont sautées.
// Les erreurs de lecture ne comptent pas : le mail est peut-être coupé, et ce qui a été lu suffit.
func parties(h textproto.MIMEHeader, corps io.Reader, profondeur int) (simple, enHTML string) {
	genre, options, err := mime.ParseMediaType(h.Get("Content-Type"))
	if err != nil {
		genre = "text/plain" // la valeur par défaut d'un mail sans type (RFC 2045)
	}
	if strings.HasPrefix(genre, "multipart/") && profondeur < emboitesMax {
		for r := multipart.NewReader(corps, options["boundary"]); strings.TrimSpace(simple) == ""; {
			p, err := r.NextRawPart()
			if err != nil {
				break
			}
			s, e := parties(p.Header, p, profondeur+1)
			simple = s
			if enHTML == "" {
				enHTML = e
			}
		}
		return simple, enHTML
	}
	jointe := strings.HasPrefix(strings.ToLower(h.Get("Content-Disposition")), "attachment")
	if jointe || genre != "text/plain" && genre != "text/html" {
		return "", ""
	}
	switch strings.ToLower(strings.TrimSpace(h.Get("Content-Transfer-Encoding"))) {
	case "quoted-printable":
		corps = quotedprintable.NewReader(corps)
	case "base64":
		corps = base64.NewDecoder(base64.StdEncoding, corps)
	}
	if !slices.Contains([]string{"", "utf-8", "us-ascii"}, strings.ToLower(options["charset"])) {
		corps, _ = decodeur.CharsetReader("", corps) // comme les objets : windows-1252 (suivi.go)
	}
	octets, _ := io.ReadAll(corps)
	if genre == "text/html" {
		return "", string(octets)
	}
	return string(octets), ""
}

var (
	// Un bloc jamais fermé va jusqu'à la fin (\z). Sans ça, un mail piégé, plein de blocs ouverts, ferait relire toute la
	// suite à chaque bloc : plus de 90 secondes mesurées pour 256 Ko.
	blocsCaches  = regexp.MustCompile(`(?is)<!--.*?(?:-->|\z)|<(?:head|style|script|title)\b.*?(?:</(?:head|style|script|title)\s*>|\z)`)
	blancs       = regexp.MustCompile(`\s+`)
	finsDeLigne  = regexp.MustCompile(`(?i)<(?:br|/p|/div|/tr|/li|/h[1-6])\b[^>]*>`)
	balises      = regexp.MustCompile(`<[^>]*>`)
	blancsDeBout = regexp.MustCompile(`[ \t]*\n[ \t]*`)
	lignesVides  = regexp.MustCompile(`\n{3,}`)
)

// sansBalises : le texte d'une page HTML, à peu près mis en lignes. Ce n'est PAS une protection : c'est html/template qui
// échappe le résultat à l'affichage.
func sansBalises(s string) string {
	s = blancs.ReplaceAllString(blocsCaches.ReplaceAllString(s, ""), " ")
	s = balises.ReplaceAllString(finsDeLigne.ReplaceAllString(s, "\n"), "")
	return html.UnescapeString(s)
}

// aerer nettoie un texte pour l'écran : ni caractère de contrôle, ni pile de lignes vides, texteMax caractères au plus.
func aerer(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return r
		case r == '\u00a0': // l'espace insécable, dont le HTML des mails est plein
			return ' '
		case unicode.IsControl(r) || r == unicode.ReplacementChar:
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, ""))
	s = strings.TrimSpace(lignesVides.ReplaceAllString(blancsDeBout.ReplaceAllString(s, "\n"), "\n\n"))
	if rs := []rune(s); len(rs) > texteMax {
		s = string(rs[:texteMax]) + "…"
	}
	return s
}
