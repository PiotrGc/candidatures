-- Migration n°9 (V1.11) : l'adresse e-mail d'une candidature saisie à la main, pour que le suivi des mails la voie aussi
-- (courriers.go). Vide : pas suivie. Une piste garde la sienne dans la table pistes.
ALTER TABLE candidatures ADD COLUMN adresse TEXT NOT NULL DEFAULT ''
  CHECK (adresse = '' OR length(adresse) BETWEEN 6 AND 254 AND adresse LIKE '%_@_%._%');

-- L'instant d'une annulation (migration n°8) concerne maintenant toutes les candidatures, plus seulement les pistes.
ALTER TABLE candidatures ADD COLUMN suivi_apres TEXT;
UPDATE candidatures SET suivi_apres = (SELECT suivi_apres FROM pistes WHERE candidature_id = candidatures.id);
ALTER TABLE pistes DROP COLUMN suivi_apres;
