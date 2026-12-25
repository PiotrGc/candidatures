// Test du programme entier : il démarre, répond, et s'arrête proprement sur SIGTERM (le signal de
// `docker stop`), avec le code de sortie 0. Le test se relance lui-même comme un vrai processus (le motif
// « processus d'aide » de la bibliothèque standard) : c'est la seule façon d'envoyer un vrai signal.
package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/PiotrGc/candidatures/internal/base"
	"github.com/PiotrGc/candidatures/internal/candidature"
)

// TestProcessusAide n'est pas un vrai test : quand la variable CANDIDATURES_AIDE est posée, il devient le
// programme (main), lancé par TestArretPropreSurSIGTERM.
func TestProcessusAide(t *testing.T) {
	if os.Getenv("CANDIDATURES_AIDE") != "1" {
		t.Skip("lancé seulement par TestArretPropreSurSIGTERM")
	}
	os.Args = append([]string{"candidatures"}, strings.Fields(os.Getenv("CANDIDATURES_ARGS"))...)
	main()
	os.Exit(0)
}

func TestArretPropreSurSIGTERM(t *testing.T) {
	dossier := t.TempDir()
	secret := filepath.Join(dossier, "mdp")
	if err := os.WriteFile(secret, []byte(rand.Text()+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// V1.2 : deux candidatures fictives, dont une envoyée il y a 15 jours, donc à relancer.
	b, err := base.Ouvrir(filepath.Join(dossier, "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	for i, nom := range []string{"Atelier Nord", "Kestrel"} {
		id, err := b.Creer(candidature.Candidature{Entreprise: nom, Poste: "Développeur", Type: candidature.Alternance, Statut: candidature.AEnvoyer})
		if err == nil && i == 0 {
			_, err = b.ChangerStatut(id, candidature.Envoyee, candidature.JourDe(time.Now().AddDate(0, 0, -15)))
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	b.Fermer()
	ctx, annuler := context.WithTimeout(context.Background(), 30*time.Second)
	defer annuler()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestProcessusAide$") // nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command -- test : relance son propre binaire os.Args[0], arguments fixes
	cmd.Env = append(os.Environ(), "CANDIDATURES_AIDE=1",
		"CANDIDATURES_ARGS=-db "+filepath.Join(dossier, "c.db")+" -mot-de-passe "+secret+" -adresse 127.0.0.1:0 -adresse-metriques 127.0.0.1:0")
	sortie, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	lignes := bufio.NewScanner(sortie)

	// 1. Il démarre : la première ligne dit « prêt sur http://127.0.0.1:<port> ».
	if !lignes.Scan() || !strings.HasPrefix(lignes.Text(), "prêt sur http://") {
		t.Fatalf("démarrage : %q", lignes.Text())
	}
	adresse := strings.Fields(lignes.Text())[2]
	// La seconde ligne : les métriques (V0.5), sur leur propre port.
	if !lignes.Scan() || !strings.HasPrefix(lignes.Text(), "métriques sur http://") {
		t.Fatalf("métriques : %q", lignes.Text())
	}
	pageMetriques := strings.Fields(lignes.Text())[2]
	// 2. Il répond : sans session, la liste renvoie vers la connexion.
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Get(adresse + "/candidatures")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusSeeOther {
		t.Errorf("GET /candidatures : %d, attendu 303", res.StatusCode)
	}
	// La requête est comptée sur la page /metrics (le site est bien entouré de Mesurer).
	res, err = client.Get(pageMetriques)
	if err != nil {
		t.Fatal(err)
	}
	page, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if !strings.Contains(string(page), `candidatures_http_requests_total{route="GET /candidatures",code="303"} 1`) ||
		!strings.Contains(string(page), "candidatures_candidatures 2\n") || !strings.Contains(string(page), "candidatures_a_relancer 1\n") {
		t.Errorf("page des métriques :\n%s", page)
	}
	// 3. SIGTERM : il écrit « arrêt propre » et sort avec le code 0, bien avant les 10 s de `docker stop`.
	debut := time.Now()
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if !lignes.Scan() || lignes.Text() != "arrêt propre" {
		t.Errorf("après SIGTERM : %q, attendu « arrêt propre »", lignes.Text())
	}
	if err := cmd.Wait(); err != nil {
		t.Errorf("code de sortie : %v, attendu 0", err)
	}
	if d := time.Since(debut); d > 5*time.Second {
		t.Errorf("arrêt en %v, attendu moins de 5 s", d)
	}
}

func TestOptionsObligatoires(t *testing.T) {
	ctx := context.Background()
	var sortie strings.Builder
	if err := lancer(ctx, func() {}, nil, &sortie); err == nil || !strings.Contains(err.Error(), "-mot-de-passe") {
		t.Errorf("sans -mot-de-passe : %v", err)
	}
	if err := lancer(ctx, func() {}, []string{"-mot-de-passe", filepath.Join(t.TempDir(), "absent")}, &sortie); err == nil {
		t.Error("fichier de mot de passe absent accepté")
	}
	// -suivre-mails (V1.9) sans compte Gmail : une erreur au démarrage, pas un suivi muet.
	dossier := t.TempDir()
	mdp := filepath.Join(dossier, "mdp")
	os.WriteFile(mdp, []byte(rand.Text()), 0o600)
	err := lancer(ctx, func() {}, []string{"-mot-de-passe", mdp, "-db", filepath.Join(dossier, "c.db"), "-fichiers", filepath.Join(dossier, "f"),
		"-adresse", "127.0.0.1:0", "-suivre-mails"}, &sortie)
	if err == nil || !strings.Contains(err.Error(), "-gmail-adresse") {
		t.Errorf("-suivre-mails sans -gmail-adresse : %v", err)
	}
}

// -copie-vers (V0.6) : écrit la copie et s'arrête, sans mot de passe ni serveur ; refuse une base absente.
func TestCopieVers(t *testing.T) {
	dossier := t.TempDir()
	db := filepath.Join(dossier, "c.db")
	var sortie strings.Builder
	// Une base absente : refusée, et pas créée.
	err := lancer(context.Background(), func() {}, []string{"-db", db, "-copie-vers", filepath.Join(dossier, "copie.db")}, &sortie)
	if err == nil {
		t.Fatal("copie d'une base absente acceptée")
	}
	if _, err := os.Stat(db); err == nil {
		t.Error("la base absente a été créée")
	}
	// Une base qui existe : copiée.
	b, err := base.Ouvrir(db)
	if err != nil {
		t.Fatal(err)
	}
	b.Creer(candidature.Candidature{Entreprise: "Atelier Nord", Poste: "Dev", Type: candidature.Stage, Statut: candidature.AEnvoyer})
	b.Fermer()
	copie := filepath.Join(dossier, "copie.db")
	if err := lancer(context.Background(), func() {}, []string{"-db", db, "-copie-vers", copie}, &sortie); err != nil {
		t.Fatal(err)
	}
	c, err := base.Ouvrir(copie)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Fermer()
	if cs, _ := c.Lister(); len(cs) != 1 || cs[0].Entreprise != "Atelier Nord" {
		t.Errorf("copie : %+v", cs)
	}
	if !strings.Contains(sortie.String(), "copie de "+db+" écrite dans "+copie) {
		t.Errorf("sortie : %q", sortie.String())
	}
}

// -lba-cle (V1.4) et -jeton-vigie (V1.5) : une clé sur une ligne, sans espace au milieu ; un fichier absent est
// une erreur ; le message cite le nom donné, jamais le contenu.
func TestLireCle(t *testing.T) {
	dossier := t.TempDir()
	for contenu, ok := range map[string]bool{"cle-fictive-assez-longue\n": true, "courte": false, "deux mots-et-plus-long-que-16": false, "": false} {
		f := filepath.Join(dossier, "cle")
		os.WriteFile(f, []byte(contenu), 0o600)
		_, err := lireCle(f, "jeton de vigie")
		if (err == nil) != ok {
			t.Errorf("%q : %v", contenu, err)
		}
		if err != nil && (!strings.Contains(err.Error(), "jeton de vigie") || strings.Contains(err.Error(), "mots-et")) {
			t.Errorf("%q : message %q", contenu, err)
		}
	}
	if _, err := lireCle(filepath.Join(dossier, "absent"), "clé"); err == nil {
		t.Error("fichier absent accepté")
	}
}
