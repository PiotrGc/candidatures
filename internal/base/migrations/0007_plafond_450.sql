-- Migration n°7 (V1.3) : jusqu'à 450 brouillons par jour (choix de Piotr, comme son script). La contrainte
-- de plafond_brouillons (1 à 30) ne se modifie pas en SQLite sans recréer la table : une nouvelle colonne
-- prend sa valeur, et l'ancienne n'est plus lue.
ALTER TABLE reglages ADD COLUMN plafond_jour INTEGER NOT NULL DEFAULT 20 CHECK (plafond_jour BETWEEN 1 AND 450);
UPDATE reglages SET plafond_jour = plafond_brouillons;
