// Le bouton « Recharger » (V1.9), dans un vrai navigateur : le clic recharge vraiment, la page se met à jour toute seule,
// et elle ne prend jamais la main sur Piotr. L'image de test n'a pas de compte Gmail : la préparation en cours est donc
// ajoutée à la vraie page, au passage, avec le même lien que le gabarit (TestPreparationUneSeuleFois le vérifie).
const { test, expect } = require('@playwright/test');
const fs = require('node:fs');

// Le service worker lirait la page lui-même, sans passer par page.route.
test.use({ serviceWorkers: 'block' });

test.setTimeout(15000); // tout est simulé : plus long, c'est un échec

test('« Recharger » pendant une préparation', async ({ page }) => {
  await page.clock.install(); // l'horloge du navigateur avance à la demande : pas d'attente réelle
  await page.goto('/connexion');
  await page.getByLabel('Mot de passe').fill(fs.readFileSync(process.env.SECRET || '/secret', 'utf8').trim());
  await page.getByRole('button', { name: 'Se connecter' }).click();
  await expect(page).toHaveURL(/\/$/);

  let visites = 0;
  let finie = false;
  await page.route('**/pistes', async (route) => {
    const reponse = await route.fetch();
    visites += 1;
    const enCours = `<p id="essai">Visite ${visites}. ${finie ? '' : '<a href="/pistes" data-recharger>Recharger</a>'}</p>`;
    await route.fulfill({ response: reponse, body: (await reponse.text()).replace(/(<h2 id="t-brouillons">.*?<\/h2>)/, `$1${enCours}`) });
  });
  const essai = page.locator('#essai');
  await page.goto('/pistes');
  await expect(essai).toContainText('Visite 1.');

  // Le clic recharge.
  await page.getByRole('link', { name: 'Recharger' }).click();
  await expect(essai).toContainText('Visite 2.');
  // Sans rien faire, la page se recharge au bout de 4 secondes.
  await page.clock.runFor(4100);
  await expect(essai).toContainText('Visite 3.');

  // Piotr choisit un département : la page ne bouge plus, même après avoir quitté le champ.
  const departement = page.locator('input[name="departement"]').nth(2);
  await page.locator('.segments label').nth(2).click();
  await departement.evaluate((e) => e.blur());
  await page.clock.runFor(20000);
  await expect(essai).toContainText('Visite 3.');
  await expect(departement).toBeChecked();

  // Le travail est fini : plus de lien, donc plus de rechargement.
  finie = true;
  await page.getByRole('link', { name: 'Recharger' }).click();
  await expect(essai).toContainText('Visite 4.');
  await page.clock.runFor(20000);
  await expect(essai).toContainText('Visite 4.');
});
