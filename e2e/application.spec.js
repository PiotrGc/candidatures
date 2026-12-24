// La version application (V1.8), dans un vrai navigateur : elle peut être installée, et quand le homelab ne répond pas,
// elle montre sa page hors ligne sans avoir gardé une seule candidature. Données fictives.
const { test, expect } = require('@playwright/test');
const fs = require('node:fs');

const motDePasse = fs.readFileSync(process.env.SECRET || '/secret', 'utf8').trim();

test.beforeEach(async ({ page }) => {
  await page.goto('/connexion');
  await page.getByLabel('Mot de passe').fill(motDePasse);
  await page.getByRole('button', { name: 'Se connecter' }).click();
  await expect(page).toHaveURL(/\/$/);
  // Le service worker est installé et tient la page.
  await page.waitForFunction(() => navigator.serviceWorker.controller !== null);
});

test('le navigateur accepte de l\'installer', async ({ page, context }) => {
  const cdp = await context.newCDPSession(page);
  const { installabilityErrors } = await cdp.send('Page.getInstallabilityErrors');
  // Les fenêtres de Playwright sont privées : c'est la seule raison de refus attendue.
  expect(installabilityErrors.map((e) => e.errorId).filter((id) => id !== 'in-incognito')).toEqual([]);
  // La barre du téléphone a la couleur du fond de la page.
  const [barre, fond] = await page.evaluate(() => [document.querySelector('meta[name="theme-color"]').content, getComputedStyle(document.body).backgroundColor]);
  expect(barre).toBe(fond);
});

test('hors ligne : une page claire, rien de privé gardé, puis le retour', async ({ page, context }) => {
  await page.goto('/candidatures');
  await page.goto('/bilan');
  await context.setOffline(true);
  await page.goto('/candidatures');
  await expect(page.getByRole('heading', { name: 'Homelab injoignable' })).toBeVisible();
  // Avec le style de l'app : sans le CSS gardé, le fond serait transparent.
  expect(await page.evaluate(() => getComputedStyle(document.body).backgroundColor)).not.toBe('rgba(0, 0, 0, 0)');

  const gardes = await page.evaluate(async () => {
    const adresses = [];
    for (const nom of await caches.keys()) for (const r of await (await caches.open(nom)).keys()) adresses.push(new URL(r.url).pathname);
    return adresses.sort();
  });
  expect(gardes).toEqual(['/hors-ligne', '/statique/app.css', '/statique/app.js', '/statique/icone.svg']);

  await context.setOffline(false);
  await page.getByRole('link', { name: 'Réessayer' }).click();
  await expect(page).toHaveURL(/\/candidatures$/);
  await expect(page.getByRole('heading', { name: 'Homelab injoignable' })).toHaveCount(0);
});
