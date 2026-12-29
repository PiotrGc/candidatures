// Tests des brouillons : le mail composé (objet encodé, texte, CV joint), puis son dépôt dans un faux
// serveur IMAP (TLS) : le bon dossier (trouvé par \Drafts, nom en français), le drapeau \Draft, un
// mauvais mot de passe refusé sans être recopié. Toutes les adresses sont fictives.
package brouillons

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

var cv = []byte("%PDF-1.7\n% CV fictif\n" + strings.Repeat("x", 300) + "\n%%EOF\n")

func TestMessage(t *testing.T) {
	objet := Personnaliser("Candidature en alternance – {entreprise}", "Atelier Nord")
	corps := Personnaliser("Bonjour,\n\nJe serais ravi de la faire chez {entreprise}.\n\nPiotr", "Atelier Nord")
	brut, err := Message("candidatures.test@gmail.com", "recrutement@ateliernord.fr", objet, corps, "CV Piotr.pdf", cv,
		time.Date(2026, 12, 10, 11, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	m, err := mail.ReadMessage(bytes.NewReader(brut))
	if err != nil {
		t.Fatal(err)
	}
	sujet, _ := new(mime.WordDecoder).DecodeHeader(m.Header.Get("Subject"))
	if sujet != "Candidature en alternance – Atelier Nord" || m.Header.Get("To") != "recrutement@ateliernord.fr" ||
		m.Header.Get("From") != "candidatures.test@gmail.com" || m.Header.Get("Message-Id") == "" {
		t.Errorf("en-têtes : %v (objet %q)", m.Header, sujet)
	}
	_, params, _ := mime.ParseMediaType(m.Header.Get("Content-Type"))
	parties := multipart.NewReader(m.Body, params["boundary"])
	texte, _ := parties.NextPart() // le multipart de Go décode lui-même le quoted-printable
	t1, _ := io.ReadAll(texte)
	if !strings.Contains(string(t1), "ravi de la faire chez Atelier Nord") || !strings.Contains(string(t1), "\r\n") {
		t.Errorf("texte : %q", t1)
	}
	piece, _ := parties.NextPart()
	b64, _ := io.ReadAll(piece)
	contenu, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(string(b64), "\r\n", ""))
	if err != nil || !bytes.Equal(contenu, cv) || piece.FileName() != "CV Piotr.pdf" {
		t.Errorf("CV joint : %v, %q", err, piece.FileName())
	}
	// Un retour à la ligne dans l'objet ou une adresse injecterait un en-tête : refusé.
	for _, cas := range [][3]string{{"a@b.fr", "c@d.fr", "objet\r\nBcc: e@f.fr"}, {"a@b.fr\r\nBcc: e@f.fr", "c@d.fr", "o"}, {"pas une adresse", "c@d.fr", "o"}} {
		if _, err := Message(cas[0], cas[1], cas[2], "corps", "cv.pdf", cv, time.Now()); err == nil {
			t.Errorf("accepté : %q", cas)
		}
	}
}

func TestDossierBrouillons(t *testing.T) {
	for lignes, attendu := range map[string]string{
		`* LIST (\HasNoChildren) "/" "INBOX"|* LIST (\HasNoChildren \Drafts) "/" "[Gmail]/Brouillons"`: "[Gmail]/Brouillons",
		`* LIST (\Drafts \HasNoChildren) "/" "[Gmail]/Drafts"`:                                         "[Gmail]/Drafts",
		`* LIST (\Drafts) NIL Brouillons`:                                                              "Brouillons",
		`* LIST (\Drafts) "." "Dossier \"spécial\""`:                                                   `Dossier "spécial"`,
		`* LIST (\HasNoChildren) "/" "Drafts"`:                                                         "", // le nom ne suffit pas
	} {
		if got := dossierMarque(strings.Split(lignes, "|"), `\drafts`); got != attendu {
			t.Errorf("dossierMarque(%q) = %q, attendu %q", lignes, got, attendu)
		}
	}
}

func TestChaine(t *testing.T) {
	if got := chaine("a\"b\\c\r\nA002 DELETE INBOX"); got != `"a\"b\\cA002 DELETE INBOX"` {
		t.Errorf("chaine = %s", got)
	}
}

// fauxIMAP : un serveur IMAP en TLS, juste assez pour Deposer. Il note les commandes (sans le mot de passe)
// et les messages déposés.
type fauxIMAP struct {
	adresse        string
	conf           *tls.Config
	motDePasse     string
	sansBrouillons bool
	commandes      []string
	depots         []depot
	fini           chan struct{}
	// Pour le suivi des mails (suivi_test.go) : le contenu des dossiers, les commandes entières (sauf LOGIN), et un
	// refus qui cite la commande.
	boites map[string][]fauxMail
	lignes []string
	refuse bool
	// Un serveur inattendu : pas de numéro de conversation, ou aucune ligne de réponse à cette commande.
	sansFil bool
	muet    string
}

type depot struct{ dossier, drapeaux, message string }

func nouveauFaux(t *testing.T) *fauxIMAP {
	t.Helper()
	srv := httptest.NewTLSServer(http.NotFoundHandler()) // seulement pour son certificat de test
	t.Cleanup(srv.Close)
	l, err := tls.Listen("tcp", "127.0.0.1:0", srv.TLS)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	f := &fauxIMAP{adresse: l.Addr().String(), conf: srv.Client().Transport.(*http.Transport).TLSClientConfig,
		motDePasse: "1234567890123456", fini: make(chan struct{})}
	go func() {
		defer close(f.fini)
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		f.servir(c)
	}()
	return f
}

func (f *fauxIMAP) servir(c net.Conn) {
	ouvert := "" // le dossier ouvert par EXAMINE
	r := bufio.NewReader(c)
	fmt.Fprint(c, "* OK faux IMAP prêt\r\n")
	for {
		ligne, err := r.ReadString('\n')
		if err != nil {
			return
		}
		ligne = strings.TrimRight(ligne, "\r\n")
		tag, cmd, _ := strings.Cut(ligne, " ")
		nom, args, _ := strings.Cut(cmd, " ")
		f.commandes = append(f.commandes, nom) // jamais les arguments : ceux de LOGIN contiennent le mot de passe
		if nom != "LOGIN" {
			f.lignes = append(f.lignes, cmd)
		}
		switch nom {
		case "LOGIN":
			if args != `"piotr.test@gmail.com" "`+f.motDePasse+`"` {
				fmt.Fprintf(c, "%s NO [AUTHENTICATIONFAILED] Invalid credentials (%s)\r\n", tag, args)
				continue
			}
		case "LIST":
			fmt.Fprint(c, "* LIST (\\HasNoChildren) \"/\" \"INBOX\"\r\n")
			if !f.sansBrouillons {
				fmt.Fprint(c, "* LIST (\\HasNoChildren \\Drafts) \"/\" \"[Gmail]/Brouillons\"\r\n")
			}
			fmt.Fprint(c, "* LIST (\\HasNoChildren \\Sent) \"/\" \"[Gmail]/Messages envoy&AOk-s\"\r\n")
		case "EXAMINE":
			ouvert = strings.Trim(args, `"`)
		case "UID":
			if f.refuse {
				fmt.Fprintf(c, "%s BAD commande illisible : %s\r\n", tag, args)
				continue
			}
			if f.muet != "" && strings.HasPrefix(args, f.muet) {
				break
			}
			var sortie io.Writer = c
			if f.sansFil {
				sortie = sansFil{c}
			}
			f.lireBoite(sortie, f.boites[ouvert], args)
		case "APPEND":
			// APPEND "dossier" (\Draft) {taille}
			ouvre := strings.LastIndex(args, "{")
			taille, _ := strconv.Atoi(strings.TrimSuffix(args[ouvre+1:], "}"))
			dossier, drapeaux, _ := strings.Cut(strings.TrimSpace(args[:ouvre]), " ")
			fmt.Fprint(c, "* 12 EXISTS\r\n") // une ligne « * » avant le « + », permise par le protocole
			fmt.Fprint(c, "+ prêt pour le littéral\r\n")
			msg := make([]byte, taille)
			io.ReadFull(r, msg)
			r.ReadString('\n')
			f.depots = append(f.depots, depot{strings.Trim(dossier, `"`), drapeaux, string(msg)})
		case "LOGOUT":
			fmt.Fprintf(c, "* BYE\r\n%s OK au revoir\r\n", tag)
			return
		}
		fmt.Fprintf(c, "%s OK fait\r\n", tag)
	}
}

func (f *fauxIMAP) compte(motDePasse string) Compte {
	return Compte{Serveur: f.adresse, Adresse: "piotr.test@gmail.com", MotDePasse: motDePasse, Confiance: f.conf}
}

func TestDeposer(t *testing.T) {
	f := nouveauFaux(t)
	msg, _ := Message("piotr.test@gmail.com", "recrutement@ateliernord.fr", "Objet", "Corps", "cv.pdf", cv, time.Now())
	if err := Deposer(context.Background(), f.compte(f.motDePasse), msg); err != nil {
		t.Fatal(err)
	}
	<-f.fini
	if len(f.depots) != 1 || f.depots[0].dossier != "[Gmail]/Brouillons" || f.depots[0].drapeaux != `(\Draft)` ||
		f.depots[0].message != string(msg) {
		t.Fatalf("dépôts : %+v", f.depots)
	}
	if strings.Join(f.commandes, ",") != "LOGIN,LIST,APPEND,LOGOUT" {
		t.Errorf("commandes : %v", f.commandes)
	}
}

// Le faux serveur recopie les arguments de LOGIN dans son refus, comme pourrait le faire un vrai : l'erreur
// rendue par Deposer ne doit pas les reprendre.
func TestDeposerMauvaisMotDePasse(t *testing.T) {
	f := nouveauFaux(t)
	err := Deposer(context.Background(), f.compte("faux-mot-de-passe-9876"), []byte("x"))
	if err == nil || strings.Contains(err.Error(), "9876") || !strings.Contains(err.Error(), "mot de passe d'application") {
		t.Errorf("mauvais mot de passe : %v", err)
	}
	f.fini = nil
	if len(f.depots) != 0 {
		t.Errorf("déposé quand même : %+v", f.depots)
	}
}

// Une coupure pendant l'identification n'est pas un mauvais mot de passe : le message le dit autrement.
func TestDeposerCoupure(t *testing.T) {
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	defer srv.Close()
	l, _ := tls.Listen("tcp", "127.0.0.1:0", srv.TLS)
	defer l.Close()
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		fmt.Fprint(c, "* OK prêt\r\n")
		bufio.NewReader(c).ReadString('\n') // le LOGIN, puis la connexion coupée
		c.Close()
	}()
	err := Deposer(context.Background(), Compte{Serveur: l.Addr().String(), Adresse: "a@b.fr", MotDePasse: "secret-1234",
		Confiance: srv.Client().Transport.(*http.Transport).TLSClientConfig}, []byte("x"))
	if err == nil || !strings.Contains(err.Error(), "interrompue") || strings.Contains(err.Error(), "secret-1234") {
		t.Errorf("coupure : %v", err)
	}
}

