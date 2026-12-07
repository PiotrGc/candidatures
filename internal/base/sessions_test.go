// Tests des sessions de connexion : une session vit jusqu'à sa date d'expiration, pas une seconde de plus,
// et la déconnexion la supprime. La base ne voit jamais le jeton, seulement son empreinte.
package base

import (
	"strings"
	"testing"
	"time"
)

func TestSessions(t *testing.T) {
	b, chemin := nouvelle(t)
	empreinte := strings.Repeat("ab", 32) // 64 caractères hexadécimaux, comme un SHA-256
	expire := horloge.Add(30 * 24 * time.Hour)
	if err := b.CreerSession(empreinte, expire); err != nil {
		t.Fatal(err)
	}
	for _, cas := range []struct {
		nom    string
		quand  time.Time
		valide bool
	}{
		{"tout de suite", horloge, true},
		{"une seconde avant l'expiration", expire.Add(-time.Second), true},
		{"à l'expiration", expire, false},
		{"après", expire.Add(time.Hour), false},
	} {
		if got, err := b.SessionValide(empreinte, cas.quand); err != nil || got != cas.valide {
			t.Errorf("%s : %v (%v), attendu %v", cas.nom, got, err, cas.valide)
		}
	}
	if got, _ := b.SessionValide(strings.Repeat("cd", 32), horloge); got {
		t.Error("une empreinte inconnue est acceptée")
	}

	// La session survit à un redémarrage de l'app.
	b.Fermer()
	b = ouvrir(t, chemin)
	t.Cleanup(func() { b.Fermer() })
	if got, _ := b.SessionValide(empreinte, horloge); !got {
		t.Error("session perdue après réouverture")
	}

	if err := b.SupprimerSession(empreinte); err != nil {
		t.Fatal(err)
	}
	if got, _ := b.SessionValide(empreinte, horloge); got {
		t.Error("session encore valide après déconnexion")
	}
}

func TestPurgerSessions(t *testing.T) {
	b, _ := nouvelle(t)
	vieille, recente := strings.Repeat("01", 32), strings.Repeat("02", 32)
	b.CreerSession(vieille, horloge.Add(-time.Hour))
	b.CreerSession(recente, horloge.Add(time.Hour))
	if err := b.PurgerSessions(horloge); err != nil {
		t.Fatal(err)
	}
	var n int
	b.db.QueryRow("SELECT count(*) FROM sessions").Scan(&n)
	if n != 1 {
		t.Errorf("%d sessions après la purge, attendu 1", n)
	}
	if ok, _ := b.SessionValide(recente, horloge); !ok {
		t.Error("la session encore valide a été purgée")
	}
}

// La table refuse une empreinte qui n'a pas la forme d'un SHA-256 en hexadécimal : jamais un jeton en clair.
func TestSessionEmpreinteMalFaite(t *testing.T) {
	b, _ := nouvelle(t)
	for _, e := range []string{"", "jeton-en-clair", strings.Repeat("AB", 32), strings.Repeat("ab", 33)} {
		if err := b.CreerSession(e, horloge.Add(time.Hour)); err == nil {
			t.Errorf("empreinte %q acceptée", e)
		}
	}
}
