// Tests du suivi automatique des mails (V1.9), avec un faux relevé : ce que chaque mail change, et ce qu'il ne doit pas
// changer. Chaque scénario passe deux fois : le second passage ne doit rien ajouter. Données fictives.
package web

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/PiotrGc/candidatures/internal/base"
	"github.com/PiotrGc/candidatures/internal/brouillons"
	c "github.com/PiotrGc/candidatures/internal/candidature"
)

// fauxReleve : ce que Gmail rendrait. pendant est appelé au milieu de la lecture.
type fauxReleve struct {
	mu        sync.Mutex
	r         brouillons.Releve
	err       error
	pendant   func()
	demandees []string
	depuis    time.Time
	appels    int
}

func (f *fauxReleve) relever(_ context.Context, _ brouillons.Compte, adresses []string, depuis time.Time) (brouillons.Releve, error) {
	f.mu.Lock()
	f.appels++
	f.demandees, f.depuis = adresses, depuis
	r, err, pendant := f.r, f.err, f.pendant
	f.mu.Unlock()
	if pendant != nil {
		pendant()
	}
	return r, err
}

func (f *fauxReleve) nombre() int { f.mu.Lock(); defer f.mu.Unlock(); return f.appels }

const rh = "rh@lumen.fr"

// le lit « 2026-11-02 09:00 », à Paris.
func le(t *testing.T, s string) time.Time {
	t.Helper()
	h, err := time.ParseInLocation("2006-01-02 15:04", s, c.Paris)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// ajouterSuivie : une piste dont le brouillon a été rangé le 2 novembre 2026.
func (e *essai) ajouterSuivie(nom, siren, adresse string) int64 {
	e.t.Helper()
	id, err := e.base.AjouterPiste(c.Candidature{Entreprise: nom, Poste: "Candidature spontanée", Type: c.Alternance, Statut: c.AEnvoyer},
		base.Piste{Siren: siren, Adresse: adresse, Page: "https://exemple.fr/"})
	if err == nil {
		err = e.base.MarquerBrouillon(id, c.JourDe(le(e.t, "2026-11-02 12:00")))
	}
	if err != nil {
		e.t.Fatal(err)
	}
	return id
}

// appSuivie : l'app du suivi, sur la base de l'essai, pour appeler un passage à la main.
func (e *essai) appSuivie(f *fauxReleve) *App {
	return &App{base: e.base, maintenant: e.maintenant, suivi: suivi{relever: f.relever}}
}

func chemin(id int64) string { return fmt.Sprintf("/candidatures/%d", id) }

func passer(t *testing.T, a *App) etatSuivi {
	t.Helper()
	etat, err := a.releverMails(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return etat
}

func TestSuiviDesMails(t *testing.T) {
	for nom, cas := range map[string]struct {
		envoyes        []string
		recus          []string // « ! » devant : un échec de distribution
		statut         c.Statut
		envoyee        string
		contact        string
		aLire, echec   bool
		relances, recu int
	}{
		"rien":                              {statut: c.AEnvoyer},
		"envoi":                             {envoyes: []string{"2026-11-03 23:50"}, statut: c.Envoyee, envoyee: "2026-11-03", contact: "2026-11-03"},
		"envoi le jour du brouillon":        {envoyes: []string{"2026-11-02 08:00"}, statut: c.Envoyee, envoyee: "2026-11-02", contact: "2026-11-02"},
		"envoi d'avant le brouillon":        {envoyes: []string{"2026-10-20 09:00"}, statut: c.AEnvoyer},
		"mail reçu sans envoi":              {recus: []string{"2026-11-03 09:00"}, statut: c.AEnvoyer},
		"mail reçu avant l'envoi":           {envoyes: []string{"2026-11-05 09:00"}, recus: []string{"2026-11-03 09:00"}, statut: c.Envoyee, envoyee: "2026-11-05", contact: "2026-11-05"},
		"correction le lendemain":           {envoyes: []string{"2026-11-03 09:00", "2026-11-04 09:00"}, statut: c.Envoyee, envoyee: "2026-11-03", contact: "2026-11-03"},
		"deux relances":                     {envoyes: []string{"2026-11-03 09:00", "2026-11-13 09:00", "2026-11-25 09:00"}, statut: c.Relancee, envoyee: "2026-11-03", contact: "2026-11-25", relances: 2},
		"réponse":                           {envoyes: []string{"2026-11-03 09:00"}, recus: []string{"2026-11-06 09:00"}, statut: c.Envoyee, envoyee: "2026-11-03", contact: "2026-11-03", aLire: true, recu: 1},
		"relance puis réponse":              {envoyes: []string{"2026-11-03 09:00", "2026-11-13 09:00"}, recus: []string{"2026-11-14 09:00"}, statut: c.Relancee, envoyee: "2026-11-03", contact: "2026-11-13", aLire: true, relances: 1, recu: 1},
		"conversation après la réponse":     {envoyes: []string{"2026-11-03 09:00", "2026-11-08 09:00"}, recus: []string{"2026-11-06 09:00", "2026-11-09 09:00"}, statut: c.Envoyee, envoyee: "2026-11-03", contact: "2026-11-03", aLire: true, recu: 1},
		"adresse invalide":                  {envoyes: []string{"2026-11-03 09:00"}, recus: []string{"!2026-11-03 09:01"}, statut: c.Envoyee, envoyee: "2026-11-03", contact: "2026-11-03", aLire: true, echec: true, recu: 1},
		"adresse invalide, puis renvoi":     {envoyes: []string{"2026-11-03 09:00", "2026-11-03 10:00"}, recus: []string{"!2026-11-03 09:01"}, statut: c.Envoyee, envoyee: "2026-11-03", contact: "2026-11-03"},
		"adresse invalide, renvoi invalide": {envoyes: []string{"2026-11-03 09:00", "2026-11-03 10:00"}, recus: []string{"!2026-11-03 09:01", "!2026-11-03 10:01"}, statut: c.Envoyee, envoyee: "2026-11-03", contact: "2026-11-03", aLire: true, echec: true, recu: 1},
	} {
		t.Run(nom, func(t *testing.T) {
			e := nouvelEssai(t)
			id := e.ajouterSuivie("Lumen Studio", "100000003", rh)
			f := &fauxReleve{r: brouillons.Releve{Envoyes: map[string][]time.Time{}, Recus: map[string][]brouillons.Recu{}}}
			for _, s := range cas.envoyes {
				f.r.Envoyes[rh] = append(f.r.Envoyes[rh], le(t, s))
			}
			for _, s := range cas.recus {
				jour, echec := strings.CutPrefix(s, "!")
				f.r.Recus[rh] = append(f.r.Recus[rh], brouillons.Recu{Le: le(t, jour), De: "lea@lumen.fr", Objet: "Bonjour", Echec: echec})
			}
			a := e.appSuivie(f)
			etat := passer(t, a)
			envois := 0
			if cas.statut != c.AEnvoyer {
				envois = 1
			}
			if etat.Envois != envois || etat.Relances != cas.relances || etat.Recus != cas.recu || etat.Rates != 0 {
				t.Errorf("premier passage : %+v", etat)
			}
			for passage := 1; passage <= 2; passage++ {
				cand, _ := e.base.Obtenir(id)
				k, ok, err := e.base.CourrierDe(id)
				if cand.Statut != cas.statut || cand.EnvoyeeLe.String() != jourAttendu(cas.envoyee) || cand.DernierContact.String() != jourAttendu(cas.contact) ||
					cand.ReponseALire() != cas.aLire || ok != cas.aLire || k.Echec != cas.echec || err != nil {
					t.Errorf("après le passage %d : %+v, courrier %+v (%v, %v)", passage, cand, k, ok, err)
				}
				if h, _ := e.base.Historique(id); len(h) != 1+envois+cas.relances {
					t.Errorf("après le passage %d : historique %+v", passage, h)
				}
				if passage == 1 {
					if etat := passer(t, a); etat != (etatSuivi{}) {
						t.Errorf("le second passage a noté quelque chose : %+v", etat)
					}
				}
			}
		})
	}
}

// jourAttendu : un jour absent, tel que Jour.String le rend.
func jourAttendu(s string) string {
	if s == "" {
		return c.Jour{}.String()
	}
	return s
}

// Seules les candidatures qui attendent quelque chose de Gmail sont demandées, et pas plus loin que 120 jours.
func TestSuiviDemandeSeulementLesSuivies(t *testing.T) {
	e := nouvelEssai(t)
	e.ajouterSuivie("Lumen Studio", "100000003", rh)
	refusee := e.ajouterSuivie("Kestrel", "100000002", "contact@kestrel.fr")
	jour := c.JourDe(le(t, "2026-11-03 09:00"))
	e.base.ChangerStatut(refusee, c.Envoyee, jour)
	e.base.ChangerStatut(refusee, c.Refus, jour)
	e.base.AjouterPiste(c.Candidature{Entreprise: "Sans Brouillon", Poste: "x", Type: c.Alternance, Statut: c.AEnvoyer},
		base.Piste{Siren: "100000009", Adresse: "rh@sans-brouillon.fr", Page: "https://exemple.fr/"})
	f := &fauxReleve{}
	passer(t, e.appSuivie(f))
	if strings.Join(f.demandees, ",") != rh || e.maintenant().Sub(f.depuis) != 120*24*time.Hour {
		t.Errorf("demandé : %v depuis %v", f.demandees, f.depuis)
	}
}

// Un renvoi réussi efface un échec déjà affiché.
func TestSuiviRenvoiEffaceEchec(t *testing.T) {
	e := nouvelEssai(t)
	id := e.ajouterSuivie("Lumen Studio", "100000003", rh)
	f := &fauxReleve{r: brouillons.Releve{Envoyes: map[string][]time.Time{rh: {le(t, "2026-11-03 09:00")}},
		Recus: map[string][]brouillons.Recu{rh: {{Le: le(t, "2026-11-03 09:01"), Echec: true}}}}}
	a := e.appSuivie(f)
	passer(t, a)
	if cand, _ := e.base.Obtenir(id); !cand.ReponseALire() {
		t.Fatal("échec pas signalé")
	}
	f.r.Envoyes[rh] = append(f.r.Envoyes[rh], le(t, "2026-11-20 09:00"))
	passer(t, a)
	if cand, _ := e.base.Obtenir(id); cand.ReponseALire() || cand.Statut != c.Relancee || cand.DernierContact.String() != "2026-11-20" {
		t.Errorf("après le renvoi : %+v", cand)
	}
}

// « Annuler » tient : le passage suivant ne remet pas ce que Piotr vient d'annuler. Un nouvel envoi, lui, compte.
func TestSuiviRespecteAnnuler(t *testing.T) {
	e := nouvelEssai(t)
	e.connecter()
	id := e.ajouterSuivie("Lumen Studio", "100000003", rh)
	f := &fauxReleve{r: brouillons.Releve{Envoyes: map[string][]time.Time{rh: {le(t, "2026-11-03 09:00"), le(t, "2026-11-13 09:00")}}}}
	a := e.appSuivie(f)
	passer(t, a)
	for _, attendu := range []c.Statut{c.Envoyee, c.AEnvoyer} { // annuler la relance, puis l'envoi
		attendre(t, "annuler", e.post(chemin(id)+"/annuler", nil), http.StatusSeeOther, chemin(id))
		if etat := passer(t, a); etat != (etatSuivi{}) {
			t.Errorf("passage après l'annulation : %+v", etat)
		}
		if cand, _ := e.base.Obtenir(id); cand.Statut != attendu {
			t.Errorf("après l'annulation : %s, attendu %s", cand.Statut, attendu)
		}
	}
	f.r.Envoyes[rh] = append(f.r.Envoyes[rh], e.maintenant().Add(time.Hour))
	if etat := passer(t, a); etat.Envois != 1 {
		t.Errorf("nouvel envoi après l'annulation : %+v", etat)
	}
}

// Une candidature en erreur n'arrête pas les autres ; le journal ne donne que son numéro, ni adresse ni objet.
func TestSuiviUneErreurNArretePasLesAutres(t *testing.T) {
	var journal bytes.Buffer
	log.SetOutput(&journal)
	defer log.SetOutput(os.Stderr)
	e := nouvelEssai(t)
	e.ajouterSuivie("Kestrel", "100000002", "contact@kestrel.fr")
	id := e.ajouterSuivie("Lumen Studio", "100000003", rh)
	envoi := []time.Time{le(t, "2026-11-03 09:00")}
	f := &fauxReleve{r: brouillons.Releve{Envoyes: map[string][]time.Time{"contact@kestrel.fr": envoi, rh: envoi},
		// Un objet trop long : la base le refuse (brouillons le coupe avant, en vrai).
		Recus: map[string][]brouillons.Recu{"contact@kestrel.fr": {{Le: le(t, "2026-11-04 09:00"), De: "lea@kestrel.fr", Objet: strings.Repeat("secret", 50)}}}}}
	etat := passer(t, e.appSuivie(f))
	if cand, _ := e.base.Obtenir(id); etat.Rates != 1 || cand.Statut != c.Envoyee {
		t.Errorf("%+v ; la suivante : %+v", etat, cand)
	}
	if s := journal.String(); !strings.Contains(s, "candidature n°1") || strings.Contains(s, "kestrel") || strings.Contains(s, "secret") {
		t.Errorf("journal : %q", s)
	}
}

// Piotr change un statut pendant que l'app lit Gmail : le suivi part de l'état d'après, sans erreur ni écrasement.
func TestSuiviStatutChangePendantLaLecture(t *testing.T) {
	e := nouvelEssai(t)
	id := e.ajouterSuivie("Lumen Studio", "100000003", rh)
	f := &fauxReleve{r: brouillons.Releve{Envoyes: map[string][]time.Time{rh: {le(t, "2026-11-03 09:00")}}}}
	f.pendant = func() { e.base.ChangerStatut(id, c.Envoyee, c.JourDe(le(t, "2026-11-04 09:00"))) }
	etat := passer(t, e.appSuivie(f))
	if cand, _ := e.base.Obtenir(id); etat != (etatSuivi{}) || cand.EnvoyeeLe.String() != "2026-11-04" {
		t.Errorf("%+v ; %+v", etat, cand)
	}
}

// Ce que Piotr voit : la réponse sur l'accueil et la fiche, la relance arrêtée, puis « Relance ».
func TestMailRecuSurLaFiche(t *testing.T) {
	e := nouvelEssai(t)
	e.connecter()
	id := e.ajouterSuivie("Lumen Studio", "100000003", rh)
	f := &fauxReleve{r: brouillons.Releve{Envoyes: map[string][]time.Time{rh: {le(t, "2026-11-03 09:00")}}}}
	a := e.appSuivie(f)
	passer(t, a)
	contient(t, "sans réponse, 34 jours après", e.get(chemin(id)), "À relancer depuis le")
	f.r.Recus = map[string][]brouillons.Recu{rh: {{Le: le(t, "2026-11-06 09:00"), De: "lea@lumen.fr", Objet: "<b>Entretien</b>"}}}
	passer(t, a)
	contient(t, "accueil", e.get("/"), "Réponses à lire", "Lumen Studio", "mail reçu il y a")
	r := e.get(chemin(id))
	contient(t, "fiche", r, "Mail reçu", "lea@lumen.fr", "&lt;b&gt;Entretien&lt;/b&gt;", "Oui, un entretien", "Relance</button>", "Le texte n'est pas disponible ici")
	if strings.Contains(r.corps, "À relancer depuis le") {
		t.Error("la relance ne s'arrête pas après une réponse")
	}
	// Piotr dit que ce mail ne change rien : la relance reprend, et le même mail n'est plus signalé.
	attendre(t, "mail vu", e.post(chemin(id)+"/mail-vu", nil), http.StatusSeeOther, chemin(id))
	passer(t, a)
	r = e.get(chemin(id))
	contient(t, "après « Relance »", r, "À relancer depuis le")
	if strings.Contains(r.corps, "Mail reçu") || strings.Contains(e.get("/").corps, "Réponses à lire") {
		t.Error("le mail vu est encore signalé")
	}
	// Un mail plus récent, si. Et une adresse invalide se dit autrement.
	f.r.Recus[rh] = append(f.r.Recus[rh], brouillons.Recu{Le: le(t, "2026-11-10 09:00"), Echec: true})
	passer(t, a)
	contient(t, "adresse invalide", e.get(chemin(id)), "Adresse invalide")
	contient(t, "adresse invalide sur l'accueil", e.get("/"), "adresse invalide, signalée il y a")
}

// V1.10 : le texte du mail s'affiche à l'ouverture de la fiche, échappé, et n'est gardé nulle part ; « Oui » et « Non »
// changent le statut ; Gmail en panne laisse la fiche et ses boutons.
func TestTexteDuMailSurLaFiche(t *testing.T) {
	var journal bytes.Buffer
	log.SetOutput(&journal)
	defer log.SetOutput(os.Stderr)
	recu := le(t, "2026-11-06 09:00")
	var demandes []string
	var panne error
	ctx, annuler := context.WithCancel(context.Background())
	defer annuler()
	f := &fauxReleve{}
	e := nouvelEssai(t, avecPistes(&fauxGmail{}, true), func(cfg *Config) {
		cfg.SuiviMails, cfg.Relever = ctx, f.relever
		cfg.LireTexte = func(_ context.Context, _ brouillons.Compte, de string, quand time.Time) (string, error) {
			if !quand.Equal(recu) {
				t.Errorf("mail du %v demandé, attendu %v", quand, recu)
			}
			demandes = append(demandes, de)
			return "Bonjour,\n<script>alert(1)</script> mot-secret", panne
		}
	})
	e.connecter()
	e.attendreFin()
	envoi := c.JourDe(le(t, "2026-11-03 09:00"))
	ids := []int64{e.ajouterSuivie("Lumen Studio", "100000003", rh), e.ajouterSuivie("Kestrel", "100000002", "contact@kestrel.fr"),
		e.ajouterSuivie("Orion Data", "100000005", "contact@orion-data.fr")}
	for i, id := range ids {
		e.base.ChangerStatut(id, c.Envoyee, envoi)
		e.base.NoterCourrier(id, base.Courrier{Le: recu, De: fmt.Sprintf("lea%d@exemple.fr", i), Objet: "Suite", Echec: i == 2})
	}
	r := e.get(chemin(ids[0]))
	contient(t, "fiche", r, "Bonjour,\n&lt;script&gt;alert(1)&lt;/script&gt; mot-secret", "Oui, un entretien", "Non</button>")
	if strings.Contains(r.corps, "n'est pas disponible ici") || strings.Count(r.corps, "bouton plein") != 1 {
		t.Error("le texte est annoncé absent, ou deux boutons pleins")
	}
	// Une adresse invalide n'a pas de texte à lire, et aucune autre page ne le demande.
	e.get(chemin(ids[2]))
	e.get("/")
	e.get("/candidatures")
	if fmt.Sprint(demandes) != "[lea0@exemple.fr]" {
		t.Errorf("textes demandés : %v", demandes)
	}
	// Oui : un entretien, à son jour et à son heure. Non : un refus.
	attendre(t, "oui", e.post(chemin(ids[0])+"/statut", url.Values{"vers": {"entretien"}, "le": {"2026-12-15"}, "heure": {"14:30"}}), http.StatusSeeOther, chemin(ids[0]))
	attendre(t, "non", e.post(chemin(ids[1])+"/statut", url.Values{"vers": {"refus"}, "le": {"2026-12-07"}, "heure": {""}}), http.StatusSeeOther, chemin(ids[1]))
	oui, _ := e.base.Obtenir(ids[0])
	non, _ := e.base.Obtenir(ids[1])
	if oui.Statut != c.Entretien || non.Statut != c.Refus {
		t.Errorf("après « Oui » : %s, après « Non » : %s", oui.Statut, non.Statut)
	}
	if strings.Contains(e.get(chemin(ids[0])).corps, "mot-secret") {
		t.Error("le mail s'affiche encore après la réponse")
	}
	// Rien de gardé : ni dans la base, ni dans le journal, même en panne.
	panne = errors.New("coupure")
	e.base.NoterCourrier(ids[2], base.Courrier{Le: recu, De: "lea@orion-data.fr", Objet: "Suite"})
	contient(t, "Gmail en panne", e.get(chemin(ids[2])), "Le texte n'est pas disponible ici", "Oui, un entretien")
	copie := filepath.Join(t.TempDir(), "copie.db")
	if err := e.base.CopierVers(copie); err != nil {
		t.Fatal(err)
	}
	octets, _ := os.ReadFile(copie)
	if len(octets) == 0 || bytes.Contains(octets, []byte("mot-secret")) {
		t.Error("le texte du mail est dans la base")
	}
	if s := journal.String(); !strings.Contains(s, fmt.Sprintf("candidature n°%d : coupure", ids[2])) || strings.Contains(s, "mot-secret") || strings.Contains(s, "orion") {
		t.Errorf("journal : %q", s)
	}
}

// attendreFin attend que la page des pistes ne montre plus de vérification en cours (5 s au plus).
func (e *essai) attendreFin() reponse {
	e.t.Helper()
	for debut := time.Now(); time.Since(debut) < 5*time.Second; time.Sleep(10 * time.Millisecond) {
		if r := e.get("/pistes"); !strings.Contains(r.corps, "Vérification en cours") && strings.Contains(r.corps, "Suivi des mails") {
			return r
		}
	}
	e.t.Fatal("la vérification ne finit pas")
	return reponse{}
}

// Le site entier : la vérification du démarrage, « Vérifier maintenant » pendant qu'elle tourne, puis une panne de Gmail.
func TestVerifierMaintenant(t *testing.T) {
	log.SetOutput(new(bytes.Buffer))
	defer log.SetOutput(os.Stderr)
	retenue := make(chan struct{})
	f := &fauxReleve{pendant: func() { <-retenue }, r: brouillons.Releve{Ambigus: 2, SansConversation: true}}
	ctx, annuler := context.WithCancel(context.Background())
	defer annuler()
	e := nouvelEssai(t, avecPistes(&fauxGmail{}, true), func(cfg *Config) { cfg.SuiviMails, cfg.Relever = ctx, f.relever })
	e.connecter()
	contient(t, "au démarrage", e.get("/pistes"), "Vérification en cours", `<a href="/pistes" data-recharger>`)
	attendre(t, "vérifier", e.post("/mails", nil), http.StatusSeeOther, "/pistes")
	attendre(t, "vérifier encore", e.post("/mails", nil), http.StatusSeeOther, "/pistes")
	retenue <- struct{}{} // la première finit : la demande faite pendant ce temps n'est pas perdue
	contient(t, "une autre suit", e.get("/pistes"), "Vérification en cours")
	retenue <- struct{}{}
	contient(t, "fin", e.attendreFin(), "Dernière vérification à", "0 envoi(s)", "2 mail(s) reçu(s) depuis 4 mois", "pas donné les conversations")
	if n := f.nombre(); n != 2 {
		t.Errorf("%d vérifications, attendu 2", n)
	}
	f.mu.Lock()
	f.pendant, f.err = nil, errors.New("coupure")
	f.mu.Unlock()
	attendre(t, "vérifier", e.post("/mails", nil), http.StatusSeeOther, "/pistes")
	contient(t, "panne", e.attendreFin(), "pas pu être lu")
}

// Sans l'option : aucun suivi, et la page garde l'ancienne consigne.
func TestSansSuivi(t *testing.T) {
	e := nouvelEssai(t, avecPistes(&fauxGmail{}, true))
	e.connecter()
	r := e.get("/pistes")
	contient(t, "consigne", r, "puis marque la candidature « Envoyée »")
	if strings.Contains(r.corps, "Suivi des mails") {
		t.Error("le suivi s'affiche alors qu'il est éteint")
	}
	if r := e.post("/mails", nil); r.statut != http.StatusNotFound {
		t.Errorf("POST /mails sans suivi : %d", r.statut)
	}
}

// V1.11 : une candidature saisie à la main avec une adresse est suivie comme une piste, à partir du jour de sa saisie.
func TestSuiviAdresseSaisie(t *testing.T) {
	e := nouvelEssai(t)
	e.connecter()
	champs := func(entreprise, adresse string) url.Values {
		return url.Values{"entreprise": {entreprise}, "poste": {"Développeur"}, "type": {"alternance"}, "etat": {"a_envoyer"}, "adresse": {adresse}}
	}
	attendre(t, "ajout", e.post("/candidatures", champs("Lumen Studio", " RH@Lumen.fr ")), http.StatusSeeOther, "/candidatures")
	attendre(t, "ajout sans adresse", e.post("/candidatures", champs("Orion Data", "")), http.StatusSeeOther, "/candidatures")
	contient(t, "fiche", e.get(chemin(1)), "<dt>E-mail</dt><dd>rh@lumen.fr</dd>")
	absent(t, "fiche sans adresse", e.get(chemin(2)), "<dt>E-mail</dt>")
	for quoi, r := range map[string]reponse{"créer": e.post("/candidatures", champs("Autre", rh)), "modifier": e.post(chemin(2)+"/modifier", champs("Orion Data", rh)),
		"adresse fausse": e.post(chemin(2)+"/modifier", champs("Orion Data", "rh@lumen.fr, x@y.fr"))} {
		if r.statut != http.StatusUnprocessableEntity || !strings.Contains(r.corps, `class="erreur" role="alert"`) || !strings.Contains(r.corps, `name="adresse"`) {
			t.Errorf("%s : %d", quoi, r.statut)
		}
	}
	// Une piste a déjà son adresse : le formulaire ne la redemande pas.
	piste := e.ajouterSuivie("Kestrel", "100000002", "contact@kestrel.fr")
	absent(t, "modifier une piste", e.get(chemin(piste)+"/modifier"), `name="adresse"`)
	e.base.Supprimer(piste)

	hier, envoi := e.maintenant().Add(-24*time.Hour), e.maintenant().Add(time.Hour)
	f := &fauxReleve{r: brouillons.Releve{Envoyes: map[string][]time.Time{rh: {hier}}}}
	a := e.appSuivie(f)
	if etat := passer(t, a); etat != (etatSuivi{}) || strings.Join(f.demandees, ",") != rh {
		t.Errorf("un envoi d'avant la saisie : %+v, demandé %v", etat, f.demandees)
	}
	f.r.Envoyes[rh] = append(f.r.Envoyes[rh], envoi)
	passer(t, a)
	if cand, _ := e.base.Obtenir(1); cand.Statut != c.Envoyee || cand.EnvoyeeLe != c.JourDe(envoi) {
		t.Errorf("après l'envoi : %+v", cand)
	}
	// « Annuler » tient aussi ici.
	e.avancer(2 * time.Hour)
	attendre(t, "annuler", e.post(chemin(1)+"/annuler", nil), http.StatusSeeOther, chemin(1))
	if etat := passer(t, a); etat != (etatSuivi{}) {
		t.Errorf("passage après l'annulation : %+v", etat)
	}
}
