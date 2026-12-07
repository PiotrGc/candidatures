// Point d'entrée de l'app : lit les options, ouvre la base (la crée et la migre si besoin), lit le mot de
// passe dans son fichier secret, puis lance le site (internal/web). Ctrl+C ou SIGTERM (`docker stop`)
// l'arrêtent proprement : plus de nouvelle connexion, les requêtes en cours finissent (5 s au plus), puis
// la base est fermée.
//
// Lancer en local :
//
//	candidatures -db candidatures.db -mot-de-passe /chemin/du/secret -adresse 127.0.0.1:8080 -fichiers fichiers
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
	"syscall"
	"time"

	"github.com/PiotrGc/candidatures/internal/base"
	"github.com/PiotrGc/candidatures/internal/candidature"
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
	if err := options.Parse(args); err != nil {
		return err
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
	site, err := web.Nouveau(web.Config{Base: b, MotDePasse: mdp, DossierPieces: *dossier})
	if err != nil {
		return err
	}

	// On ouvre le port avant de lancer le serveur : une adresse déjà prise est une erreur immédiate, et
	// le message « prêt » n'est écrit qu'une fois le port vraiment ouvert.
	ecoute, err := net.Listen("tcp", *adresse)
	if err != nil {
		return err
	}
	serveur := web.NouveauServeur(*adresse, site)
	erreurs := make(chan error, 1)
	go func() { erreurs <- serveur.Serve(ecoute) }()
	fmt.Fprintf(sortie, "prêt sur http://%s (base %s, %s)\n", ecoute.Addr(), *chemin, resume(b))

	select {
	case err := <-erreurs:
		return err
	case <-ctx.Done():
		stop() // on rend les signaux : un second Ctrl+C pendant l'arrêt coupe tout de suite
	}
	// Shutdown ferme le port, attend la fin des requêtes en cours (5 s au plus), puis rend la main.
	arret, annuler := context.WithTimeout(context.Background(), 5*time.Second)
	defer annuler()
	if err := serveur.Shutdown(arret); err != nil {
		return fmt.Errorf("arrêt : %w", err)
	}
	if err := <-erreurs; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	fmt.Fprintln(sortie, "arrêt propre")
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
