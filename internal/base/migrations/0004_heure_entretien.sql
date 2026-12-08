-- Migration n°4 (V0.3) : l'heure d'un entretien. Le jour d'un passage vers « entretien » est celui de
-- l'entretien ; l'heure (« 14:30 ») le complète, pour l'accueil (« mardi 8 décembre, 14 h 30 »).
-- NULL pour tous les autres passages, et pour ceux d'avant cette version.
-- Le CHECK répète candidature.LireHeure : HH:MM sur 24 heures, de 00:00 à 23:59.
ALTER TABLE historique ADD COLUMN heure TEXT
  CHECK (heure IS NULL OR (length(heure) = 5 AND heure GLOB '[0-2][0-9]:[0-5][0-9]' AND heure <= '23:59'));
