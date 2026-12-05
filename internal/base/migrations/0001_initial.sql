-- Migration n°1 : les candidatures et l'historique de leurs statuts.
-- Lancée une seule fois par base (internal/base/base.go suit le numéro dans PRAGMA user_version).
-- Une migration déjà publiée ne se modifie JAMAIS : un changement de schéma = un nouveau fichier 0002_…sql.
--
-- STRICT : SQLite refuse une valeur du mauvais type (un nombre dans une colonne TEXT, par exemple), au lieu
-- de la convertir sans rien dire. Les CHECK répètent les règles de Valider (internal/candidature) : la base
-- se défend elle-même, même si un jour du code oublie de valider.

CREATE TABLE candidatures (
  id                 INTEGER PRIMARY KEY,
  entreprise         TEXT NOT NULL CHECK (length(trim(entreprise)) BETWEEN 1 AND 200),
  poste              TEXT NOT NULL CHECK (length(trim(poste)) BETWEEN 1 AND 200),
  type               TEXT NOT NULL CHECK (type IN ('stage', 'alternance', 'emploi')),
  lien               TEXT NOT NULL DEFAULT '' CHECK (length(lien) <= 2000),
  lieu               TEXT NOT NULL DEFAULT '' CHECK (length(lieu) <= 200),
  source             TEXT NOT NULL DEFAULT '' CHECK (length(source) <= 200),
  notes              TEXT NOT NULL DEFAULT '' CHECK (length(notes) <= 10000),
  statut             TEXT NOT NULL CHECK (statut IN ('a_envoyer', 'envoyee', 'relancee', 'entretien', 'refus', 'accepte')),
  -- Des jours (AAAA-MM-JJ), pas des instants : voir internal/candidature/jour.go. NULL = pas de date.
  envoyee_le         TEXT CHECK (envoyee_le IS NULL OR envoyee_le GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]'),
  dernier_contact_le TEXT CHECK (dernier_contact_le IS NULL OR dernier_contact_le GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]'),
  -- Des instants en UTC (RFC 3339) : quand la ligne a été créée et modifiée.
  cree_le            TEXT NOT NULL,
  modifie_le         TEXT NOT NULL
) STRICT;

-- Chaque changement de statut, dans l'ordre : de quoi (NULL à la création) vers quoi, et quel jour.
-- ON DELETE CASCADE : supprimer une candidature supprime son historique (il faut PRAGMA foreign_keys = ON).
CREATE TABLE historique (
  id             INTEGER PRIMARY KEY,
  candidature_id INTEGER NOT NULL REFERENCES candidatures (id) ON DELETE CASCADE,
  de             TEXT,
  vers           TEXT NOT NULL,
  le             TEXT NOT NULL CHECK (le GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]'),
  cree_le        TEXT NOT NULL
) STRICT;

CREATE INDEX historique_par_candidature ON historique (candidature_id);
