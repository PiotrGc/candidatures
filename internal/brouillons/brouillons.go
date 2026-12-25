// Package brouillons : préparer un mail de candidature et le ranger dans les Brouillons d'une adresse
// Gmail (V1.1). L'app n'envoie JAMAIS de mail : il n'y a ici aucun code SMTP. Piotr relit chaque brouillon
// dans Gmail et l'envoie lui-même ; le suivi des mails (suivi.go, V1.9) voit l'envoi, en lecture seule.
// Utilisé par : internal/web (la page des pistes et la fiche d'une candidature).
//
// Le client IMAP est écrit à la main, juste ce qu'il faut (RFC 9051) : LOGIN, LIST (pour trouver le dossier
// des brouillons par son attribut \Drafts, RFC 6154 : son nom change avec la langue), APPEND, LOGOUT ; et pour le
// suivi, EXAMINE, UID SEARCH et UID FETCH.
// Le mot de passe d'application ne sort jamais de cette fonction : ni journal, ni message d'erreur.
package brouillons

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/textproto"
	"slices"
	"strings"
	"time"
)

// Message compose un mail : le texte, et le CV en pièce jointe (PDF). de et a : des adresses e-mail.
// objet et corps : déjà personnalisés (Personnaliser). Rend le message au format RFC 5322, lignes en CRLF.
func Message(de, a, objet, corps, nomCV string, cv []byte, le time.Time) ([]byte, error) {
	if _, err := mail.ParseAddress(de); err != nil {
		return nil, fmt.Errorf("expéditeur : %w", err)
	}
	if _, err := mail.ParseAddress(a); err != nil {
		return nil, fmt.Errorf("destinataire : %w", err)
	}
	if strings.ContainsAny(objet, "\r\n") || strings.ContainsAny(de+a, "\r\n") {
		return nil, errors.New("l'objet et les adresses tiennent sur une ligne")
	}
	var corpsMIME bytes.Buffer
	m := multipart.NewWriter(&corpsMIME)
	id := make([]byte, 12)
	rand.Read(id)
	_, domaine, _ := strings.Cut(de, "@")
	entetes := strings.Join([]string{
		"From: " + de,
		"To: " + a,
		"Subject: " + mime.QEncoding.Encode("utf-8", objet),
		"Date: " + le.Format(time.RFC1123Z),
		"Message-ID: <" + base64.RawURLEncoding.EncodeToString(id) + "@" + domaine + ">",
		"MIME-Version: 1.0",
		`Content-Type: multipart/mixed; boundary="` + m.Boundary() + `"`,
	}, "\r\n") + "\r\n\r\n"

	texte, err := m.CreatePart(textproto.MIMEHeader{
		"Content-Type":              {"text/plain; charset=utf-8"},
		"Content-Transfer-Encoding": {"quoted-printable"},
	})
	if err != nil {
		return nil, err
	}
	qp := quotedprintable.NewWriter(texte)
	qp.Write([]byte(strings.ReplaceAll(strings.ReplaceAll(corps, "\r\n", "\n"), "\n", "\r\n")))
	qp.Close()

	if len(cv) > 0 {
		piece, err := m.CreatePart(textproto.MIMEHeader{
			"Content-Type":              {mime.FormatMediaType("application/pdf", map[string]string{"name": nomCV})},
			"Content-Disposition":       {mime.FormatMediaType("attachment", map[string]string{"filename": nomCV})},
			"Content-Transfer-Encoding": {"base64"},
		})
		if err != nil {
			return nil, err
		}
		enc := base64.StdEncoding.EncodeToString(cv)
		for len(enc) > 76 { // des lignes de 76 caractères au plus (RFC 2045)
			io.WriteString(piece, enc[:76]+"\r\n")
			enc = enc[76:]
		}
		io.WriteString(piece, enc+"\r\n")
	}
	m.Close()
	return append([]byte(entetes), corpsMIME.Bytes()...), nil
}

// Personnaliser remplace {entreprise} par le nom de l'entreprise, dans l'objet ou le corps du modèle.
func Personnaliser(modele, entreprise string) string {
	return strings.ReplaceAll(modele, "{entreprise}", entreprise)
}

// Compte : où ranger les brouillons. Serveur : « imap.gmail.com:993 ». Confiance : nil en vrai (les
// certificats du système) ; ceux du faux serveur dans les tests.
type Compte struct {
	Serveur, Adresse, MotDePasse string
	Confiance                    *tls.Config
}

