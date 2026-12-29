// Le suivi des mails (V1.9) : retrouver dans Gmail les candidatures envoyées, les réponses et les adresses invalides, pour
// que Piotr n'ait plus à le noter à la main. Choix de Piotr du 25/12/2026, qui remplace « aucun programme ne lit ma
// boîte mail ». Ce que ce code a le droit de faire tient en trois règles :
//   - lecture seule : les dossiers sont ouverts par EXAMINE (jamais SELECT), les en-têtes lus par BODY.PEEK, qui ne
//     marque pas un mail comme lu ;
//   - seulement les entreprises suivies : c'est Gmail qui cherche, par adresse, par domaine, ou dans la conversation d'un
//     mail envoyé à l'une d'elles (V1.12). L'app ne reçoit rien des autres mails. Deux exceptions : des avis de
//     non-distribution, elle lit l'adresse en échec, la date et l'objet ; et si un inconnu répond dans une de ces
//     conversations, elle lit à qui d'autre Piotr y a écrit, pour ne pas prendre un ami pour l'entreprise ;
//   - jamais le texte d'un mail : seulement expéditeur, destinataires, objet, date, et « réponse automatique ». Le texte
//     d'une réponse ne se lit que quand Piotr ouvre la fiche (V1.10, texte.go).
//
// Utilisé par : internal/web/suivi.go. Le client IMAP est celui de brouillons.go.
package brouillons

import (
	"bytes"
	"cmp"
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
	// Ambigus : les mails reçus qui peuvent venir de plusieurs entreprises. Notés nulle part, mais comptés et dits.
	Ambigus int
	// SansConversation : Gmail n'a donné aucun numéro de conversation ; seules les adresses et les domaines ont servi.
	SansConversation bool
}

const (
	delaiReleve     = 3 * time.Minute
	parRecherche    = 20      // critères par commande SEARCH : une ligne IMAP doit rester courte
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
	"proton.me": true, "protonmail.com": true, "ovh.net": true}

// logiciels (V1.12) : les logiciels et les sites de recrutement. Même une adresse entière y sert à plusieurs entreprises
// (« ne-pas-repondre@… ») : une réponse venue de là ne se reconnaît qu'à sa conversation.
// shortcut: les plus courants ; en ajouter un si une réponse apparaît sur la fiche d'une autre entreprise.
var logiciels = map[string]bool{"smartrecruiters.com": true, "teamtailor-mail.com": true, "teamtailor.com": true, "welcomekit.co": true,
	"welcometothejungle.com": true, "greenhouse.io": true, "greenhouse-mail.io": true, "lever.co": true, "workable.com": true,
	"workablemail.com": true, "recruitee.com": true, "flatchr.io": true, "taleez.com": true, "indeed.com": true,
	"indeedemail.com": true, "linkedin.com": true, "hellowork.com": true, "myworkday.com": true, "icims.com": true,
	"successfactors.com": true, "personio.de": true, "bamboohr.com": true, "ashbyhq.com": true, "digitalrecruiters.com": true,
	"jobteaser.com": true, "apec.fr": true, "francetravail.fr": true}

// domaineDans dit si le domaine d'une adresse, ou un domaine au-dessus (reply.lever.co → lever.co), est dans la liste.
func domaineDans(adresse string, liste map[string]bool) bool {
	_, d, _ := strings.Cut(strings.ToLower(adresse), "@")
	for ok := true; ok; _, d, ok = strings.Cut(d, ".") {
		if liste[d] {
			return true
		}
	}
	return false
}

// domainePropre rend le domaine d'une adresse, ou « » s'il est partagé.
func domainePropre(adresse string) string {
	if domaineDans(adresse, fournisseurs) || domaineDans(adresse, logiciels) {
		return ""
	}
	_, domaine, _ := strings.Cut(strings.ToLower(adresse), "@")
	return domaine
}

// attribuer choisit l'entreprise d'un mail reçu, d'après les adresses suivies du même domaine que l'expéditeur et celles à
// qui la conversation a été envoyée. « » s'il en reste plusieurs, ou si les deux indices se contredisent : mieux vaut ne
// rien noter que noter la mauvaise entreprise.
func attribuer(domaine, conversation []string) string {
	possibles := domaine
	if len(domaine) == 0 {
		possibles = conversation
	} else if len(conversation) > 0 {
		possibles = nil
		for _, a := range domaine {
			if slices.Contains(conversation, a) {
				possibles = append(possibles, a)
			}
		}
	}
	if len(possibles) != 1 {
		return ""
	}
	return possibles[0]
}

