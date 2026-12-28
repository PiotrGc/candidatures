// Le suivi des mails (V1.9) : retrouver dans Gmail les candidatures envoyées, les réponses et les adresses invalides, pour
// que Piotr n'ait plus à le noter à la main. Choix de Piotr du 25/12/2026, qui remplace « aucun programme ne lit ma
// boîte mail ». Ce que ce code a le droit de faire tient en trois règles :
//   - lecture seule : les dossiers sont ouverts par EXAMINE (jamais SELECT), les en-têtes lus par BODY.PEEK, qui ne
//     marque pas un mail comme lu ;
//   - seulement les entreprises suivies : c'est Gmail qui cherche, par adresse, par domaine, ou dans la conversation d'un
//     mail envoyé à l'une d'elles (V1.12). L'app ne reçoit rien des autres mails. Une exception : des avis de non-distribution, elle lit l'adresse en échec, la date et l'objet ;
//   - jamais le texte d'un mail : seulement expéditeur, destinataires, objet, date, et « réponse automatique ». Le texte
//     d'une réponse ne se lit que quand Piotr ouvre la fiche (V1.10, texte.go).
//
// Utilisé par : internal/web/suivi.go. Le client IMAP est celui de brouillons.go.
package brouillons

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/mail"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Recu : un mail reçu d'une entreprise suivie, ou l'avis que le mail n'est jamais arrivé (Echec).
type Recu struct {
	Le        time.Time
	De, Objet string
	Echec     bool
}

// Releve : ce qui a été trouvé, par adresse suivie, du plus ancien au plus récent.
type Releve struct {
	Envoyes map[string][]time.Time
	Recus   map[string][]Recu
}

const (
	delaiReleve     = 3 * time.Minute
	parRecherche    = 20      // adresses par commande SEARCH : une ligne IMAP doit rester courte
	parLecture      = 100     // mails par commande FETCH
	tailleMaxEntete = 1 << 20 // au-delà, ce n'est pas un en-tête
	// avisGmail : le seul expéditeur cru pour une adresse invalide. N'importe qui peut écrire « mailer-daemon@ailleurs » ;
	// une imitation de celui-ci, Gmail la met dans le spam, que l'app ne lit pas.
	avisGmail = "mailer-daemon@googlemail.com"
)

// fournisseurs : les domaines que des milliers de gens partagent. Une entreprise en « @gmail.com » ne se reconnaît qu'à
// son adresse entière : chercher le domaine ramènerait tous les mails de tout le monde.
var fournisseurs = map[string]bool{"gmail.com": true, "googlemail.com": true, "outlook.com": true, "outlook.fr": true,
	"hotmail.com": true, "hotmail.fr": true, "live.com": true, "live.fr": true, "msn.com": true, "yahoo.com": true, "yahoo.fr": true,
	"orange.fr": true, "wanadoo.fr": true, "free.fr": true, "sfr.fr": true, "neuf.fr": true, "bbox.fr": true, "numericable.fr": true,
	"laposte.net": true, "icloud.com": true, "me.com": true, "gmx.fr": true, "gmx.com": true, "aol.com": true,
	"proton.me": true, "protonmail.com": true, "ovh.net": true,
	// V1.12 : les logiciels et les sites de recrutement, partagés par des milliers d'entreprises.
	// shortcut: les plus courants ; en ajouter un si une réponse apparaît sur la fiche d'une autre entreprise.
	"smartrecruiters.com": true, "teamtailor-mail.com": true, "welcomekit.co": true, "welcometothejungle.com": true,
	"greenhouse.io": true, "greenhouse-mail.io": true, "lever.co": true, "hire.lever.co": true, "workable.com": true,
	"workablemail.com": true, "recruitee.com": true, "flatchr.io": true, "taleez.com": true, "indeed.com": true,
	"indeedemail.com": true, "linkedin.com": true, "hellowork.com": true}

// domainePropre rend le domaine d'une adresse, ou « » s'il est partagé.
func domainePropre(adresse string) string {
	_, domaine, _ := strings.Cut(strings.ToLower(adresse), "@")
	if fournisseurs[domaine] {
		return ""
	}
	return domaine
}

