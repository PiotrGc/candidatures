// Le service worker (V1.8) : un script que le navigateur garde et place entre l'app installée et le réseau. Il ne sert
// qu'à une chose : quand le homelab est injoignable (PC éteint, pas de réseau, Tailscale coupé), montrer la page
// /hors-ligne au lieu d'une erreur du navigateur.
// Servi sur /sw.js (application.go), qui écrit devant lui « const VERSION = "…" », une empreinte de ce qu'il garde.
//
// AUCUNE candidature n'est gardée sur l'appareil (choix de Piotr) : seulement les adresses de cette liste, toutes
// publiques et sans donnée. Rien d'autre n'entre dans le cache, et les pages privées passent sans être copiées.
'use strict';

const CACHE = `hors-ligne-${VERSION}`;
const GARDES = ['/hors-ligne', '/statique/app.css', '/statique/app.js', '/statique/icone.svg'];

// À l'installation, et à chaque nouvelle version de l'app (VERSION change, donc ce fichier aussi).
self.addEventListener('install', (evenement) => {
  evenement.waitUntil((async () => {
    const cache = await caches.open(CACHE);
    await cache.addAll(GARDES.map((adresse) => new Request(adresse, { cache: 'reload' })));
    await self.skipWaiting(); // la nouvelle version remplace l'ancienne tout de suite
  })());
});

self.addEventListener('activate', (evenement) => {
  evenement.waitUntil((async () => {
    for (const nom of await caches.keys()) if (nom !== CACHE) await caches.delete(nom);
    await self.clients.claim();
  })());
});

self.addEventListener('fetch', (evenement) => {
  const requete = evenement.request;
  // Un formulaire (POST) passe sans être touché : le relayer d'ici pourrait abîmer une pièce jointe.
  if (requete.method !== 'GET') return;
  if (requete.mode === 'navigate') evenement.respondWith(ouvrir(requete));
  else if (GARDES.includes(new URL(requete.url).pathname)) evenement.respondWith(reseauPuisCache(requete));
});

// ouvrir : la page demandée, ou /hors-ligne. 502 à 504 : Caddy ou Tailscale répond, mais pas l'app derrière.
async function ouvrir(requete) {
  try {
    const reponse = await fetch(requete);
    if (reponse.status < 502 || reponse.status > 504) return reponse;
  } catch {
    // Pas de réseau, ou le PC est éteint.
  }
  return (await caches.match('/hors-ligne')) || Response.error();
}

// reseauPuisCache : le style et le script, pour que la page hors ligne ressemble à l'app.
async function reseauPuisCache(requete) {
  try {
    return await fetch(requete);
  } catch {
    return (await caches.match(requete)) || Response.error();
  }
}
