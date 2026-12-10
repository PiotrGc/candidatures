-- Migration n°6 (V1.1) : les pistes et le modèle de mail.
--
-- Une piste : une candidature créée par la recherche d'entreprises, avec ce que la recherche a trouvé. Une
-- ligne par candidature (supprimée avec elle). SIREN et adresse UNIQUE : jamais deux pistes pour la même
-- entreprise ni la même boîte.
CREATE TABLE pistes (
  candidature_id INTEGER PRIMARY KEY REFERENCES candidatures (id) ON DELETE CASCADE,
  siren          TEXT NOT NULL UNIQUE CHECK (length(siren) = 9 AND siren NOT GLOB '*[^0-9]*'),
  adresse        TEXT NOT NULL UNIQUE CHECK (length(adresse) BETWEEN 6 AND 254 AND adresse LIKE '%_@_%._%'),
  -- La page où l'adresse a été trouvée, pour que Piotr puisse vérifier.
  page           TEXT NOT NULL CHECK (length(page) <= 2000 AND page LIKE 'https://%'),
  -- Le jour où le brouillon a été rangé dans Gmail (NULL : pas encore). Le plafond du jour se compte là.
  brouillon_le   TEXT CHECK (brouillon_le IS NULL OR brouillon_le GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]')
) STRICT;

CREATE INDEX pistes_par_brouillon ON pistes (brouillon_le);

-- Le modèle de mail et le CV, réglés par Piotr dans l'app. Vides par défaut : son texte n'est JAMAIS dans
-- le dépôt (une migration est publique). Le CV : un fichier rangé comme une pièce jointe (même règle de nom).
ALTER TABLE reglages ADD COLUMN modele_objet TEXT NOT NULL DEFAULT '' CHECK (length(modele_objet) <= 200);
ALTER TABLE reglages ADD COLUMN modele_corps TEXT NOT NULL DEFAULT '' CHECK (length(modele_corps) <= 5000);
ALTER TABLE reglages ADD COLUMN plafond_brouillons INTEGER NOT NULL DEFAULT 20 CHECK (plafond_brouillons BETWEEN 1 AND 30);
ALTER TABLE reglages ADD COLUMN cv_fichier TEXT CHECK (cv_fichier IS NULL OR (length(cv_fichier) = 26 AND cv_fichier NOT GLOB '*[^A-Z2-7]*'));
ALTER TABLE reglages ADD COLUMN cv_nom TEXT NOT NULL DEFAULT '' CHECK (length(cv_nom) <= 200);