// Relever cherche les mails liés à ces adresses depuis un jour donné.
func Relever(ctx context.Context, c Compte, adresses []string, depuis time.Time) (r Releve, err error) {
	r = Releve{Envoyes: map[string][]time.Time{}, Recus: map[string][]Recu{}}
	if len(adresses) == 0 {
		return r, nil
	}
	defer func() { err = sansAdresse(err) }()
	b, dossiers, err := connecter(ctx, c)
	if err != nil {
		return r, err
	}
	defer b.Fermer()
	b.conn.SetDeadline(time.Now().Add(delaiReleve))
	// L'arrêt de l'app coupe la connexion : la lecture en cours rend une erreur au lieu de bloquer.
	defer context.AfterFunc(ctx, func() { b.conn.SetDeadline(time.Now()) })()

	envoyes := dossierMarque(dossiers, `\sent`)
	if envoyes == "" {
		return r, errors.New(`aucun dossier de messages envoyés (\Sent) sur ce compte`)
	}

	// 1. Les envois, et la conversation de chacun.
	fils := map[string][]string{}
	if err := b.s.examiner(envoyes); err != nil {
		return r, err
	}
	for lot := range slices.Chunk(adresses, parRecherche) {
		criteres := make([]string, len(lot))
		for i, a := range lot {
			criteres[i] = "TO " + chaine(a)
		}
		err := b.s.chercher(criteres, depuis, "TO CC BCC", func(le time.Time, fil string, h mail.Header) {
			for _, a := range lot {
				if slices.ContainsFunc(append(adressesDe(h, "To"), append(adressesDe(h, "Cc"), adressesDe(h, "Bcc")...)...),
					func(d string) bool { return strings.EqualFold(d, a) }) {
					r.Envoyes[a] = append(r.Envoyes[a], le)
					if fil != "" && !slices.Contains(fils[a], fil) {
						fils[a] = append(fils[a], fil)
					}
				}
			}
		})
		if err != nil {
			return r, err
		}
	}

	// 2. Les réponses : de l'adresse écrite, de quelqu'un d'autre dans l'entreprise, ou d'ailleurs (un cabinet, un logiciel
	// de recrutement) dans la même conversation.
	if err := b.s.examiner(dossierRecus(dossiers)); err != nil {
		return r, err
	}
	for lot := range slices.Chunk(adresses, parRecherche) {
		var criteres []string
		for _, a := range lot {
			if d := domainePropre(a); d != "" {
				criteres = append(criteres, "FROM "+chaine("@"+d))
			} else {
				criteres = append(criteres, "FROM "+chaine(a))
			}
			for _, fil := range fils[a] {
				criteres = append(criteres, "X-GM-THRID "+fil)
			}
		}
		err := b.s.chercher(criteres, depuis, "FROM SUBJECT AUTO-SUBMITTED", func(le time.Time, fil string, h mail.Header) {
			// RFC 3834 : un accusé de réception automatique le dit. Ce n'est pas une réponse.
			if auto := strings.ToLower(strings.TrimSpace(h.Get("Auto-Submitted"))); auto != "" && auto != "no" {
				return
			}
			de := adressesDe(h, "From")
			if len(de) == 0 || strings.EqualFold(de[0], c.Adresse) || strings.EqualFold(de[0], avisGmail) {
				return // moi, ou un avis de Gmail rangé dans la conversation : l'étape 3 s'en occupe
			}
			for _, a := range lot {
				if strings.EqualFold(de[0], a) || domainePropre(a) != "" && domainePropre(a) == domainePropre(de[0]) ||
					slices.Contains(fils[a], fil) {
					r.Recus[a] = append(r.Recus[a], Recu{Le: le, De: propre(de[0], 254), Objet: objetLisible(h)})
				}
			}
		})
		if err != nil {
			return r, err
		}
	}

	// 3. Les adresses invalides : Gmail les nomme dans un en-tête de son avis de non-distribution.
	err = b.s.chercher([]string{"FROM " + chaine(avisGmail)}, depuis, "FROM X-FAILED-RECIPIENTS SUBJECT", func(le time.Time, _ string, h mail.Header) {
		if de := adressesDe(h, "From"); len(de) != 1 || !strings.EqualFold(de[0], avisGmail) {
			return
		}
		if strings.Contains(h.Get("Subject"), "(Delay)") {
			return // seulement un retard : Gmail réessaie encore. L'échec, s'il vient, aura son propre avis.
		}
		for d := range strings.SplitSeq(h.Get("X-Failed-Recipients"), ",") {
			for _, a := range adresses {
				if strings.EqualFold(strings.TrimSpace(d), a) {
					r.Recus[a] = append(r.Recus[a], Recu{Le: le, Echec: true})
				}
			}
		}
	})
	for a := range r.Envoyes {
		slices.SortFunc(r.Envoyes[a], time.Time.Compare)
	}
	for a := range r.Recus {
		slices.SortFunc(r.Recus[a], func(x, y Recu) int { return x.Le.Compare(y.Le) })
	}
	return r, err
}

