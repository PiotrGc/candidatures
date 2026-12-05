// Point d'entrée de l'app. En V0.0, il ne fait qu'ouvrir la base (la créer et la migrer si besoin) et dire
// où elle en est : de quoi vérifier que le projet compile et que sa base marche. Le serveur web arrive en V0.1.
package main

import (
	"flag"
	"fmt"
	"log"
	"time"

	"github.com/PiotrGc/candidatures/internal/base"
	"github.com/PiotrGc/candidatures/internal/candidature"
)

func main() {
	chemin := flag.String("db", "candidatures.db", "fichier de la base SQLite (créé s'il n'existe pas)")
	flag.Parse()

	b, err := base.Ouvrir(*chemin)
	if err != nil {
		log.Fatalf("base %s : %v", *chemin, err)
	}
	defer b.Fermer()

	version, err := b.Version()
	if err != nil {
		log.Fatal(err)
	}
	cs, err := b.Lister()
	if err != nil {
		log.Fatal(err)
	}
	aujourdhui := candidature.JourDe(time.Now())
	aRelancer := 0
	for _, cand := range cs {
		if cand.ARelancer(aujourdhui, candidature.DelaiRelance) {
			aRelancer++
		}
	}
	fmt.Printf("base %s (schéma n°%d) : %d candidatures, %d sur %d cette semaine, %d à relancer aujourd'hui (%s)\n",
		*chemin, version, len(cs), candidature.EnvoyeesDansLaSemaine(cs, aujourdhui), candidature.ObjectifSemaine,
		aRelancer, aujourdhui)
}
