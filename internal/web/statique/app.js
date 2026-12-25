// Le seul JavaScript de l'app. Servi sous /statique/app.js (la CSP interdit tout script écrit dans la page).
// Tout marche sans lui : il ajoute six conforts.
//   1. La fenêtre d'ajout ou de modification devient modale : le reste de la page est inerte, le focus
//      reste dedans, Échap la ferme.
//   2. Un formulaire ne part qu'une fois, même après un double clic (pas de candidature en double).
//   3. Un fichier trop gros est refusé avant l'envoi (le serveur le refuserait aussi, mais après 10 Mo).
//   4. Le bouton « Copier » du bilan.
//   5. L'app installée (V1.8) : la page hors ligne, et la barre du téléphone à la couleur du thème.
//   6. Pendant une recherche ou une préparation, la page se met à jour toute seule (V1.9).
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

// 3. Le serveur coupe un envoi de plus de 10 Mo dès qu'il le voit ; le navigateur affiche alors une erreur
// réseau, pas un message. On prévient donc dès le choix du fichier : setCustomValidity bloque l'envoi du
// formulaire avec ce message, à la manière d'un champ obligatoire vide.
for (const champ of document.querySelectorAll('input[type="file"][data-taille-max]')) {
  champ.addEventListener('change', () => {
    const max = Number(champ.dataset.tailleMax);
    const trop = champ.files.length > 0 && champ.files[0].size > max;
    champ.setCustomValidity(trop ? 'Ce fichier dépasse 10 Mo. Réduis-le, puis réessaie.' : '');
    if (trop) champ.reportValidity();
  });
}

// 4. Le bouton « Copier » du bilan : met le Markdown dans le presse-papiers. navigator.clipboard ne marche que
// sur une page sûre (HTTPS, ou localhost) ; sinon, le texte est sélectionné, pour un Ctrl+C à la main.
for (const bouton of document.querySelectorAll('button[data-copier]')) {
  bouton.addEventListener('click', async () => {
    const zone = document.getElementById(bouton.dataset.copier);
    try {
      await navigator.clipboard.writeText(zone.value);
      bouton.textContent = 'Copié';
    } catch {
      zone.select();
      bouton.textContent = 'Texte sélectionné : Ctrl+C';
    }
    setTimeout(() => { bouton.textContent = 'Copier'; }, 2500);
  });
}

// 5. Le service worker (sw.js) montre une page claire quand le homelab ne répond pas. Une panne ici n'empêche rien.
if ('serviceWorker' in navigator) navigator.serviceWorker.register('/sw.js').catch(() => {});

// La barre du haut du téléphone (l'heure, la batterie) prend la couleur de fond de la page. Lue dans le CSS : les
// couleurs des thèmes ne sont écrites qu'à un endroit. En mode automatique, elle suit l'appareil.
const barreSysteme = document.createElement('meta');
barreSysteme.name = 'theme-color';
const colorer = () => { barreSysteme.content = getComputedStyle(document.body).backgroundColor; };
colorer();
document.head.append(barreSysteme);
window.matchMedia('(prefers-color-scheme: dark)').addEventListener('change', colorer);

// 6. Un lien « Recharger » dans la page veut dire qu'un travail est en cours : on recharge toutes les 4 secondes, jusqu'à ce
// que le serveur ne mette plus ce lien. location.reload() garde la position dans la page. On ne recharge pas si l'onglet
// est caché, si Piotr est sur un champ ou un bouton, ou s'il a déjà changé un champ : il perdrait sa place ou sa saisie.
// Une annonce ne s'affiche qu'une fois : on laisse alors 15 secondes pour la lire.
if (document.querySelector('a[data-recharger]')) {
  let saisie = false;
  document.addEventListener('input', () => { saisie = true; });
  setInterval(() => {
    if (!document.hidden && !saisie && document.activeElement === document.body) window.location.reload();
  }, document.querySelector('[data-annonce]') ? 15000 : 4000);
}