// ErrPasDeBrouillons : le serveur n'a pas de dossier marqué \Drafts.
var ErrPasDeBrouillons = errors.New("aucun dossier de brouillons (\\Drafts) sur ce compte")

// Deposer range un seul message dans le dossier des brouillons du compte (la fiche d'une piste).
func Deposer(ctx context.Context, c Compte, message []byte) error {
	b, err := OuvrirBoite(ctx, c)
	if err != nil {
		return err
	}
	defer b.Fermer()
	return b.Ranger(message)
}

// Boite : une connexion ouverte au dossier des brouillons, pour en ranger plusieurs à la suite (V1.3 : jusqu'à
// 450 par jour). Une seule identification pour tous : 450 connexions de suite feraient bloquer le compte.
type Boite struct {
	conn    net.Conn
	s       *session
	dossier string
}

// Les délais : 30 s pour se connecter et trouver le dossier, puis 60 s par brouillon (un CV de quelques Mo).
const (
	delaiOuverture = 30 * time.Second
	delaiBrouillon = 60 * time.Second
)

// OuvrirBoite se connecte et trouve le dossier des brouillons (son attribut \Drafts).
func OuvrirBoite(ctx context.Context, c Compte) (*Boite, error) {
	b, dossiers, err := connecter(ctx, c)
	if err != nil {
		return nil, err
	}
	if b.dossier = dossierMarque(dossiers, `\drafts`); b.dossier == "" {
		b.conn.Close()
		return nil, ErrPasDeBrouillons
	}
	return b, nil
}

// connecter se connecte (TLS), s'identifie, et rend la liste des dossiers (les lignes LIST). Sert aux brouillons et au
// suivi des mails (suivi.go).
func connecter(ctx context.Context, c Compte) (*Boite, []string, error) {
	ctx, annuler := context.WithTimeout(ctx, delaiOuverture)
	defer annuler()
	hote, _, err := net.SplitHostPort(c.Serveur)
	if err != nil {
		return nil, nil, fmt.Errorf("serveur IMAP %q : %w", c.Serveur, err)
	}
	conf := &tls.Config{ServerName: hote, MinVersion: tls.VersionTLS12}
	if c.Confiance != nil {
		conf = c.Confiance.Clone()
		conf.ServerName = hote
	}
	d := tls.Dialer{Config: conf, NetDialer: &net.Dialer{Timeout: 10 * time.Second}}
	brut, err := d.DialContext(ctx, "tcp", c.Serveur)
	if err != nil {
		return nil, nil, fmt.Errorf("connexion IMAP : %w", err)
	}
	limite, _ := ctx.Deadline() // delaiOuverture, ou moins si l'appelant est pressé (texte.go)
	brut.SetDeadline(limite)
	b := &Boite{conn: brut, s: &session{r: bufio.NewReader(brut), w: brut}}
	dossiers, err := b.identifier(c)
	if err != nil {
		brut.Close()
		return nil, nil, err
	}
	return b, dossiers, nil
}

// identifier : l'accueil du serveur, l'identification, puis la liste des dossiers.
func (b *Boite) identifier(c Compte) ([]string, error) {
	s := b.s
	if ligne, err := s.lire(); err != nil || !strings.HasPrefix(ligne, "* OK") {
		return nil, fmt.Errorf("accueil IMAP inattendu : %q %v", tronquer(ligne), err)
	}
	if _, err := s.commande("LOGIN " + chaine(c.Adresse) + " " + chaine(c.MotDePasse)); err != nil {
		// Jamais le texte de la réponse du serveur : il pourrait citer la commande, donc le mot de passe.
		var refus erreurServeur
		if errors.As(err, &refus) {
			return nil, errors.New("connexion IMAP refusée : vérifie l'adresse et le mot de passe d'application")
		}
		return nil, fmt.Errorf("connexion IMAP interrompue pendant l'identification : %w", err) // réseau, délai
	}
	return s.commande(`LIST "" "*"`)
}

