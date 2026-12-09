// Package base garde les candidatures dans un fichier SQLite. Ce fichier : ouvrir la base avec les bons
// réglages, et appliquer les migrations (le schéma, versionné).
// Utilisé par : cmd/candidatures, et internal/web à travers cmd/candidatures.
//
// Le pilote est modernc.org/sqlite : SQLite traduit en Go pur. Pas de cgo, donc un binaire statique pour
// l'image « scratch », comme serveur-http et kv-go. Raisons et sources : 01 Entrées/Recherche (vault).
package base

import (
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite" // enregistre le pilote « sqlite » auprès de database/sql
)

// Base : la connexion à la base, et l'horloge qui date les créations et les modifications.
type Base struct {
	db *sql.DB
	// Maintenant donne l'heure. Remplacée dans les tests par une heure fixe. Par défaut : time.Now.
	Maintenant func() time.Time
}

// ErrBaseTropRecente : la base a été créée par une version plus récente de l'app. Une version ancienne ne
// connaît pas son schéma : elle refuse de l'ouvrir plutôt que de l'abîmer.
var ErrBaseTropRecente = errors.New("base créée par une version plus récente de l'app")

// Les réglages de chaque connexion, passés dans l'adresse (le « DSN ») :
//   - busy_timeout(5000) : si la base est verrouillée, attendre jusqu'à 5 s au lieu d'échouer tout de suite.
//     En premier : le passage en WAL juste après peut déjà devoir attendre ;
//   - journal_mode(WAL) : les écritures vont d'abord dans un journal à part (fichier -wal). Plus sûr en cas
//     de coupure, et les lectures ne bloquent pas les écritures ;
//   - foreign_keys(1) : SQLite ne vérifie les clés étrangères (et ne fait les ON DELETE CASCADE) que si on le
//     lui demande, à chaque connexion ;
//   - temp_store(2) : les tables et index temporaires de SQLite (un tri, une grosse requête) restent en
//     mémoire. L'image « scratch » (V0.5) n'a pas de /tmp, et tout sauf /data y est en lecture seule ;
//   - _txlock=immediate : une transaction prend le verrou d'écriture dès son début. Sans ça, deux
//     transactions qui lisent puis écrivent pourraient se bloquer l'une l'autre (« database is locked »).
const reglages = "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=temp_store(2)&_txlock=immediate"

// Ouvrir ouvre (ou crée) la base du fichier chemin et la met au dernier schéma.
func Ouvrir(chemin string) (*Base, error) {
	// « ? » et « # » couperaient l'adresse et ses réglages : un tel nom de fichier est refusé.
	if chemin == "" || strings.ContainsAny(chemin, "?#") {
		return nil, fmt.Errorf("chemin de base invalide %q", chemin)
	}
	db, err := sql.Open("sqlite", "file:"+chemin+reglages)
	if err != nil {
		return nil, err
	}
	// Une seule connexion : un seul utilisateur, et SQLite n'écrit qu'une chose à la fois de toute façon.
	// Les requêtes passent l'une après l'autre, sans jamais d'erreur « base verrouillée ».
	db.SetMaxOpenConns(1)
	b := &Base{db: db, Maintenant: time.Now}
	if err := b.migrer(); err != nil {
		db.Close()
		return nil, err
	}
	return b, nil
}

// Fermer ferme la base. SQLite vide alors le journal WAL dans le fichier principal.
func (b *Base) Fermer() error { return b.db.Close() }

// CopierVers écrit une copie cohérente de toute la base dans le fichier chemin, qui ne doit pas exister
// (V0.6, pour la sauvegarde du homelab). VACUUM INTO lit la base dans une seule transaction : la copie est
// celle d'un instant, même si l'app écrit en même temps (WAL). Copier le fichier .db à la main, lui,
// pourrait attraper une écriture à moitié faite, ou oublier ce qui est encore dans le fichier -wal.
func (b *Base) CopierVers(chemin string) error {
	if chemin == "" || strings.ContainsAny(chemin, "?#") {
		return fmt.Errorf("chemin de copie invalide %q", chemin)
	}
	if _, err := os.Stat(chemin); err == nil {
		return fmt.Errorf("copie : %s existe déjà, je ne l'écrase pas", chemin)
	}
	_, err := b.db.Exec(`VACUUM INTO ?`, chemin)
	return err
}

// Version rend le numéro de la dernière migration appliquée (PRAGMA user_version, un entier gardé par
// SQLite dans l'en-tête du fichier).
func (b *Base) Version() (int, error) {
	var v int
	err := b.db.QueryRow("PRAGMA user_version").Scan(&v)
	return v, err
}

// migration : un fichier SQL embarqué, et son numéro (lu dans son nom : 0001_initial.sql → 1).
type migration struct {
	numero int
	nom    string
	sql    string
}

//go:embed migrations/*.sql
var fichiersMigrations embed.FS

// migrations : toutes les migrations, triées par numéro. Lues une fois, au démarrage du programme.
var migrations = lireMigrations()

func lireMigrations() []migration {
	noms, err := fs.Glob(fichiersMigrations, "migrations/*.sql")
	if err != nil {
		panic(err)
	}
	var ms []migration
	for _, nom := range noms {
		base := strings.TrimPrefix(nom, "migrations/")
		numero, err := strconv.Atoi(strings.SplitN(base, "_", 2)[0])
		if err != nil {
			panic(fmt.Sprintf("migration %s : le nom doit commencer par son numéro (0001_…)", base))
		}
		contenu, err := fichiersMigrations.ReadFile(nom)
		if err != nil {
			panic(err)
		}
		ms = append(ms, migration{numero, base, string(contenu)})
	}
	sort.Slice(ms, func(i, j int) bool { return ms[i].numero < ms[j].numero })
	return ms
}

// migrer applique, dans l'ordre, les migrations que la base n'a pas encore. Chacune dans sa transaction,
// avec la mise à jour de user_version : une migration est appliquée entièrement, ou pas du tout. Relancée
// sur une base à jour, elle ne fait rien.
func (b *Base) migrer() error {
	v, err := b.Version()
	if err != nil {
		return err
	}
	if v > len(migrations) {
		return fmt.Errorf("%w (schéma n°%d, cette version connaît le n°%d)", ErrBaseTropRecente, v, len(migrations))
	}
	for _, m := range migrations {
		if m.numero <= v {
			continue
		}
		tx, err := b.db.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(m.sql); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %s : %w", m.nom, err)
		}
		// Un PRAGMA ne prend pas de paramètre « ? » : le numéro est un entier, formaté ici.
		if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", m.numero)); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("migration %s : %w", m.nom, err)
		}
	}
	return nil
}