// decodeur lit les mots encodés des en-têtes. Go ne connaît que l'UTF-8 et l'ISO-8859-1 ; Outlook écrit encore en
// windows-1252, et un nom illisible (« André ») ferait perdre l'adresse avec lui.
// shortcut: les autres alphabets sont lus comme du windows-1252, donc un objet en grec ou en chinois est illisible (l'adresse,
// elle, reste juste) ; passer à golang.org/x/text si une entreprise écrit un jour ainsi.
var decodeur = mime.WordDecoder{CharsetReader: func(_ string, entree io.Reader) (io.Reader, error) {
	octets, err := io.ReadAll(entree)
	runes := make([]rune, len(octets))
	for i, o := range octets {
		runes[i] = rune(o)
	}
	return strings.NewReader(ponctuation1252.Replace(string(runes))), err
}}

// ponctuation1252 : les signes courants que windows-1252 range là où l'ISO-8859-1 a des caractères de contrôle.
var ponctuation1252 = strings.NewReplacer("\u0080", "€", "\u0085", "…", "\u0091", "‘", "\u0092", "’", "\u0093", "“", "\u0094", "”",
	"\u0096", "–", "\u0097", "—", "\u009c", "œ")

// dossierRecus : « Tous les messages », qui retrouve aussi une réponse archivée ; sinon, la boîte de réception.
func dossierRecus(dossiers []string) string {
	if tous := dossierMarque(dossiers, `\all`); tous != "" {
		return tous
	}
	return "INBOX"
}

// sansAdresse : le refus d'un serveur peut citer la commande, donc une adresse suivie, qui ne va jamais dans le journal.
func sansAdresse(err error) error {
	var refus erreurServeur
	if errors.As(err, &refus) {
		return errors.New("Gmail a refusé une commande de lecture")
	}
	return err
}

// adressesDe rend les adresses d'un en-tête, sans les noms. Un en-tête illisible ne donne rien.
func adressesDe(h mail.Header, nom string) []string {
	liste, err := (&mail.AddressParser{WordDecoder: &decodeur}).ParseList(h.Get(nom))
	if err != nil {
		return nil
	}
	var as []string
	for _, a := range liste {
		as = append(as, a.Address)
	}
	return as
}

// objetLisible décode l'objet (« =?utf-8?q?… ») et le rend sur une ligne, borné : il vient d'un inconnu.
func objetLisible(h mail.Header) string {
	objet, err := decodeur.DecodeHeader(h.Get("Subject"))
	if err != nil {
		objet = h.Get("Subject")
	}
	return propre(objet, 200)
}

// propre retire les caractères de contrôle et l'UTF-8 invalide, et coupe à max caractères.
func propre(s string, max int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == unicode.ReplacementChar {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, ""))
	if rs := []rune(s); len(rs) > max {
		s = string(rs[:max])
	}
	return s
}

// ---------- Les commandes IMAP de lecture ----------

// examiner ouvre un dossier en LECTURE SEULE (RFC 9051 § 6.3.3) : le serveur refuserait toute modification.
func (s *session) examiner(dossier string) error {
	_, err := s.commande("EXAMINE " + chaine(dossier))
	return err
}

// chercher trouve les mails qui passent AU MOINS UN des critères depuis ce jour, et passe à voir leur date d'arrivée, le
// numéro de leur conversation et les en-têtes demandés, rien d'autre.
func (s *session) chercher(criteres []string, depuis time.Time, entetes string, voir func(time.Time, string, mail.Header)) error {
	uids, err := s.uids(criteres, depuis)
	if err != nil {
		return err
	}
	for lot := range slices.Chunk(uids, parLecture) {
		if err := s.lireEntetes(strings.Join(lot, ","), entetes, voir); err != nil {
			return err
		}
	}
	return nil
}

