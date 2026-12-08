#!/usr/bin/env python3
"""Vérifie les contrastes WCAG de la planche (design/planche.html) et de l'app (internal/web/statique/app.css),
pour les deux thèmes.

Utilisé par : moi, avant de valider la planche, puis à chaque changement de couleur (V0.1, V0.4).
Lance : python3 scripts/contraste.py   → affiche chaque paire, et sort avec le nombre d'échecs.

Les couleurs sont lues dans les tokens du CSS ; aucune n'est recopiée ici. Deux formats :
  - la planche : deux blocs :root[data-theme="sombre"] et :root[data-theme="clair"] ;
  - l'app : chaque token écrit light-dark(CLAIR, SOMBRE), réparti en blocs (V0.4) : un bloc commun (:root),
    un bloc par thème ([data-theme="…"]) et un par accent ([data-accent="…"]). Chaque thème est vérifié
    avec chaque accent, en clair et en sombre : un thème ou un accent qui échoue ne doit pas être proposé.
Le texte posé sur le verre est mesuré sur le PIRE fond qui puisse passer derrière. Le modèle :
  - le verre (rgba) est mélangé à ce qu'il y a derrière ;
  - derrière, il peut y avoir n'importe quelle surface (fond, carte, survol, bouton plein) ;
  - ou du texte dense : flouté sur 24 px, il se mélange à sa carte, on compte 35 % de texte et 65 % de carte.
Sources : formule de luminance et seuils de WCAG 2.2 (https://www.w3.org/TR/WCAG22/#dfn-contrast-ratio).
"""
import pathlib
import re
import sys

RACINE = pathlib.Path(__file__).resolve().parent.parent
PLANCHE = RACINE / "design" / "planche.html"
APP = RACINE / "internal" / "web" / "statique" / "app.css"


def couleur(val):
    """Lit « #RRGGBB » ou « rgba(r, g, b, a) ». Rend (r, g, b, a), ou None pour autre chose."""
    val = val.strip()
    if m := re.fullmatch(r"#([0-9A-Fa-f]{6})", val):
        h = m.group(1)
        return (int(h[0:2], 16), int(h[2:4], 16), int(h[4:6], 16), 1.0)
    if m := re.fullmatch(r"rgba\((\d+),\s*(\d+),\s*(\d+),\s*([\d.]+)\)", val):
        return (int(m[1]), int(m[2]), int(m[3]), float(m[4]))
    return None


def lire_themes(css):
    """Rend {thème: {token: (r, g, b, a)}} depuis les blocs :root[data-theme="…"] (la planche)."""
    themes = {}
    for nom, bloc in re.findall(r':root\[data-theme="(\w+)"\]\s*\{(.*?)\}', css, re.S):
        jetons = {}
        for cle, val in re.findall(r"--([\w-]+):\s*([^;]+);", bloc):
            if (c := couleur(val)) is not None:
                jetons[cle] = c
        themes[nom] = jetons
    return themes


def lire_light_dark(css):
    """Rend {thème: {token: (r, g, b, a)}} depuis les tokens « --nom: light-dark(CLAIR, SOMBRE); » du texte.
    La virgule qui sépare les deux valeurs est celle qui n'est pas entre parenthèses (rgba en a d'autres)."""
    themes = {"clair": {}, "sombre": {}}
    for cle, a, b in re.findall(r"--([\w-]+):\s*light-dark\(((?:[^,()]|\([^)]*\))+),((?:[^,()]|\([^)]*\))+)\);", css):
        ca, cb = couleur(a), couleur(b)
        if ca is None or cb is None:
            raise SystemExit(f"token --{cle} : couleur illisible ({a!r}, {b!r})")
        themes["clair"][cle], themes["sombre"][cle] = ca, cb
    return themes


