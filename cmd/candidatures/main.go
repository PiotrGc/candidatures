// Point d'entrée de l'app : lit les options, ouvre la base (la crée et la migre si besoin), lit le mot de
// passe dans son fichier secret, puis lance le site (internal/web). Ctrl+C ou SIGTERM (`docker stop`)
// l'arrêtent proprement : plus de nouvelle connexion, les requêtes en cours finissent (5 s au plus), puis
// la base est fermée.
//
// Lancer en local :
//
//	candidatures -db candidatures.db -mot-de-passe /chemin/du/secret -adresse 127.0.0.1:8080 -fichiers fichiers
//
// Avec -adresse-metriques (V0.5), un second serveur sert /metrics (Prometheus) sur son propre port, sans
// mot de passe : dans le homelab, seul le réseau de Prometheus le joint (V0.6).
//
// Avec -copie-vers (V0.6), il ne lance rien : il écrit une copie cohérente de la base, puis s'arrête. C'est
// ce qu'appelle la sauvegarde du homelab, pendant que l'app tourne :
//
//	candidatures -db /data/candidatures.db -copie-vers /data/sauvegarde.db
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/PiotrGc/candidatures/internal/base"
	"github.com/PiotrGc/candidatures/internal/brouillons"
	"github.com/PiotrGc/candidatures/internal/candidature"
	"github.com/PiotrGc/candidatures/internal/metriques"
	"github.com/PiotrGc/candidatures/internal/web"
)

func main() {
	// signal.NotifyContext rend un contexte annulé quand le programme reçoit Ctrl+C (os.Interrupt) ou
	// SIGTERM, le signal de `docker stop` et de systemd. Dans un conteneur, l'app est le processus n°1 :
	// sans ce code, elle ignorerait SIGTERM et Docker la tuerait au bout de 10 s, en pleine écriture
	// peut-être (erreur notée dans le journal des incidents, serveur-http v1.1).
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := lancer(ctx, stop, os.Args[1:], os.Stdout); err != nil {
		log.Fatal(err)
	}
}

// lancer fait tout le travail, jusqu'à l'annulation de ctx. Séparé de main pour être testé.
func lancer(ctx context.Context, stop context.CancelFunc, args []string, sortie io.Writer) error {
	options := flag.NewFlagSet("candidatures", flag.ContinueOnError)
	options.SetOutput(sortie)
	chemin := options.String("db", "candidatures.db", "fichier de la base SQLite (créé s'il n'existe pas)")
	fichierMdp := options.String("mot-de-passe", "", "fichier qui contient le mot de passe (un secret Docker), obligatoire")
	adresse := options.String("adresse", "127.0.0.1:8080", "adresse et port où écouter")
	dossier := options.String("fichiers", "", "dossier des pièces jointes (par défaut : « fichiers » à côté de la base)")
	adresseMetriques := options.String("adresse-metriques", "", "adresse et port de la page /metrics (vide : pas de métriques)")
	copie := options.String("copie-vers", "", "écrire une copie cohérente de la base dans ce fichier, puis s'arrêter (sauvegarde)")
	gmailAdresse := options.String("gmail-adresse", "", "l'adresse Gmail dédiée où ranger les brouillons (V1.1 ; vide : pas de brouillons)")
	gmailSecret := options.String("gmail-mot-de-passe", "", "fichier qui contient le mot de passe d'application de cette adresse (un secret Docker)")
	imap := options.String("imap", "imap.gmail.com:993", "serveur IMAP des brouillons (TLS)")
	fichierLBA := options.String("lba-cle", "", "fichier qui contient la clé d'API de La bonne alternance (V1.4, un secret Docker ; vide : pas cette source)")
	fichierVigie := options.String("jeton-vigie", "", "fichier qui contient le jeton de vigie, pour GET /api/relances (V1.5, un secret Docker ; vide : pas d'API)")
	suivreMails := options.Bool("suivre-mails", false, "chercher dans Gmail les candidatures envoyées et les réponses (V1.9 ; lecture seule, en-têtes seulement)")
	if err := options.Parse(args); err != nil {
		return err
	}
	if *copie != "" {
		return copier(*chemin, *copie, sortie)
	}
	if *fichierMdp == "" {
		return errors.New("il manque -mot-de-passe : le fichier qui contient le mot de passe")
	}
	mdp, err := web.LireMotDePasse(*fichierMdp)
	if err != nil {
		return err
	}

	b, err := base.Ouvrir(*chemin)
	if err != nil {
		return fmt.Errorf("base %s : %w", *chemin, err)
	}
	defer b.Fermer()
	if *dossier == "" {
		*dossier = filepath.Join(filepath.Dir(*chemin), "fichiers")
	}
	gmail := brouillons.Compte{Serveur: *imap, Adresse: *gmailAdresse}
	if *gmailAdresse != "" {
		if gmail.MotDePasse, err = lireSecretGmail(*gmailSecret); err != nil {
			return err
		}
	}
	cfg := web.Config{Base: b, MotDePasse: mdp, DossierPieces: *dossier, Gmail: gmail}
	if *suivreMails {
		if *gmailAdresse == "" {
			return errors.New("-suivre-mails demande -gmail-adresse")
		}
		cfg.SuiviMails = ctx
	}
	if *fichierLBA != "" {
		if cfg.CleLBA, err = lireCle(*fichierLBA, "clé de La bonne alternance"); err != nil {
			return err
		}
	}
	if *fichierVigie != "" {
		if cfg.JetonVigie, err = lireCle(*fichierVigie, "jeton de vigie"); err != nil {
			return err
		}
	}
	site, err := web.Nouveau(cfg)
	if err != nil {
		return err
	}

	// Les serveurs : le site, et la page /metrics si elle est demandée. Chaque port est ouvert avant de
	// lancer son serveur : une adresse déjà prise est une erreur immédiate, et le message « prêt » n'est
	// écrit qu'une fois les ports vraiment ouverts.
	var serveurs []*http.Server
	var ecoutes []net.Listener
	if *adresseMetriques != "" {
		m := metriques.Nouvelles()
		site = m.Mesurer(site)
		// Le total, et les candidatures à relancer aujourd'hui (à l'heure de Paris), comme sur l'accueil.
		compter := func() (int, int, error) {
			cs, err := b.Lister()
			n, aujourdhui := 0, candidature.JourDe(time.Now())
			for _, c := range cs {
				if c.ARelancer(aujourdhui, candidature.DelaiRelance) {
					n++
				}
			}
			return len(cs), n, err
		}
		serveurs = append(serveurs, web.NouveauServeur(*adresseMetriques, m.Page(compter)))
	}
	serveurs = append([]*http.Server{web.NouveauServeur(*adresse, site)}, serveurs...)
	for _, s := range serveurs {
		l, err := net.Listen("tcp", s.Addr)
		if err != nil {
			for _, deja := range ecoutes {
				deja.Close()
			}
			return err
		}
		ecoutes = append(ecoutes, l)
	}
	erreurs := make(chan error, len(serveurs))
	for i, s := range serveurs {
		go func() { erreurs <- s.Serve(ecoutes[i]) }()
	}
	fmt.Fprintf(sortie, "prêt sur http://%s (base %s, %s)\n", ecoutes[0].Addr(), *chemin, resume(b))
	if len(ecoutes) > 1 {
		fmt.Fprintf(sortie, "métriques sur http://%s/metrics\n", ecoutes[1].Addr())
	}

	select {
	case err := <-erreurs:
		return err
	case <-ctx.Done():
		stop() // on rend les signaux : un second Ctrl+C pendant l'arrêt coupe tout de suite
	}
	// Shutdown ferme les ports, attend la fin des requêtes en cours (5 s au plus en tout), puis rend la main.
	arret, annuler := context.WithTimeout(context.Background(), 5*time.Second)
	defer annuler()
	for _, s := range serveurs {
		if err := s.Shutdown(arret); err != nil {
			return fmt.Errorf("arrêt : %w", err)
		}
	}
	for range serveurs {
		if err := <-erreurs; !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	}
	fmt.Fprintln(sortie, "arrêt propre")
	return nil
}

