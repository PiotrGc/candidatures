// Le parcours de Piotr, de bout en bout, sur PC et sur téléphone, en sombre et en clair : se connecter,
// ajouter une candidature par le bouton « + », l'envoyer, joindre un PDF et le retélécharger, changer
// l'apparence, exporter, supprimer. Toutes les données sont fictives. Aucune erreur dans la console : un
// script ou un style bloqué par la CSP en serait une.
const { test, expect } = require('@playwright/test');
const fs = require('node:fs');

const motDePasse = fs.readFileSync(process.env.SECRET || '/secret', 'utf8').trim();
const pdf = Buffer.from('%PDF-1.7\n% fichier fictif des tests de bout en bout\n%%EOF\n');

let erreurs;
test.beforeEach(async ({ page }) => {
  erreurs = [];
  page.on('console', (m) => m.type() === 'error' && erreurs.push(m.text()));
  page.on('pageerror', (e) => erreurs.push(e.message));
  await page.goto('/connexion');
  await page.getByLabel('Mot de passe').fill(motDePasse);
  await page.getByRole('button', { name: 'Se connecter' }).click();
  await expect(page).toHaveURL(/\/$/);
});
test.afterEach(() => expect(erreurs, 'erreurs dans la console').toEqual([]));

test('ajouter, envoyer, joindre un PDF, supprimer', async ({ page }, info) => {
  const entreprise = `Atelier E2E ${info.project.name}`;
  // Le thème suit l'appareil (réglage par défaut) : sombre ou clair selon le projet.
  const schema = await page.evaluate(() => getComputedStyle(document.documentElement).colorScheme);
  expect(schema).toBe(info.project.use.colorScheme);

  // Le bouton « + » : en haut à droite sur téléphone, dans la barre sur PC.
  const plus = page.getByRole('link', { name: 'Ajouter une candidature' });
  await expect(plus).toBeVisible();
  if (info.project.name.startsWith('telephone')) {
    const boite = await plus.boundingBox();
    expect(boite.y, 'le « + » est en haut de l\'écran').toBeLessThan(100);
  }
  await plus.click();
  const feuille = page.getByRole('dialog');
  await expect(feuille).toBeVisible();
  await feuille.getByLabel('Entreprise').fill(entreprise);
  await feuille.getByLabel('Poste').fill('Développeur Go');
  await feuille.locator('input[name="type"][value="alternance"]').check();
  await feuille.getByRole('button', { name: 'Enregistrer' }).click();

  // La fiche, depuis la liste.
  await page.goto('/candidatures');
  await page.getByRole('link', { name: entreprise }).click();
  await expect(page.getByRole('heading', { level: 1, name: entreprise })).toBeVisible();

  // L'envoi.
  await page.getByRole('button', { name: 'Envoyée', exact: true }).click();
  await expect(page.locator('.etat-fiche .statut')).toHaveText('Envoyée');

  // Le PDF : joint, puis retéléchargé à l'identique.
  await page.locator('input[name="fichier"]').setInputFiles({ name: 'cv-e2e.pdf', mimeType: 'application/pdf', buffer: pdf });
  await page.getByRole('button', { name: 'Joindre', exact: true }).click();
  const lien = page.getByRole('link', { name: 'cv-e2e.pdf (télécharger)' });
  await expect(lien).toBeVisible();
  const [telechargement] = await Promise.all([page.waitForEvent('download'), lien.click()]);
  expect(fs.readFileSync(await telechargement.path())).toEqual(pdf);

  // L'export JSON la contient (V1.3 : dans Réglages, « Tes données »).
  await page.goto('/reglages');
  await page.getByRole('link', { name: /Tes données/ }).click();
  const [exportJSON] = await Promise.all([page.waitForEvent('download'), page.getByRole('link', { name: 'Exporter en JSON' }).click()]);
  const donnees = JSON.parse(fs.readFileSync(await exportJSON.path(), 'utf8'));
  expect(donnees.candidatures.map((c) => c.entreprise)).toContain(entreprise);

  // La suppression, avec sa confirmation.
  await page.goto('/candidatures');
  await page.getByRole('link', { name: entreprise }).click();
  await page.getByRole('link', { name: 'Supprimer' }).click();
  await page.getByRole('button', { name: 'Supprimer' }).click();
  await expect(page.getByRole('link', { name: entreprise })).toHaveCount(0);
});

test('changer l\'apparence, puis revenir au défaut', async ({ page }) => {
  await page.goto('/reglages/apparence');
  await page.locator('input[name="theme"][value="sable"]').check();
  await page.locator('input[name="accent"][value="prune"]').check();
  await page.locator('input[name="transparence"]').check();
  await page.getByRole('button', { name: 'Enregistrer', exact: true }).click();
  const html = page.locator('html');
  await expect(html).toHaveAttribute('data-theme', 'sable');
  await expect(html).toHaveAttribute('data-accent', 'prune');
  await expect(html).toHaveAttribute('data-transparence', 'reduite');
  // Transparence réduite : plus aucun flou nulle part.
  const flous = await page.evaluate(() => [...document.querySelectorAll('*')]
    .filter((e) => getComputedStyle(e).backdropFilter !== 'none').length);
  expect(flous).toBe(0);
  // Retour au défaut, pour les autres projets.
  await page.locator('input[name="theme"][value="nuit"]').check();
  await page.locator('input[name="accent"][value="bleu"]').check();
  await page.locator('input[name="transparence"]').uncheck();
  await page.getByRole('button', { name: 'Enregistrer', exact: true }).click();
  await expect(html).toHaveAttribute('data-theme', 'nuit');
  await expect(html).not.toHaveAttribute('data-transparence', 'reduite');
});

test('les cinq écrans s\'ouvrent sans déborder', async ({ page }) => {
  for (const chemin of ['/', '/candidatures', '/bilan', '/reglages', '/reglages/apparence', '/reglages/mail', '/reglages/donnees', '/reglages/application', '/hors-ligne', '/importer', '/pistes']) {
    await page.goto(chemin);
    await expect(page.locator('h1')).toBeVisible();
    const deborde = await page.evaluate(() => document.documentElement.scrollWidth > window.innerWidth);
    expect(deborde, `${chemin} déborde`).toBe(false);
  }
});