def lire_combinaisons(css):
    """Rend {« thème + accent »: {clair|sombre: {token: couleur}}} pour l'app (V0.4). Un bloc « sélecteurs {…} »
    qui contient des light-dark est rangé selon ses sélecteurs : [data-theme="x"], [data-accent="y"], ou
    :root seul (commun). Le thème et l'accent par défaut sont écrits « :root, [data-…] » : comptés une fois."""
    css = re.sub(r"/\*.*?\*/", "", css, flags=re.S)  # les commentaires d'abord : ils peuvent contenir « { »
    commun, themes, accents = {}, {}, {}
    for selecteurs, corps in re.findall(r"([^{}]+)\{([^{}]*)\}", css):
        if "light-dark(" not in corps:
            continue
        jetons = lire_light_dark(corps)
        rangé = False
        for sel in (x.strip() for x in selecteurs.split(",")):
            if m := re.fullmatch(r'\[data-theme="(\w+)"\]', sel):
                themes[m[1]] = jetons; rangé = True
            elif m := re.fullmatch(r'\[data-accent="(\w+)"\]', sel):
                accents[m[1]] = jetons; rangé = True
        if not rangé:
            if selecteurs.strip() != ":root":
                raise SystemExit(f"bloc de couleurs inattendu : {selecteurs.strip()!r}")
            commun = jetons
    if not themes or not accents:
        raise SystemExit("app : aucun thème ou aucun accent trouvé")
    combis = {}
    for nt, t in themes.items():
        for na, a in accents.items():
            combis[f"{nt} + {na}"] = {m: {**commun.get(m, {}), **t[m], **a[m]} for m in ("clair", "sombre")}
    return combis


def melanger(dessus, dessous, part=None):
    """Couleur visible de « dessus » (avec son alpha, ou la part donnée) posé sur « dessous » (opaque)."""
    a = dessus[3] if part is None else part
    return tuple(a * dessus[i] + (1 - a) * dessous[i] for i in range(3)) + (1.0,)


def luminance(c):
    def canal(v):
        v /= 255
        return v / 12.92 if v <= 0.04045 else ((v + 0.055) / 1.055) ** 2.4
    r, g, b = (canal(c[i]) for i in range(3))
    return 0.2126 * r + 0.7152 * g + 0.0722 * b


def rapport(a, b):
    la, lb = sorted((luminance(a), luminance(b)), reverse=True)
    return (la + 0.05) / (lb + 0.05)


def verifier(source, themes):
    """Affiche et compte les échecs d'un fichier (la planche ou l'app)."""
    if set(themes) != {"sombre", "clair"} or not all(themes.values()):
        print(f"{source} : thèmes trouvés {sorted(themes)}, attendu sombre et clair")
        return 1
    echecs = 0
    for nom, t in themes.items():
        print(f"== {source}, thème {nom}")
        # Les fonds possibles derrière le verre.
        derriere = {s: t[s] for s in ("fond", "carte", "sureleve", "accent")}
        derriere["texte dense"] = melanger(t["texte"], t["carte"], 0.35)
        # La fenêtre d'ajout (V0.1) : derrière son verre, la page est assombrie par le voile (::backdrop).
        if "voile" in t:
            for k, v in list(derriere.items()):
                derriere[f"voile + {k}"] = melanger(t["voile"], v)
        verres = {f"verre sur {k}": melanger(t["verre"], v) for k, v in derriere.items()}

        # (texte, fond, seuil) : 4,5 pour du texte, 3 pour un élément d'interface (WCAG 1.4.11).
        paires = []
        for fond in ("fond", "carte", "sureleve"):
            for texte in ("texte", "texte-2", "lien"):
                paires.append((texte, fond, t[texte], t[fond], 4.5))
        paires.append(("accent-texte", "accent", t["accent-texte"], t["accent"], 4.5))
        paires.append(("accent (bouton)", "fond", t["accent"], t["fond"], 3.0))
        paires.append(("succes (point)", "sureleve", t["succes"], t["sureleve"], 3.0))
        # Le texte posé sur le verre : chaque fond possible derrière lui, on garde le pire.
        for texte in ("texte", "texte-2", "lien"):
            pire = min(verres.items(), key=lambda kv: rapport(t[texte], kv[1]))
            paires.append((texte, pire[0], t[texte], pire[1], 4.5))

        for texte, fond, c1, c2, seuil in paires:
            r = rapport(c1, c2)
            ok = r >= seuil
            echecs += not ok
            print(f"{'OK   ' if ok else 'ÉCHEC'}  {texte:<16} sur {fond:<32} {r:5.2f}:1  (seuil {seuil})")
    return echecs


def main():
    echecs = verifier("planche", lire_themes(PLANCHE.read_text(encoding="utf-8")))
    for nom, themes in lire_combinaisons(APP.read_text(encoding="utf-8")).items():
        echecs += verifier(f"app {nom}", themes)
    print(f"\n{echecs} échec(s).")
    return echecs


if __name__ == "__main__":
    sys.exit(main())
