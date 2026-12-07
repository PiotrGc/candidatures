-- Migration n°2 (V0.1) : les sessions de connexion.
-- Une session = un jeton aléatoire, gardé dans un cookie du navigateur. La base n'en garde que l'EMPREINTE
-- (son SHA-256 en hexadécimal) : quelqu'un qui lirait la base, ou une sauvegarde, ne pourrait pas se faire
-- passer pour Piotr avec ce qu'il y trouve. Voir internal/web/connexion.go.

CREATE TABLE sessions (
  -- 64 caractères de 0 à 9 et de a à f : la forme d'un SHA-256. Un jeton en clair est refusé.
  empreinte  TEXT PRIMARY KEY CHECK (length(empreinte) = 64 AND empreinte NOT GLOB '*[^0-9a-f]*'),
  -- Des secondes depuis le 01/01/1970 (temps Unix), en entier : se comparent sans piège de format.
  expire_le  INTEGER NOT NULL,
  cree_le    TEXT NOT NULL
) STRICT;
