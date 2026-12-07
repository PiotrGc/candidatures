// Les pièces jointes dans le site (V0.2) : joindre un fichier depuis la fiche, le télécharger, le retirer.
// Utilisé par : serveur.go (les routes /candidatures/{id}/pieces…), pages.go (la fiche et la suppression).
// Les règles (types acceptés, premiers octets, nom aléatoire) sont dans internal/pieces ; ici, on lit la
// requête, on appelle ces règles, et on répond.
package web

import (
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/PiotrGc/candidatures/internal/base"
	"github.com/PiotrGc/candidatures/internal/pieces"
)

// lignePiece : une pièce jointe sur la fiche, déjà mise en forme.
type lignePiece struct{ Sorte, Nom, Taille, URL string }

// lignesPieces met en forme les pièces de la candidature id, et prépare les boutons de sorte du formulaire :
// la première sorte qui manque encore (CV, puis lettre, puis offre) est cochée d'avance, sinon « Autre ».
func lignesPieces(id int64, ps []base.Piece) ([]lignePiece, []choix) {
	deja := map[pieces.Sorte]bool{}
	var lignes []lignePiece
	for _, p := range ps {
		deja[p.Sorte] = true
		lignes = append(lignes, lignePiece{p.Sorte.Libelle(), p.Nom, tailleLisible(p.Taille),
			fmt.Sprintf("/candidatures/%d/pieces/%d", id, p.ID)})
	}
	suivante := pieces.Autre
	for _, s := range []pieces.Sorte{pieces.CV, pieces.Lettre, pieces.Offre} {
		if !deja[s] {
			suivante = s
			break
		}
	}
	var sortes []choix
	for _, s := range pieces.Sortes() {
		sortes = append(sortes, choix{string(s), s.Libelle(), s == suivante})
	}
	return lignes, sortes
}

// tailleLisible : « 830 octets », « 12 Ko », « 1,4 Mo » (unités de 1 024, virgule à la française, la
// décimale tronquée : 1,49 Mo s'affiche « 1,4 Mo »).
func tailleLisible(n int64) string {
	switch {
	case n < 1<<10:
		return fmt.Sprintf("%d octets", n)
	case n < 1<<20:
		return fmt.Sprintf("%d Ko", (n+512)>>10)
	default:
		return fmt.Sprintf("%d,%d Mo", n>>20, (n%(1<<20))*10>>20)
	}
}

// delaiEnvoi : le temps laissé pour recevoir un fichier. Le serveur coupe une requête au bout de 15 s
// (NouveauServeur) ; 10 Mo depuis un téléphone en 4G moyenne peuvent prendre plus. Le délai n'est allongé
// que sur cette route, et seulement pour une session valide (prive passe avant).
const delaiEnvoi = 2 * time.Minute