// lireSecretGmail lit le mot de passe d'application : 16 lettres, que Google affiche par groupes de 4 (les
// espaces sont retirés). Jamais recopié dans une erreur.
func lireSecretGmail(chemin string) (string, error) {
	if chemin == "" {
		return "", errors.New("il manque -gmail-mot-de-passe : le fichier du mot de passe d'application")
	}
	contenu, err := os.ReadFile(chemin)
	if err != nil {
		return "", fmt.Errorf("mot de passe d'application : %w", err)
	}
	mdp := strings.Join(strings.Fields(string(contenu)), "")
	if len(mdp) < 12 || len(mdp) > 64 {
		return "", errors.New("mot de passe d'application : il fait 16 caractères (sans les espaces)")
	}
	return mdp, nil
}

// lireCle : une clé ou un jeton lu dans un secret Docker (la clé de La bonne alternance, le jeton de vigie), sans
// les espaces ni le retour à la ligne autour. nom sert aux messages d'erreur, qui ne citent jamais le contenu.
func lireCle(chemin, nom string) (string, error) {
	contenu, err := os.ReadFile(chemin)
	if err != nil {
		return "", fmt.Errorf("%s : %w", nom, err)
	}
	cle := strings.TrimSpace(string(contenu))
	if len(cle) < 16 || len(cle) > 4096 || strings.ContainsAny(cle, " \t\r\n") {
		return "", errors.New(nom + " : une seule ligne, sans espace, de 16 à 4096 caractères")
	}
	return cle, nil
}

// copier écrit la copie de la base chemin dans vers. La base doit exister : sauvegarder une base qui
// n'existe pas encore la créerait, vide, à sa place (une faute de frappe dans -db passerait inaperçue).
func copier(chemin, vers string, sortie io.Writer) error {
	if _, err := os.Stat(chemin); err != nil {
		return fmt.Errorf("base %s : %w", chemin, err)
	}
	b, err := base.Ouvrir(chemin)
	if err != nil {
		return fmt.Errorf("base %s : %w", chemin, err)
	}
	defer b.Fermer()
	if err := b.CopierVers(vers); err != nil {
		return err
	}
	fmt.Fprintf(sortie, "copie de %s écrite dans %s (%s)\n", chemin, vers, resume(b))
	return nil
}

// resume : où en est la base, en une ligne (le message de la V0.0, gardé au démarrage).
func resume(b *base.Base) string {
	cs, err := b.Lister()
	if err != nil {
		return "base illisible : " + err.Error()
	}
	aujourdhui := candidature.JourDe(time.Now())
	aRelancer := 0
	for _, c := range cs {
		if c.ARelancer(aujourdhui, candidature.DelaiRelance) {
			aRelancer++
		}
	}
	return fmt.Sprintf("%d candidatures, %d sur %d cette semaine, %d à relancer", len(cs),
		candidature.EnvoyeesDansLaSemaine(cs, aujourdhui), candidature.ObjectifSemaine, aRelancer)
}
