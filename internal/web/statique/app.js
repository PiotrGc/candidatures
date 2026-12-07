// Le seul JavaScript de l'app. Servi sous /statique/app.js (la CSP interdit tout script écrit dans la page).
// Tout marche sans lui : il ajoute deux confort.
//   1. La fenêtre d'ajout ou de modification devient modale : le reste de la page est inerte, le focus
//      reste dedans, Échap la ferme.
//   2. Un formulaire ne part qu'une fois, même après un double clic (pas de candidature en double).
'use strict';

// 1. Le serveur rend la fenêtre avec l'attribut « open » (visible même sans JavaScript, mais pas modale).
// showModal() refuse une fenêtre déjà ouverte : on la ferme d'abord, puis on la rouvre en modale.
const feuille = document.querySelector('dialog[data-feuille]');
if (feuille) {
  feuille.close();
  feuille.showModal();
  // Échap déclenche « cancel » : au lieu de seulement cacher la fenêtre, on revient à la page d'avant
  // (data-retour, une adresse de l'app écrite par le serveur), comme le bouton Annuler.
  feuille.addEventListener('cancel', (evenement) => {
    evenement.preventDefault();
    window.location.assign(feuille.dataset.retour);
  });
  // Le focus va au premier champ (showModal le mettrait sur le bouton Annuler, le premier élément).
  const premier = feuille.querySelector('input:not([type="radio"]):not([type="hidden"])');
  if (premier) premier.focus();
}

// 2. Au premier envoi, le formulaire est marqué ; un second envoi est annulé. On ne désactive pas le
// bouton : un bouton désactivé n'envoie plus sa valeur (le statut choisi, par exemple).
// Revenir sur la page par « Précédent » peut la ressortir du cache du navigateur (bfcache) telle quelle,
// marque comprise : on l'enlève, sinon le formulaire ne partirait plus.
window.addEventListener('pageshow', (evenement) => {
  if (!evenement.persisted) return;
  for (const formulaire of document.querySelectorAll('form[data-envoye]')) delete formulaire.dataset.envoye;
});
for (const formulaire of document.querySelectorAll('form[method="post"]')) {
  formulaire.addEventListener('submit', (evenement) => {
    if (formulaire.dataset.envoye) {
      evenement.preventDefault();
      return;
    }
    formulaire.dataset.envoye = 'oui';
  });
}