// joindre : POST /candidatures/{id}/pieces (multipart/form-data), avec « sorte » et « fichier ».
// Le formulaire est lu en flux (MultipartReader) et le fichier gardé en mémoire (10 Mio au plus) : rien
// n'est écrit dans un dossier temporaire, que l'image « scratch » n'a pas. Le fichier n'est rangé sur le
// disque qu'une fois accepté par pieces.Verifier.
func (a *App) joindre(w http.ResponseWriter, r *http.Request) {
	cand, ok := a.charger(w, r)
	if !ok {
		return
	}
	// ResponseController (Go 1.20) : régler les délais de CETTE connexion. Les deux : le délai d'écriture du
	// serveur (30 s) court depuis la fin des en-têtes, il couperait la réponse d'un envoi long (relecture Go).
	allongerDelais(w, delaiEnvoi)

	sorte, nom, contenu, err := lireEnvoi(r)
	var tropGros *http.MaxBytesError
	switch {
	case errors.As(err, &tropGros):
		a.erreur(w, http.StatusRequestEntityTooLarge, "Trop gros", "Ce fichier dépasse 10 Mo. Réduis-le (un PDF exporté en « taille réduite », par exemple), puis réessaie.")
		return
	case err != nil:
		a.erreur(w, http.StatusBadRequest, "Envoi illisible", "Le fichier n'est pas arrivé en entier. Réessaie.")
		return
	}

	s, errSorte := pieces.LireSorte(sorte)
	typ, err := pieces.Verifier(nom, contenu)
	switch {
	case nom == "": // aucun fichier choisi : le navigateur envoie la partie avec un nom vide
		err = errors.New("choisis un fichier à joindre")
	case errSorte != nil:
		err = errors.New("choisis la sorte de pièce : CV, lettre, offre ou autre")
	}
	if err != nil {
		p, errPage := a.pageDeFiche(cand, "", nil)
		if errPage != nil {
			a.erreurInterne(w, errPage)
			return
		}
		p.ErreurPiece = phrase(err)
		a.rendre(w, http.StatusUnprocessableEntity, "fiche", p)
		return
	}

	fichier, err := a.pieces.Ranger(contenu)
	if err != nil {
		a.erreurInterne(w, err)
		return
	}
	piece := base.Piece{Sorte: s, Nom: pieces.NomAffiche(nom), Fichier: fichier, Type: typ, Taille: int64(len(contenu))}
	if _, err := a.base.AjouterPiece(cand.ID, piece); err != nil {
		a.effacerFichiers([]string{fichier}) // pas de fichier sans sa ligne en base
		if errors.Is(err, base.ErrIntrouvable) {
			a.introuvable(w, r) // la candidature a été supprimée entre-temps
		} else {
			a.erreurInterne(w, err)
		}
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/candidatures/%d#pieces", cand.ID), http.StatusSeeOther)
}

// lireEnvoi lit le formulaire d'envoi : la sorte, le nom du fichier donné par le navigateur, et son contenu
// (au plus pieces.TailleMax + 1 octet, pour que Verifier voie le dépassement). Les autres champs sont ignorés.
func lireEnvoi(r *http.Request) (sorte, nom string, contenu []byte, err error) {
	mr, err := r.MultipartReader()
	if err != nil {
		return "", "", nil, err
	}
	for {
		partie, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			return sorte, nom, contenu, nil
		}
		if err != nil {
			return "", "", nil, err
		}
		switch partie.FormName() {
		case "sorte":
			b, err := io.ReadAll(io.LimitReader(partie, 32))
			if err != nil {
				return "", "", nil, err
			}
			sorte = string(b)
		case "fichier":
			nom = partie.FileName()
			if contenu, err = io.ReadAll(io.LimitReader(partie, pieces.TailleMax+1)); err != nil {
				return "", "", nil, err
			}
		}
	}
}

// chargerPiece lit la pièce de l'adresse /candidatures/{id}/pieces/{piece}, qui doit appartenir à cette
// candidature. Rend false si une réponse d'erreur est déjà partie (404, 500).
func (a *App) chargerPiece(w http.ResponseWriter, r *http.Request) (base.Piece, bool) {
	id, ok := a.lireID(w, r)
	if !ok {
		return base.Piece{}, false
	}
	pieceID, err := strconv.ParseInt(r.PathValue("piece"), 10, 64)
	if err != nil || pieceID < 1 {
		a.introuvable(w, r)
		return base.Piece{}, false
	}
	p, err := a.base.Piece(id, pieceID)
	if errors.Is(err, base.ErrIntrouvable) {
		a.introuvable(w, r)
		return p, false
	} else if err != nil {
		a.erreurInterne(w, err)
		return p, false
	}
	return p, true
}