// objetsAbsence : le début de l'objet d'une réponse d'absence. Outlook n'écrit pas toujours l'en-tête prévu pour le dire.
var objetsAbsence = []string{"réponse automatique", "automatic reply", "auto-reply", "autoreply", "out of office",
	"absence du bureau", "absent du bureau", "message d'absence"}

// automatique dit si un mail est parti tout seul (absence, accusé de réception) : ce n'est pas une réponse. RFC 3834 pour
// Auto-Submitted ; X-Autoreply et Precedence sont l'usage d'avant, que Gmail et d'autres gardent.
func automatique(h mail.Header) bool {
	if auto := strings.ToLower(strings.TrimSpace(h.Get("Auto-Submitted"))); auto != "" && auto != "no" {
		return true
	}
	if h.Get("X-Autoreply") != "" || strings.EqualFold(strings.TrimSpace(h.Get("Precedence")), "auto_reply") {
		return true
	}
	objet := strings.ToLower(objetLisible(h))
	return slices.ContainsFunc(objetsAbsence, func(debut string) bool { return strings.HasPrefix(objet, debut) })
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

	suivies, parDomaine := map[string]string{}, map[string][]string{} // en minuscules → l'adresse telle que demandée
	for _, a := range adresses {
		suivies[strings.ToLower(a)] = a
		if d := domainePropre(a); d != "" {
			parDomaine[d] = append(parDomaine[d], a)
		}
	}
	moi := map[string]bool{strings.ToLower(c.Adresse): true}

	// 1. Les envois : à qui, et dans quelle conversation.
	type envoi struct {
		a  string
		le time.Time
	}
	destinataires := map[string][]envoi{} // conversation → tous ceux à qui j'y ai écrit, suivis ou non
	fils := map[string][]string{}         // conversation → les adresses suivies à qui j'y ai écrit
	if err := b.s.examiner(envoyes); err != nil {
		return r, err
	}
	lireEnvoi := func(le time.Time, fil string, h mail.Header) (vers []string) {
		for _, a := range adressesDe(h, "From") {
			moi[strings.ToLower(a)] = true // une autre adresse d'envoi, réglée dans Gmail
		}
		for _, entete := range []string{"To", "Cc", "Bcc"} {
			for _, a := range adressesDe(h, entete) {
				if a = strings.ToLower(a); !slices.Contains(vers, a) {
					vers = append(vers, a)
					destinataires[fil] = append(destinataires[fil], envoi{a, le})
				}
			}
		}
		return vers
	}
	var criteres []string
	for _, a := range adresses {
		criteres = append(criteres, "TO "+chaine(a))
	}
	err = b.s.chercher(criteres, depuis, "FROM TO CC BCC", func(le time.Time, fil string, h mail.Header) {
		for _, d := range lireEnvoi(le, fil, h) {
			if a, ok := suivies[d]; ok {
				r.Envoyes[a] = append(r.Envoyes[a], le)
				if fil != "" && !slices.Contains(fils[fil], a) {
					fils[fil] = append(fils[fil], a)
				}
			}
		}
	})
	if err != nil {
		return r, err
	}
	r.SansConversation = len(r.Envoyes) > 0 && len(fils) == 0

	// 2. Les mails reçus : de l'adresse écrite, de quelqu'un d'autre dans l'entreprise, ou d'ailleurs (un cabinet, un
	// logiciel de recrutement) dans la même conversation.
	type recu struct {
		Recu
		fil string
	}
	var recus []recu
	criteres = nil
	for _, a := range adresses {
		if d := domainePropre(a); d != "" {
			criteres = append(criteres, "FROM "+chaine("@"+d))
		} else if !domaineDans(a, logiciels) {
			criteres = append(criteres, "FROM "+chaine(a))
		}
	}
	for fil := range fils {
		criteres = append(criteres, "X-GM-THRID "+fil)
	}
	if err := b.s.examiner(dossierRecus(dossiers)); err != nil {
		return r, err
	}
	err = b.s.chercher(criteres, depuis, "FROM SUBJECT AUTO-SUBMITTED X-AUTOREPLY PRECEDENCE", func(le time.Time, fil string, h mail.Header) {
		de := adressesDe(h, "From")
		if len(de) == 0 || moi[strings.ToLower(de[0])] || strings.EqualFold(de[0], avisGmail) || automatique(h) {
			return // un avis de Gmail rangé dans la conversation : l'étape 3 s'en occupe
		}
		recus = append(recus, recu{Recu{Le: le, De: propre(de[0], 254), Objet: objetLisible(h)}, fil})
	})
	if err != nil {
		return r, err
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
			if a, ok := suivies[strings.ToLower(strings.TrimSpace(d))]; ok {
				r.Recus[a] = append(r.Recus[a], Recu{Le: le, Echec: true})
			}
		}
	})
	if err != nil {
		return r, err
	}

	// 4. À qui est chaque mail reçu ? Si seule la conversation le dit, il faut d'abord savoir à qui d'autre j'y ai écrit :
	// un ami à qui j'ai transféré ma candidature répond dans la même conversation.
	criteres = nil
	for _, m := range recus {
		if critere := "X-GM-THRID " + m.fil; len(fils[m.fil]) > 0 && len(parDomaine[domainePropre(m.De)]) == 0 && !slices.Contains(criteres, critere) {
			criteres = append(criteres, critere)
		}
	}
	if len(criteres) > 0 {
		if err := b.s.examiner(envoyes); err != nil {
			return r, err
		}
		err := b.s.chercher(criteres, depuis, "FROM TO CC BCC", func(le time.Time, fil string, h mail.Header) { lireEnvoi(le, fil, h) })
		if err != nil {
			return r, err
		}
	}
	slices.SortFunc(recus, func(x, y recu) int { return x.Le.Compare(y.Le) })
	premier := map[string]time.Time{} // conversation et expéditeur (son entreprise, si elle a son domaine) → son premier mail
	for _, m := range recus {
		de := strings.ToLower(m.De)
		if a, ok := suivies[de]; ok && !domaineDans(de, logiciels) {
			r.Recus[a] = append(r.Recus[a], m.Recu) // l'adresse exacte
			continue
		}
		domaine := domainePropre(de)
		if moi[de] || len(parDomaine[domaine])+len(fils[m.fil]) == 0 {
			continue // Gmail cherche large : ce mail n'est à personne
		}
		a := attribuer(parDomaine[domaine], fils[m.fil])
		if a != "" && len(parDomaine[domaine]) == 0 {
			// Un inconnu. Si j'ai écrit à quelqu'un d'autre dans cette conversation avant son premier mail, c'est cette
			// personne (un ami, une autre entreprise), ou quelqu'un qui répond pour elle.
			cle := m.fil + " " + cmp.Or(domaine, de)
			if _, ok := premier[cle]; !ok {
				premier[cle] = m.Le
			}
			autre := false
			lui := slices.ContainsFunc(destinataires[m.fil], func(e envoi) bool {
				d := domainePropre(e.a)
				if suivies[e.a] != "" || moi[e.a] || d != "" && d == domainePropre(a) || !e.le.Before(premier[cle]) {
					return false
				}
				autre = true
				return e.a == de || d != "" && d == domaine
			})
			if lui {
				continue
			}
			if autre {
				a = ""
			}
		}
		if a == "" {
			r.Ambigus++
			continue
		}
		r.Recus[a] = append(r.Recus[a], m.Recu)
	}
	for a := range r.Envoyes {
		slices.SortFunc(r.Envoyes[a], time.Time.Compare)
	}
	for a := range r.Recus {
		slices.SortFunc(r.Recus[a], func(x, y Recu) int { return x.Le.Compare(y.Le) })
	}
	return r, nil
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
	var uids []string
	for lot := range slices.Chunk(criteres, parRecherche) {
		trouves, err := s.uids(lot, depuis)
		if err != nil {
			return err
		}
		uids = append(uids, trouves...)
	}
	slices.Sort(uids) // le même mail peut répondre à deux recherches : lu et compté une seule fois
	for lot := range slices.Chunk(slices.Compact(uids), parLecture) {
		lus := 0
		if err := s.lireEntetes(strings.Join(lot, ","), entetes, func(le time.Time, fil string, h mail.Header) {
			lus++
			voir(le, fil, h)
		}); err != nil {
			return err
		}
		if lus == 0 { // un mail peut disparaître entre les deux commandes, pas tous
			return errors.New("Gmail n'a rendu aucun des mails demandés, ou dans un format inconnu")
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
	repondu := false
	for _, l := range lignes {
		if reste, ok := strings.CutPrefix(l, "* SEARCH"); ok {
			repondu = true
			for u := range strings.FieldsSeq(reste) {
				if _, err := strconv.ParseUint(u, 10, 32); err != nil {
					return nil, fmt.Errorf("réponse SEARCH inattendue : %q", tronquer(l))
				}
				uids = append(uids, u)
			}
		}
	}
	if !repondu { // « aucun mail » s'écrit « * SEARCH » (RFC 9051 § 7.3.4) : rien du tout n'est pas une réponse
		return nil, errors.New("Gmail n'a pas répondu à la recherche")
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