func TestDeposerSansDossierBrouillons(t *testing.T) {
	f := nouveauFaux(t)
	f.sansBrouillons = true
	if err := Deposer(context.Background(), f.compte(f.motDePasse), []byte("x")); err != ErrPasDeBrouillons {
		t.Errorf("sans \\Drafts : %v", err)
	}
}

// L'app n'envoie jamais de mail (décision de Piotr, V1.1) : aucun code de l'app n'importe net/smtp ni ne
// parle à un port SMTP. Ce test lit les sources : un envoi ajouté un jour par erreur le ferait échouer.
func TestAucunEnvoiDeMail(t *testing.T) {
	err := filepath.WalkDir("../..", func(chemin string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(chemin, ".go") || strings.HasSuffix(chemin, "_test.go") {
			return err
		}
		source, err := os.ReadFile(chemin)
		if err != nil {
			return err
		}
		for _, interdit := range []string{`"net/smtp"`, "smtp.gmail.com", ":587", ":465"} {
			if strings.Contains(string(source), interdit) {
				t.Errorf("%s contient %s : l'app ne doit envoyer aucun mail", chemin, interdit)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// V1.3 : plusieurs brouillons sur une seule connexion, avec une seule identification.
func TestBoitePlusieursBrouillons(t *testing.T) {
	f := nouveauFaux(t)
	b, err := OuvrirBoite(context.Background(), f.compte(f.motDePasse))
	if err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		if err := b.Ranger([]byte(fmt.Sprintf("Subject: brouillon %d\r\n\r\nx", i))); err != nil {
			t.Fatal(err)
		}
	}
	b.Fermer()
	<-f.fini
	if len(f.depots) != 3 || !strings.Contains(f.depots[2].message, "brouillon 2") {
		t.Fatalf("dépôts : %+v", f.depots)
	}
	if strings.Join(f.commandes, ",") != "LOGIN,LIST,APPEND,APPEND,APPEND,LOGOUT" {
		t.Errorf("commandes : %v", f.commandes)
	}
}