// telecharger : GET /candidatures/{id}/pieces/{piece}. Le fichier part toujours en téléchargement
// (Content-Disposition: attachment), avec le type fixé par l'app : le navigateur ne l'ouvre jamais comme une
// page de l'app, même si son contenu était piégé. nosniff (posé sur toutes les réponses) l'empêche de deviner
// un autre type. Le nom proposé est encodé par mime.FormatMediaType : guillemets et accents ne cassent pas
// l'en-tête (les retours à la ligne ont déjà été retirés par pieces.NomAffiche).
func (a *App) telecharger(w http.ResponseWriter, r *http.Request) {
	p, ok := a.chargerPiece(w, r)
	if !ok {
		return
	}
	f, err := a.pieces.Ouvrir(p.Fichier)
	if errors.Is(err, os.ErrNotExist) {
		log.Printf("pièce n°%d : fichier absent du disque", p.ID)
		a.erreur(w, http.StatusNotFound, "Fichier introuvable", "Ce fichier n'est plus sur le disque. Retire la pièce et joins-la de nouveau.")
		return
	} else if err != nil { // droits, trop de fichiers ouverts… : une panne, pas un fichier absent
		a.erreurInterne(w, fmt.Errorf("pièce n°%d : %w", p.ID, err))
		return
	}
	defer f.Close()
	allongerDelais(w, delaiEnvoi) // 10 Mo vers un téléphone en 4G peuvent dépasser les 30 s du serveur
	disposition := mime.FormatMediaType("attachment", map[string]string{"filename": p.Nom})
	if disposition == "" { // FormatMediaType refuse ce qu'il ne sait pas encoder : un nom neutre à la place
		disposition = `attachment; filename="piece.` + string(p.Type) + `"`
	}
	w.Header().Set("Content-Type", p.Type.ContentType())
	w.Header().Set("Content-Disposition", disposition)
	// ServeContent gère HEAD et Range (une reprise de téléchargement) ; l'heure zéro : pas de Last-Modified.
	http.ServeContent(w, r, "", time.Time{}, f)
}

// pageRetirer : GET /candidatures/{id}/pieces/{piece}/retirer, la confirmation.
func (a *App) pageRetirer(w http.ResponseWriter, r *http.Request) {
	p, ok := a.chargerPiece(w, r)
	if !ok {
		return
	}
	fiche := fmt.Sprintf("/candidatures/%d", p.CandidatureID)
	a.rendre(w, http.StatusOK, "confirmer", pageConfirmer{Titre: "Retirer " + p.Nom, Question: "Retirer " + p.Nom + " ?",
		Explication: "Le fichier sera effacé. Ça ne se défait pas.", Bouton: "Retirer",
		Action: fmt.Sprintf("%s/pieces/%d/retirer", fiche, p.ID), Retour: fiche + "#pieces"})
}

// retirer : POST /candidatures/{id}/pieces/{piece}/retirer. La ligne part de la base, puis le fichier du disque.
func (a *App) retirer(w http.ResponseWriter, r *http.Request) {
	p, ok := a.chargerPiece(w, r)
	if !ok {
		return
	}
	fichier, err := a.base.RetirerPiece(p.CandidatureID, p.ID)
	if errors.Is(err, base.ErrIntrouvable) {
		a.introuvable(w, r) // retirée entre-temps (dans un autre onglet)
		return
	} else if err != nil {
		a.erreurInterne(w, err)
		return
	}
	a.effacerFichiers([]string{fichier})
	http.Redirect(w, r, fmt.Sprintf("/candidatures/%d#pieces", p.CandidatureID), http.StatusSeeOther)
}

// allongerDelais donne à cette connexion d délai de lecture et d + 30 s d'écriture (le temps de répondre
// après la lecture). Une erreur (connexion qui ne sait pas, comme celle d'un test) est notée, sans plus : le
// serveur garde alors ses délais ordinaires.
func allongerDelais(w http.ResponseWriter, d time.Duration) {
	rc := http.NewResponseController(w)
	if err := rc.SetReadDeadline(time.Now().Add(d)); err != nil && !errors.Is(err, http.ErrNotSupported) {
		log.Printf("délai de lecture : %v", err)
	}
	if err := rc.SetWriteDeadline(time.Now().Add(d + 30*time.Second)); err != nil && !errors.Is(err, http.ErrNotSupported) {
		log.Printf("délai d'écriture : %v", err)
	}
}

// effacerFichiers efface des fichiers rangés, une fois leurs lignes parties de la base. Un échec est noté
// dans le journal, sans faire échouer la page : la base n'y fait plus référence, le fichier est seulement
// orphelin (invisible dans l'app).
// shortcut: un fichier orphelin reste sur le disque jusqu'à un nettoyage à la main ; un ménage au démarrage si ça arrive.
func (a *App) effacerFichiers(fichiers []string) {
	for _, f := range fichiers {
		if err := a.pieces.Effacer(f); err != nil {
			log.Printf("effacer la pièce %s : %v", f, err)
		}
	}
}
