// Les tests de bout en bout de l'app (V1.0), avec Playwright : un vrai navigateur, sur l'app lancée depuis son
// image Docker par scripts/e2e.sh. Quatre projets : PC et téléphone, chacun en sombre et en clair.
// Le « téléphone » est Chromium à la taille et avec le tactile d'un iPhone 13 : WebKit (le moteur de Safari)
// refuse le cookie de session (Secure) en HTTP, même sur localhost. Le vrai Safari est testé à la main.
const { defineConfig, devices } = require('@playwright/test');

const iphone = { ...devices['iPhone 13'], browserName: 'chromium', defaultBrowserType: 'chromium' };

module.exports = defineConfig({
  testDir: '.',
  // Un test à la fois : ils partagent une seule app, et la connexion est bloquée après 5 erreurs.
  workers: 1,
  forbidOnly: true,
  retries: 0,
  reporter: [['list']],
  use: {
    baseURL: process.env.BASE || 'http://localhost:8080',
    locale: 'fr-FR',
    timezoneId: 'Europe/Paris',
    trace: 'off',
  },
  projects: [
    { name: 'pc-sombre', use: { ...devices['Desktop Chrome'], viewport: { width: 1280, height: 800 }, colorScheme: 'dark' } },
    { name: 'pc-clair', use: { ...devices['Desktop Chrome'], viewport: { width: 1280, height: 800 }, colorScheme: 'light' } },
    { name: 'telephone-sombre', use: { ...iphone, colorScheme: 'dark' } },
    { name: 'telephone-clair', use: { ...iphone, colorScheme: 'light' } },
  ],
});
