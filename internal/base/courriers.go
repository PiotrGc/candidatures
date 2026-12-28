// Le suivi des mails en base (V1.9) : quelles adresses suivre, et le dernier mail reçu de chaque entreprise.
// Utilisé par : internal/web/suivi.go.
package base

import (
	"database/sql"
	"errors"
	"time"

	c "github.com/PiotrGc/candidatures/internal/candidature"
)

// Suivie : une candidature à suivre dans Gmail, et ce que le suivi en sait déjà.
type Suivie struct {
	c.Candidature
	Adresse     string
	Depuis      c.Jour    // le jour du brouillon, sinon de la saisie : un mail envoyé avant n'est pas cette candidature
	EnvoisApres time.Time // les envois jusque-là sont ignorés : Piotr a annulé (zéro : jamais)
	VuJusquau   time.Time // le dernier mail reçu déjà noté (zéro : aucun)
	Echec       bool      // ce dernier mail est un échec de distribution, pas encore marqué « vu »
}

// Courrier : le dernier mail reçu. Echec : l'avis d'une adresse invalide.
type Courrier struct {
	Le        time.Time
	De, Objet string
	Echec     bool
}

// ASuivre rend les candidatures qui attendent quelque chose de Gmail : un brouillon rangé pas encore envoyé, ou une
// réponse. L'adresse est celle de la piste, ou celle saisie à la main (V1.11) ; sans adresse, pas de suivi.
func (b *Base) ASuivre() ([]Suivie, error) {
	lignes, err := b.db.Query(`SELECT d.id, coalesce(p.adresse, d.adresse), p.brouillon_le, d.cree_le, d.suivi_apres, k.recu_le,
		coalesce(k.sorte = 'echec', 0) FROM candidatures d
		LEFT JOIN pistes p ON p.candidature_id = d.id
		LEFT JOIN courriers k ON k.candidature_id = d.id
		WHERE coalesce(p.adresse, d.adresse) <> '' AND (d.statut IN ('envoyee', 'relancee') OR
			d.statut = 'a_envoyer' AND (p.candidature_id IS NULL OR p.brouillon_le IS NOT NULL))
		ORDER BY d.id`)
	if err != nil {
		return nil, err
	}
	defer lignes.Close()
	var ss []Suivie
	for lignes.Next() {
		var s Suivie
		var brouillon, creee, apres, vu sql.NullString
		if err := lignes.Scan(&s.ID, &s.Adresse, &brouillon, &creee, &apres, &vu, &s.Echec); err != nil {
			return nil, err
		}
		if s.Depuis, err = jourLu(brouillon); err != nil {
			return nil, err
		}
		if !brouillon.Valid {
			saisie, err := instantLu(creee)
			if err != nil {
				return nil, err
			}
			s.Depuis = c.JourDe(saisie)
		}
		if s.EnvoisApres, err = instantLu(apres); err != nil {
			return nil, err
		}
		if s.VuJusquau, err = instantLu(vu); err != nil {
			return nil, err
		}
		ss = append(ss, s)
	}
	if err := lignes.Err(); err != nil {
		return nil, err
	}
	for i := range ss {
		if ss[i].Candidature, err = b.Obtenir(ss[i].ID); err != nil {
			return nil, err
		}
	}
	return ss, nil
}

// instantLu relit un instant de la base ; NULL donne l'instant zéro.
func instantLu(s sql.NullString) (time.Time, error) {
	if !s.Valid {
		return time.Time{}, nil
	}
	return time.Parse(time.RFC3339, s.String)
}

// NoterCourrier garde ce mail comme le dernier reçu pour la candidature id.
func (b *Base) NoterCourrier(id int64, k Courrier) error {
	sorte := "reponse"
	if k.Echec {
		sorte = "echec"
	}
	_, err := b.db.Exec(`INSERT INTO courriers (candidature_id, recu_le, jour, de, objet, sorte) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (candidature_id) DO UPDATE SET recu_le = excluded.recu_le, jour = excluded.jour, de = excluded.de,
		objet = excluded.objet, sorte = excluded.sorte`,
		id, k.Le.UTC().Format(time.RFC3339), c.JourDe(k.Le).String(), k.De, k.Objet, sorte)
	return err
}

// CourrierDe rend le mail reçu à montrer sur la fiche, et false s'il n'y en a pas ou s'il a été marqué « vu ».
func (b *Base) CourrierDe(id int64) (Courrier, bool, error) {
	var k Courrier
	var le, sorte string
	err := b.db.QueryRow(`SELECT recu_le, de, objet, sorte FROM courriers WHERE candidature_id = ? AND sorte <> 'vu'`, id).
		Scan(&le, &k.De, &k.Objet, &sorte)
	if errors.Is(err, sql.ErrNoRows) {
		return k, false, nil
	} else if err != nil {
		return k, false, err
	}
	k.Echec = sorte == "echec"
	k.Le, err = time.Parse(time.RFC3339, le)
	return k, err == nil, err
}

// MarquerCourrierVu : ce mail ne change rien (« bien reçu, nous revenons vers vous »). La relance reprend, et le suivi ne
// signalera qu'un mail plus récent.
func (b *Base) MarquerCourrierVu(id int64) error {
	_, err := b.db.Exec(`UPDATE courriers SET sorte = 'vu' WHERE candidature_id = ?`, id)
	return err
}
