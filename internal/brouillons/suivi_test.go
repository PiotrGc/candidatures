// Tests du suivi des mails (V1.9), contre le faux serveur IMAP de brouillons_test.go : ce qui est trouvé, et surtout ce
// que l'app ne demande jamais (écrire, lire un texte, chercher quelqu'un d'autre). Adresses et mails fictifs.
package brouillons

import (
	"context"
	"fmt"
	"hash/crc32"
	"io"
	"net/mail"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// fauxMail : la date d'arrivée (au format IMAP), les en-têtes, et le corps (texte_test.go). Le suivi, lui, ne doit jamais
// demander le corps : verifierLectureSeule.
type fauxMail struct{ le, entetes, corps string }

var (
	critere    = regexp.MustCompile(`(TO|FROM) "([^"]*)"`)
	critereFil = regexp.MustCompile(`X-GM-THRID ([0-9]+)`)
	demandes   = regexp.MustCompile(`^FETCH ([0-9,]+) \(INTERNALDATE X-GM-THRID BODY\.PEEK\[HEADER\.FIELDS \(([A-Z -]+)\)\]\)$`)
)

// fil : le numéro de conversation d'un faux mail, sa ligne « X-Fil: », sinon un numéro à lui.
func (m fauxMail) fil() string {
	if _, reste, ok := strings.Cut(m.entetes, "X-Fil: "); ok {
		numero, _, _ := strings.Cut(reste, "\n")
		return numero
	}
	return fmt.Sprint(crc32.ChecksumIEEE([]byte(m.le + m.entetes)))
}

// passe dit si un faux mail répond à au moins un des critères.
func (m fauxMail) passe(args string) bool {
	for _, cr := range critere.FindAllStringSubmatch(args, -1) {
		for _, l := range strings.Split(m.entetes, "\n") {
			if nom, valeur, _ := strings.Cut(l, ":"); strings.EqualFold(nom, cr[1]) && strings.Contains(strings.ToLower(valeur), cr[2]) {
				return true
			}
		}
	}
	return slices.ContainsFunc(critereFil.FindAllStringSubmatch(args, -1), func(cr []string) bool { return cr[1] == m.fil() })
}

// lireBoite répond à UID SEARCH et UID FETCH comme Gmail : un mail par réponse, ses en-têtes dans un littéral.
func (f *fauxIMAP) lireBoite(c io.Writer, mails []fauxMail, args string) {
	if m := demandes.FindStringSubmatch(args); m != nil {
		for i, uid := range strings.Split(m[1], ",") {
			n, _ := strconv.Atoi(uid)
			var garde strings.Builder // seulement les en-têtes demandés
			for _, l := range strings.Split(mails[n-1].entetes, "\n") {
				if nom, _, _ := strings.Cut(l, ":"); slices.Contains(strings.Fields(m[2]), strings.ToUpper(nom)) {
					garde.WriteString(l + "\r\n")
				}
			}
			garde.WriteString("\r\n")
			fmt.Fprint(c, "* 99 EXISTS\r\n") // un nouveau mail arrive au milieu : permis par le protocole
			if i%2 == 0 {
				fmt.Fprintf(c, "* %d FETCH (X-GM-THRID %s UID %d INTERNALDATE %q BODY[HEADER.FIELDS (X)] {%d}\r\n%s)\r\n", n, mails[n-1].fil(), n, mails[n-1].le, garde.Len(), garde.String())
			} else { // la date après le littéral : permis aussi
				fmt.Fprintf(c, "* %d FETCH (UID %d BODY[HEADER.FIELDS (X)] {%d}\r\n%s INTERNALDATE %q X-GM-THRID %s)\r\n", n, n, garde.Len(), garde.String(), mails[n-1].le, mails[n-1].fil())
			}
		}
		return
	}
	if m := demandeCorps.FindStringSubmatch(args); m != nil {
		n, _ := strconv.Atoi(m[1])
		brut := strings.ReplaceAll(mails[n-1].entetes+"\n\n"+mails[n-1].corps, "\n", "\r\n")
		fmt.Fprintf(c, "* %d FETCH (UID %d INTERNALDATE %q BODY[]<0> {%d}\r\n%s)\r\n", n, n, mails[n-1].le, len(brut), brut)
		return
	}
	trouves := ""
	for i, m := range mails {
		if m.passe(args) {
			trouves += fmt.Sprintf(" %d", i+1)
		}
	}
	fmt.Fprintf(c, "* SEARCH%s\r\n", trouves)
}

const dossierEnvoyes = "[Gmail]/Messages envoy&AOk-s"

func releverFaux(t *testing.T, f *fauxIMAP, adresses ...string) (Releve, error) {
	t.Helper()
	r, err := Relever(context.Background(), f.compte(f.motDePasse), adresses, time.Date(2026, 9, 5, 12, 0, 0, 0, time.UTC))
	<-f.fini
	return r, err
}

func TestRelever(t *testing.T) {
	f := nouveauFaux(t)
	f.boites = map[string][]fauxMail{
		dossierEnvoyes: {
			{"12-Dec-2026 09:00:00 +0100", "From: piotr.test@gmail.com\nTo: Atelier <Recrutement@atelier-nord.fr>", ""},
			{" 1-Dec-2026 23:30:00 +0000", "From: piotr.test@gmail.com\nTo: recrutement@atelier-nord.fr", ""},
			{"02-Dec-2026 10:00:00 +0100", "From: piotr.test@gmail.com\nTo: ami@exemple.fr", ""},
			// Gmail cherche large : une adresse qui CONTIENT celle d'une entreprise suivie n'est pas elle.
			{"03-Dec-2026 10:00:00 +0100", "From: piotr.test@gmail.com\nTo: pas-rh@lumen.fr", ""},
		},
		"INBOX": {
			{"14-Dec-2026 10:00:00 +0100", "From: =?windows-1252?Q?Andr=E9?= <andre@atelier-nord.fr>\nSubject: =?windows-1252?Q?R=E9ponse_=E0_l=92annonce?=", ""},
			{"13-Dec-2026 10:00:00 +0100", "From: recrutement@atelier-nord.fr\nSubject: Bien recu\nAuto-Submitted: auto-replied", ""},
			{"15-Dec-2026 10:00:00 +0100", "From: Un Inconnu <inconnu@gmail.com>\nSubject: rien a voir", ""},
			{"16-Dec-2026 10:00:00 +0100", "From: Studio <studio.fictif@gmail.com>\nSubject: Bonjour", ""},
			{"17-Dec-2026 10:00:00 +0100", "From: Mail Delivery Subsystem <mailer-daemon@googlemail.com>\nSubject: Delivery Status Notification (Failure)\nAuto-Submitted: auto-replied\nX-Failed-Recipients: rh@lumen.fr", ""},
			{"16-Dec-2026 09:00:00 +0100", "From: Mail Delivery Subsystem <mailer-daemon@googlemail.com>\nSubject: Delivery Status Notification (Delay)\nX-Failed-Recipients: rh@lumen.fr", ""},
			{"17-Dec-2026 11:00:00 +0100", "From: Mail Delivery Subsystem <mailer-daemon@googlemail.com>\nSubject: Delivery Status Notification (Failure)\nX-Failed-Recipients: ami@exemple.fr", ""},
			// De faux avis : la recherche de Gmail, large, peut les rendre ; l'app les ignore.
			{"18-Dec-2026 11:00:00 +0100", "From: mailer-daemon@googlemail.com.pirate.fr\nSubject: Failure\nX-Failed-Recipients: rh@lumen.fr", ""},
			{"18-Dec-2026 12:00:00 +0100", "From: \"mailer-daemon@googlemail.com\" <x@pirate.fr>\nSubject: Failure\nX-Failed-Recipients: rh@lumen.fr", ""},
		},
	}
	suivies := []string{"recrutement@atelier-nord.fr", "rh@lumen.fr", "studio.fictif@gmail.com"}
	r, err := releverFaux(t, f, suivies...)
	if err != nil {
		t.Fatal(err)
	}
	// Les envois, du plus ancien au plus récent.
	var jours []string
	for _, le := range r.Envoyes[suivies[0]] {
		jours = append(jours, le.UTC().Format("02/01 15:04"))
	}
	if fmt.Sprint(jours) != "[01/12 23:30 12/12 08:00]" || len(r.Envoyes) != 1 {
		t.Errorf("envois : %v (%v)", jours, r.Envoyes)
	}
	// Une réponse de quelqu'un d'autre dans l'entreprise compte ; l'accusé automatique, non.
	if k := r.Recus[suivies[0]]; len(k) != 1 || k[0].De != "andre@atelier-nord.fr" || k[0].Objet != "Réponse à l’annonce" || k[0].Echec {
		t.Errorf("réponse : %+v", k)
	}
	// Le retard ne compte pas, l'échec oui.
	if k := r.Recus[suivies[1]]; len(k) != 1 || !k[0].Echec || k[0].Le.Day() != 17 {
		t.Errorf("adresse invalide : %+v", k)
	}
	// Une entreprise en @gmail.com : son adresse seulement, pas tout Gmail.
	if k := r.Recus[suivies[2]]; len(k) != 1 || k[0].De != "studio.fictif@gmail.com" {
		t.Errorf("entreprise en @gmail.com : %+v", k)
	}
	if len(r.Recus) != 3 {
		t.Errorf("reçus : %+v", r.Recus)
	}
	verifierLectureSeule(t, f, "recrutement@atelier-nord.fr", "@atelier-nord.fr", "rh@lumen.fr", "@lumen.fr", "studio.fictif@gmail.com", avisGmail)
}

// verifierLectureSeule : rien que des commandes de lecture, et aucune recherche hors des termes permis, ou hors de la
// conversation d'un mail envoyé à l'un d'eux.
func verifierLectureSeule(t *testing.T, f *fauxIMAP, permis ...string) {
	t.Helper()
	for _, l := range f.lignes {
		switch {
		case l == `LIST "" "*"`, l == "LOGOUT", strings.HasPrefix(l, "EXAMINE "), demandes.MatchString(strings.TrimPrefix(l, "UID ")):
		case strings.HasPrefix(l, "UID SEARCH SINCE 5-Sep-2026 "):
			for _, cr := range critere.FindAllStringSubmatch(l, -1) {
				if !slices.Contains(permis, cr[2]) {
					t.Errorf("recherche d'une adresse non suivie : %q", cr[2])
				}
			}
			for _, cr := range critereFil.FindAllStringSubmatch(l, -1) {
				if !slices.ContainsFunc(f.boites[dossierEnvoyes], func(m fauxMail) bool {
					return m.fil() == cr[1] && slices.ContainsFunc(permis, func(p string) bool {
						return strings.Contains(strings.ToLower(m.entetes), " "+p) || strings.Contains(strings.ToLower(m.entetes), "<"+p)
					})
				}) {
					t.Errorf("recherche dans une conversation non suivie : %s", cr[1])
				}
			}
			if reste := strings.TrimSpace(strings.ReplaceAll(critereFil.ReplaceAllString(critere.ReplaceAllString(l, ""), ""), "OR ", "")); reste != "UID SEARCH SINCE 5-Sep-2026" {
				t.Errorf("critère inattendu : %q", l)
			}
		default:
			t.Errorf("commande interdite au suivi : %q", l)
		}
	}
}

// Plus d'adresses et de mails que dans un seul lot : rien n'est perdu entre deux commandes.
func TestReleverParLots(t *testing.T) {
	f := nouveauFaux(t)
	var adresses []string
	var envoyes []fauxMail
	for i := range 2*parRecherche + 1 {
		adresses = append(adresses, fmt.Sprintf("rh@entreprise-%02d.fr", i))
	}
	for i := range parLecture + 1 {
		envoyes = append(envoyes, fauxMail{"01-Dec-2026 10:00:00 +0100", "To: " + adresses[i%3], ""})
	}
	envoyes = append(envoyes, fauxMail{"02-Dec-2026 10:00:00 +0100", "To: " + adresses[len(adresses)-1], ""})
	f.boites = map[string][]fauxMail{dossierEnvoyes: envoyes}
	r, err := releverFaux(t, f, adresses...)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(r.Envoyes[adresses[0]]) + len(r.Envoyes[adresses[1]]) + len(r.Envoyes[adresses[2]]); n != parLecture+1 {
		t.Errorf("%d envois lus, attendu %d", n, parLecture+1)
	}
	if len(r.Envoyes[adresses[len(adresses)-1]]) != 1 {
		t.Error("la dernière adresse, seule dans son lot, n'est pas trouvée")
	}
}

// Le refus d'un serveur peut citer la commande, donc une adresse : l'erreur, qui va au journal, ne la reprend pas.
func TestReleverRefusSansAdresse(t *testing.T) {
	f := nouveauFaux(t)
	f.refuse = true
	_, err := releverFaux(t, f, "rh@lumen.fr")
	if err == nil || strings.Contains(err.Error(), "lumen") {
		t.Errorf("erreur : %v", err)
	}
}

// Un objet vient d'un inconnu : décodé, sur une ligne, borné.
func TestObjetLisible(t *testing.T) {
	for objet, attendu := range map[string]string{
		"=?utf-8?q?Entretien_=E2=80=93_mardi?=": "Entretien – mardi",
		"=?utf-8?q?a=0D=0Ab=00c?=":              "abc",
		strings.Repeat("é", 300):                strings.Repeat("é", 200),
	} {
		if got := objetLisible(mail.Header{"Subject": {objet}}); got != attendu {
			t.Errorf("objetLisible(%q) = %q", objet, got)
		}
	}
}

// V1.12 : une réponse venue d'un autre domaine est reconnue par sa conversation, et rien d'autre n'est lu ni compté.
func TestReleverConversation(t *testing.T) {
	f := nouveauFaux(t)
	f.boites = map[string][]fauxMail{
		dossierEnvoyes: {
			{"01-Dec-2026 10:00:00 +0100", "From: piotr.test@gmail.com\nTo: rh@lumen.fr\nX-Fil: 77", ""},
			{"02-Dec-2026 10:00:00 +0100", "From: piotr.test@gmail.com\nTo: ami@exemple.fr\nX-Fil: 79", ""},
			{"03-Dec-2026 10:00:00 +0100", "From: piotr.test@gmail.com\nTo: lumen@smartrecruiters.com\nX-Fil: 80", ""},
		},
		"INBOX": {
			{"04-Dec-2026 10:00:00 +0100", "From: Cabinet <julie@cabinet-orme.fr>\nSubject: Votre candidature\nX-Fil: 77", ""},
			{"05-Dec-2026 10:00:00 +0100", "From: Cabinet <julie@cabinet-orme.fr>\nSubject: Une autre offre\nX-Fil: 78", ""},
			{"05-Dec-2026 11:00:00 +0100", "From: ami@exemple.fr\nSubject: Re: samedi\nX-Fil: 79", ""},
			{"05-Dec-2026 12:00:00 +0100", "From: piotr.test@gmail.com\nSubject: Re: Votre candidature\nX-Fil: 77", ""},
			{"05-Dec-2026 13:00:00 +0100", "From: mailer-daemon@googlemail.com\nSubject: Delivery Status Notification (Delay)\nX-Fil: 77", ""},
			{"05-Dec-2026 14:00:00 +0100", "From: cabinet@absent.fr\nSubject: Absent\nAuto-Submitted: auto-replied\nX-Fil: 77", ""},
			// Le même logiciel de recrutement, pour une autre entreprise.
			{"06-Dec-2026 10:00:00 +0100", "From: kestrel@smartrecruiters.com\nSubject: Merci\nX-Fil: 81", ""},
			{"07-Dec-2026 10:00:00 +0100", "From: notif@smartrecruiters.com\nSubject: Lumen vous répond\nX-Fil: 80", ""},
		},
	}
	r, err := releverFaux(t, f, "rh@lumen.fr", "lumen@smartrecruiters.com")
	if err != nil {
		t.Fatal(err)
	}
	if k := r.Recus["rh@lumen.fr"]; len(k) != 1 || k[0].De != "julie@cabinet-orme.fr" || k[0].Objet != "Votre candidature" {
		t.Errorf("réponse du cabinet : %+v", k)
	}
	if k := r.Recus["lumen@smartrecruiters.com"]; len(k) != 1 || k[0].De != "notif@smartrecruiters.com" {
		t.Errorf("réponse par un logiciel partagé : %+v", k)
	}
	verifierLectureSeule(t, f, "rh@lumen.fr", "@lumen.fr", "lumen@smartrecruiters.com", avisGmail)
}
