-- Migration n°5 (V0.4) : les réglages d'apparence. Une seule ligne (id = 1) : l'app n'a qu'un utilisateur,
-- et ses réglages le suivent du PC au téléphone.
-- Le mode et la transparence ont leur CHECK. Le thème et l'accent sont vérifiés par l'app (internal/web,
-- apparence.go) : la liste peut changer d'une version à l'autre sans migration, et un nom qu'elle ne connaît
-- plus revient au défaut à la lecture.
CREATE TABLE reglages (
  id                   INTEGER PRIMARY KEY CHECK (id = 1),
  mode                 TEXT NOT NULL DEFAULT 'appareil' CHECK (mode IN ('appareil', 'sombre', 'clair')),
  theme                TEXT NOT NULL DEFAULT 'nuit' CHECK (length(theme) BETWEEN 1 AND 30),
  accent               TEXT NOT NULL DEFAULT 'bleu' CHECK (length(accent) BETWEEN 1 AND 30),
  transparence_reduite INTEGER NOT NULL DEFAULT 0 CHECK (transparence_reduite IN (0, 1))
) STRICT;

INSERT INTO reglages (id) VALUES (1);