// uids rend les numéros (UID) des mails qui passent au moins un des critères depuis ce jour.
func (s *session) uids(criteres []string, depuis time.Time) ([]string, error) {
	// OR prend exactement deux critères : pour trois, OR a OR b c.
	requete := "UID SEARCH SINCE " + depuis.Format("2-Jan-2006") + " " + strings.Repeat("OR ", len(criteres)-1) + strings.Join(criteres, " ")
	lignes, err := s.commande(requete)
	if err != nil {
		return nil, err
	}
	var uids []string
	for _, l := range lignes {
		if reste, ok := strings.CutPrefix(l, "* SEARCH"); ok {
			for u := range strings.FieldsSeq(reste) {
				if _, err := strconv.ParseUint(u, 10, 32); err != nil {
					return nil, fmt.Errorf("réponse SEARCH inattendue : %q", tronquer(l))
				}
				uids = append(uids, u)
			}
		}
	}
	return uids, nil
}

var (
	dateArrivee = regexp.MustCompile(`INTERNALDATE "([^"]{1,40})"`)
	litteral    = regexp.MustCompile(`\{([0-9]{1,9})\}$`)
	// filGmail : le numéro de conversation, une extension d'IMAP propre à Gmail (developers.google.com, « IMAP Extensions »).
	filGmail = regexp.MustCompile(`X-GM-THRID ([0-9]{1,20})`)
)

// lireEntetes passe à voir la date d'arrivée, la conversation et les en-têtes demandés de ces mails.
func (s *session) lireEntetes(uids, entetes string, voir func(time.Time, string, mail.Header)) error {
	return s.fetch(uids, "BODY.PEEK[HEADER.FIELDS ("+entetes+")]", func(le time.Time, fil string, contenu []byte) {
		// La ligne vide de fin d'en-têtes est ajoutée au cas où aucun en-tête demandé n'existe.
		if m, err := mail.ReadMessage(bytes.NewReader(append(contenu, "\r\n\r\n"...))); err == nil {
			voir(le, fil, m.Header)
		}
	})
}

// fetch : UID FETCH d'un morceau de ces mails, leur date d'arrivée et leur conversation. Chaque réponse contient un « littéral » : la ligne
// finit par {taille}, puis viennent autant d'octets, puis la fin de la ligne. La date peut être avant ou après.
func (s *session) fetch(uids, morceau string, voir func(time.Time, string, []byte)) error {
	s.n++
	tag := fmt.Sprintf("A%03d", s.n)
	if _, err := fmt.Fprintf(s.w, "%s UID FETCH %s (INTERNALDATE X-GM-THRID %s)\r\n", tag, uids, morceau); err != nil {
		return err
	}
	for {
		ligne, err := s.lire()
		if err != nil {
			return err
		}
		if reste, ok := strings.CutPrefix(ligne, tag+" "); ok {
			if !strings.HasPrefix(reste, "OK") {
				return erreurServeur{tronquer(reste)}
			}
			return nil
		}
		var contenu []byte
		for m := litteral.FindStringSubmatch(ligne); m != nil; m = litteral.FindStringSubmatch(ligne) {
			taille, _ := strconv.Atoi(m[1])
			if taille > tailleMaxEntete {
				return errors.New("réponse IMAP démesurée")
			}
			octets := make([]byte, taille)
			if _, err := io.ReadFull(s.r, octets); err != nil {
				return err
			}
			contenu = append(contenu, octets...)
			suite, err := s.lire()
			if err != nil {
				return err
			}
			ligne = strings.TrimSuffix(ligne, m[0]) + suite
		}
		date := dateArrivee.FindStringSubmatch(ligne)
		if contenu == nil || date == nil {
			continue // une autre ligne « * », par exemple l'arrivée d'un nouveau mail
		}
		le, err := time.Parse("_2-Jan-2006 15:04:05 -0700", date[1])
		if err != nil {
			continue
		}
		fil := ""
		if m := filGmail.FindStringSubmatch(ligne); m != nil {
			fil = m[1]
		}
		voir(le, fil, contenu)
	}
}
