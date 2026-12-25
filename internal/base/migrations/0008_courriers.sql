-- Migration n°8 (V1.9) : le dernier mail reçu d'une entreprise suivie, trouvé par le suivi automatique
-- (internal/web/suivi.go). Une ligne par candidature au plus. Jamais le texte du mail.
-- Pas dans l'export : le suivi retrouve ces lignes dans Gmail.
CREATE TABLE courriers (
  candidature_id INTEGER PRIMARY KEY REFERENCES candidatures (id) ON DELETE CASCADE,
  -- L'instant d'arrivée (RFC 3339, UTC), et son jour à Paris, qui se compare au dernier contact.
  recu_le        TEXT NOT NULL,
  jour           TEXT NOT NULL CHECK (jour GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]'),
  de             TEXT NOT NULL CHECK (length(de) <= 254),
  objet          TEXT NOT NULL CHECK (length(objet) <= 200),
  -- echec : l'adresse n'existe pas. vu : Piotr a dit que ce mail ne change rien, la relance reprend.
  sorte          TEXT NOT NULL CHECK (sorte IN ('reponse', 'echec', 'vu'))
) STRICT;

-- L'instant où Piotr a annulé un envoi ou une relance (RFC 3339, UTC ; NULL : jamais). Le suivi ignore les envois d'avant :
-- sinon il referait, au passage suivant, ce que Piotr vient d'annuler. Pas dans l'export non plus.
ALTER TABLE pistes ADD COLUMN suivi_apres TEXT;
