// Tests du texte d'un mail (V1.10) : le bon mail, et lui seul, est lu ; et chaque façon courante d'écrire un mail donne un
// texte lisible. Mails fictifs.
package brouillons

import (
	"context"
	"encoding/base64"
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"
)

// demandeCorps : la seule façon permise de demander un corps : sans marquer le mail comme lu, et pas en entier.
var demandeCorps = regexp.MustCompile(`^FETCH ([0-9]+) \(INTERNALDATE X-GM-THRID BODY\.PEEK\[\]<0\.262144>\)$`)

func TestLireTexte(t *testing.T) {
	nouveau := func() *fauxIMAP {
		f := nouveauFaux(t)
		f.boites = map[string][]fauxMail{"INBOX": {
			{"13-Dec-2026 10:00:00 +0100", "From: lea@lumen.fr\nSubject: un autre", "Un autre mail."},
			{"14-Dec-2026 10:00:00 +0100", "From: pas-lea@lumen.fr\nSubject: une autre personne", "Quelqu'un d'autre."},
			{"14-Dec-2026 10:00:00 +0100", "From: Léa <lea@lumen.fr>\nSubject: le bon", "Bonjour Piotr."},
		}}
		return f
	}
	f := nouveau()
	le := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	texte, err := LireTexte(context.Background(), f.compte(f.motDePasse), "lea@lumen.fr", le)
	<-f.fini
	if err != nil || texte != "Bonjour Piotr." {
		t.Errorf("texte : %q, %v", texte, err)
	}
	var corps []string
	for _, l := range f.lignes {
		if args, ok := strings.CutPrefix(l, "UID "); ok && !strings.HasPrefix(args, "SEARCH ") && !demandes.MatchString(args) {
			corps = append(corps, args)
		} else if !ok && l != `LIST "" "*"` && l != `EXAMINE "INBOX"` && l != "LOGOUT" {
			t.Errorf("commande inattendue : %q", l)
		}
	}
	if len(corps) != 1 || demandeCorps.FindStringSubmatch(corps[0]) == nil || demandeCorps.FindStringSubmatch(corps[0])[1] != "3" {
		t.Errorf("corps demandés : %q, attendu celui du mail 3 seulement", corps)
	}

	// Le mail a été supprimé : on le dit, sans en montrer un autre.
	f = nouveau()
	texte, err = LireTexte(context.Background(), f.compte(f.motDePasse), "lea@lumen.fr", le.Add(time.Second))
	if !errors.Is(err, ErrMailIntrouvable) || texte != "" {
		t.Errorf("mail absent : %q, %v", texte, err)
	}
	f = nouveau()
	f.refuse = true
	if _, err = LireTexte(context.Background(), f.compte(f.motDePasse), "lea@lumen.fr", le); err == nil || strings.Contains(err.Error(), "lumen") {
		t.Errorf("refus : %v", err)
	}
}

func TestTexteDuMail(t *testing.T) {
	alternative := "Content-Type: multipart/mixed; boundary=A\n\n--A\nContent-Type: multipart/alternative; boundary=B\n\n" +
		"--B\nContent-Type: text/plain; charset=utf-8\nContent-Transfer-Encoding: quoted-printable\n\nEntretien =C3=A0 14 h=\n 30.\n" +
		"--B\nContent-Type: text/html\n\n<p>version riche</p>\n--B--\n--A\nContent-Type: application/pdf\n\n%PDF\n--A--\n"
	for nom, cas := range map[string][2]string{
		"simple, sans type":      {"Subject: x\n\nBonjour.\n\n\n\n\nMerci.  \n", "Bonjour.\n\nMerci."},
		"plusieurs versions":     {alternative, "Entretien à 14 h 30."},
		"coupé":                  {alternative[:strings.Index(alternative, " 30.")], "Entretien à 14 h"},
		"base64":                 {"Content-Type: text/plain; charset=UTF-8\nContent-Transfer-Encoding: BASE64\n\n" + base64.StdEncoding.EncodeToString([]byte("Déjà pourvu")) + "\n", "Déjà pourvu"},
		"windows-1252":           {"Content-Type: text/plain; charset=Windows-1252\n\nl\x92\xe9quipe", "l’équipe"},
		"HTML seulement":         {"Content-Type: text/html; charset=utf-8\n\n<html><head><title>T</title><style>p{color:red}</style></head><body><!-- c --><p>Bonjour&nbsp;Piotr,</p>\n<div>À <b>bientôt</b><br>L&eacute;a</div></body></html>", "Bonjour Piotr,\nÀ bientôt\nLéa"},
		"texte simple vide":      {"Content-Type: multipart/alternative; boundary=B\n\n--B\nContent-Type: text/plain\n\n \n--B\nContent-Type: text/html\n\n<p>Seule la page</p>\n--B--\n", "Seule la page"},
		"pièce jointe en texte":  {"Content-Type: multipart/mixed; boundary=B\n\n--B\nContent-Type: text/plain\nContent-Disposition: attachment; filename=a.txt\n\npiece\n--B\nContent-Type: text/plain\n\nle mail\n--B--\n", "le mail"},
		"caractères de contrôle": {"Subject: x\n\na\x1b[31mb\x00c", "a[31mbc"},
		"trop long":              {"Subject: x\n\n" + strings.Repeat("é", texteMax+5), strings.Repeat("é", texteMax) + "…"},
	} {
		if got, err := texteDuMail([]byte(strings.ReplaceAll(cas[0], "\n", "\r\n"))); err != nil || got != cas[1] {
			t.Errorf("%s : %q (%v)", nom, tronquer(got), err)
		}
	}
	// Un mail piégé : des milliers de blocs jamais fermés, dans tout ce que l'app accepte de lire. Le temps doit rester
	// proportionnel à la taille : relire la suite du mail à chaque bloc prendrait plus de 90 secondes.
	for _, bloc := range []string{"<!--<head></head>", "<style <!-- -->", "<br ", "<", "<p>\n \n"} {
		debut := time.Now()
		texteDuMail([]byte("Content-Type: text/html\r\n\r\n" + strings.Repeat(bloc, debutDuMail/len(bloc))))
		if d := time.Since(debut); d > 10*time.Second {
			t.Errorf("mail piégé (%q) : %v", bloc, d)
		}
	}
	for _, brut := range []string{"", "pas un mail", "Content-Type: application/pdf\r\n\r\n%PDF", "Subject: x\r\n\r\n  "} {
		if got, err := texteDuMail([]byte(brut)); !errors.Is(err, ErrSansTexte) {
			t.Errorf("%q : %q, %v", brut, got, err)
		}
	}
}