// Ranger range le message dans le dossier des brouillons, marqué \Draft.
func (b *Boite) Ranger(message []byte) error {
	b.conn.SetDeadline(time.Now().Add(delaiBrouillon))
	s := b.s
	// APPEND avec un « littéral » : on annonce la taille, le serveur répond « + », puis on envoie le message.
	s.n++
	tag := fmt.Sprintf("A%03d", s.n)
	if _, err := fmt.Fprintf(s.w, "%s APPEND %s (\\Draft) {%d}\r\n", tag, chaine(b.dossier), len(message)); err != nil {
		return err
	}
	// Le serveur répond « + » pour recevoir le message ; des lignes « * » peuvent venir avant.
	for {
		ligne, err := s.lire()
		if err != nil {
			return fmt.Errorf("APPEND : %w", err)
		}
		if strings.HasPrefix(ligne, "+") {
			break
		}
		if strings.HasPrefix(ligne, tag+" ") {
			return fmt.Errorf("APPEND refusé : %q", tronquer(ligne))
		}
	}
	if _, err := s.w.Write(append(message, '\r', '\n')); err != nil {
		return err
	}
	if _, err := s.attendre(tag); err != nil {
		return fmt.Errorf("APPEND : %w", err)
	}
	return nil
}

// Fermer dit au revoir au serveur (LOGOUT, 5 s au plus) et ferme la connexion.
func (b *Boite) Fermer() {
	b.conn.SetDeadline(time.Now().Add(5 * time.Second))
	b.s.commande("LOGOUT")
	b.conn.Close()
}

// session : une conversation IMAP, commande après commande.
type session struct {
	r *bufio.Reader
	w io.Writer
	n int
}

func (s *session) lire() (string, error) {
	ligne, err := s.r.ReadString('\n')
	return strings.TrimRight(ligne, "\r\n"), err
}

// commande envoie une commande et rend les lignes « * … » reçues avant sa réponse. Erreur si la réponse
// n'est pas OK.
func (s *session) commande(cmd string) ([]string, error) {
	s.n++
	tag := fmt.Sprintf("A%03d", s.n)
	if _, err := fmt.Fprintf(s.w, "%s %s\r\n", tag, cmd); err != nil {
		return nil, err
	}
	return s.attendre(tag)
}

func (s *session) attendre(tag string) ([]string, error) {
	var lignes []string
	for {
		ligne, err := s.lire()
		if err != nil {
			return nil, err
		}
		if strings.HasPrefix(ligne, tag+" ") {
			if strings.HasPrefix(ligne[len(tag)+1:], "OK") {
				return lignes, nil
			}
			return nil, erreurServeur{tronquer(ligne[len(tag)+1:])}
		}
		lignes = append(lignes, ligne)
	}
}

// erreurServeur : une réponse NO ou BAD du serveur (et non une coupure du réseau).
type erreurServeur struct{ texte string }

func (e erreurServeur) Error() string { return fmt.Sprintf("réponse IMAP : %q", e.texte) }

// dossierMarque : le nom du dossier dont la ligne LIST porte cet attribut (en minuscules : \drafts, \sent, \all).
// « * LIST (\HasNoChildren \Drafts) "/" "[Gmail]/Brouillons" » → [Gmail]/Brouillons.
func dossierMarque(lignes []string, attribut string) string {
	for _, l := range lignes {
		if !strings.HasPrefix(l, "* LIST (") {
			continue
		}
		attributs, reste, ok := strings.Cut(l[len("* LIST ("):], ")")
		if !ok || !slices.Contains(strings.Fields(strings.ToLower(attributs)), attribut) {
			continue
		}
		reste = strings.TrimSpace(reste)
		// Le séparateur (« "/" » ou NIL), puis le nom, entre guillemets ou non.
		if strings.HasPrefix(reste, `"`) {
			if i := strings.Index(reste[1:], `"`); i >= 0 {
				reste = strings.TrimSpace(reste[i+2:])
			}
		} else if sep, apres, ok := strings.Cut(reste, " "); ok && strings.EqualFold(sep, "NIL") {
			reste = strings.TrimSpace(apres)
		}
		if len(reste) >= 2 && strings.HasPrefix(reste, `"`) && strings.HasSuffix(reste, `"`) {
			return strings.NewReplacer(`\"`, `"`, `\\`, `\`).Replace(reste[1 : len(reste)-1])
		}
		return reste
	}
	return ""
}

// chaine : une chaîne IMAP entre guillemets, avec \ et " échappés. Un retour à la ligne y est interdit : il
// terminerait la commande.
func chaine(s string) string {
	s = strings.NewReplacer("\r", "", "\n", "").Replace(s)
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

func tronquer(s string) string {
	if len(s) > 120 {
		return s[:120] + "…"
	}
	return s
}
