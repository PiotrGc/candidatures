-- Migration n°3 (V0.2) : les pièces jointes. Le fichier lui-même est sur le disque (internal/pieces), sous
-- un nom aléatoire ; la base garde ce nom, le nom d'origine (pour l'affichage), la sorte, le type et la taille.
-- Les CHECK répètent les règles de internal/pieces : la base se défend elle-même.

CREATE TABLE pieces (
  id             INTEGER PRIMARY KEY,
  -- ON DELETE CASCADE : supprimer la candidature supprime ces lignes. Les FICHIERS, eux, sont effacés par
  -- l'app (Supprimer rend leurs noms) : SQLite ne touche pas au disque.
  candidature_id INTEGER NOT NULL REFERENCES candidatures (id) ON DELETE CASCADE,
  sorte          TEXT NOT NULL CHECK (sorte IN ('cv', 'lettre', 'offre', 'autre')),
  nom            TEXT NOT NULL CHECK (length(trim(nom)) BETWEEN 1 AND 200),
  -- Le nom rangé : 26 caractères de A à Z et de 2 à 7, rien d'autre (ni point ni barre : il ne peut pas
  -- sortir du dossier). UNIQUE : deux pièces ne partagent jamais un fichier.
  fichier        TEXT NOT NULL UNIQUE CHECK (length(fichier) = 26 AND fichier NOT GLOB '*[^A-Z2-7]*'),
  type           TEXT NOT NULL CHECK (type IN ('pdf', 'docx', 'odt', 'txt', 'md')),
  taille         INTEGER NOT NULL CHECK (taille BETWEEN 1 AND 10485760),
  cree_le        TEXT NOT NULL
) STRICT;

CREATE INDEX pieces_par_candidature ON pieces (candidature_id);
