// Les réglages d'apparence (V0.4) : le mode clair ou sombre, le thème, l'accent et « réduire la
// transparence ». Une seule ligne en base (migration 0005).
// Utilisé par : internal/web (apparence.go), qui vérifie les valeurs avant de les enregistrer et pose les
// réglages sur chaque page.
package base

// Reglages : l'apparence choisie par Piotr. Les valeurs sont celles stockées (« appareil », « nuit »…).
type Reglages struct {
	Mode                string // appareil, sombre ou clair
	Theme               string
	Accent              string
	TransparenceReduite bool
}

// LireReglages rend les réglages enregistrés.
func (b *Base) LireReglages() (Reglages, error) {
	var r Reglages
	err := b.db.QueryRow(`SELECT mode, theme, accent, transparence_reduite FROM reglages WHERE id = 1`).
		Scan(&r.Mode, &r.Theme, &r.Accent, &r.TransparenceReduite)
	return r, err
}

// EnregistrerReglages remplace les réglages. Les CHECK de la table refusent un mode inconnu.
func (b *Base) EnregistrerReglages(r Reglages) error {
	_, err := b.db.Exec(`UPDATE reglages SET mode = ?, theme = ?, accent = ?, transparence_reduite = ? WHERE id = 1`,
		r.Mode, r.Theme, r.Accent, r.TransparenceReduite)
	return err
}
