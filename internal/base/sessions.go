// Les sessions de connexion, gardées en base pour survivre à un redémarrage de l'app (choix du 07/12/2026 :
// 30 jours). La base ne connaît que l'empreinte de chaque jeton, jamais le jeton lui-même.
// Utilisé par : internal/web (connexion, déconnexion, et la vérification de chaque requête).
// Ne fabrique ni ne hache aucun jeton : c'est internal/web/connexion.go qui le fait.
package base

import "time"

// CreerSession enregistre une session : l'empreinte de son jeton, et l'instant où elle expire.
func (b *Base) CreerSession(empreinte string, expire time.Time) error {
	_, err := b.db.Exec(`INSERT INTO sessions (empreinte, expire_le, cree_le) VALUES (?, ?, ?)`,
		empreinte, expire.Unix(), b.horodatage())
	return err
}

// SessionValide dit si une session de cette empreinte existe et n'a pas expiré à l'instant maintenant.
// À l'instant exact de l'expiration, elle n'est déjà plus valide.
func (b *Base) SessionValide(empreinte string, maintenant time.Time) (bool, error) {
	var n int
	err := b.db.QueryRow(`SELECT count(*) FROM sessions WHERE empreinte = ? AND expire_le > ?`,
		empreinte, maintenant.Unix()).Scan(&n)
	return n == 1, err
}

// SupprimerSession efface une session (la déconnexion). Sans erreur si elle n'existe pas.
func (b *Base) SupprimerSession(empreinte string) error {
	_, err := b.db.Exec(`DELETE FROM sessions WHERE empreinte = ?`, empreinte)
	return err
}

// PurgerSessions efface les sessions expirées. Appelée à chaque connexion : la table reste petite.
func (b *Base) PurgerSessions(maintenant time.Time) error {
	_, err := b.db.Exec(`DELETE FROM sessions WHERE expire_le <= ?`, maintenant.Unix())
	return err
}
