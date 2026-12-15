---
sidebar_position: 6
title: Enregistrer un flux avec Chrome et l'importer
description: Enregistrez un flux de connexion ou de commande dans Chrome DevTools, exportez-le en JSON et importez-le comme contrôle de navigateur JavaScript SolidPing.
---

# Enregistrer un flux avec Chrome et l'importer

Vous n'avez pas besoin d'écrire un contrôle de navigateur à la main. Chrome embarque un
enregistreur qui rejoue les flux localement, et SolidPing transforme son export JSON en
[contrôle de navigateur JavaScript](../javascript-checks.md).

## Enregistrer {#record}

1. Ouvrez la page à surveiller dans Chrome, puis **DevTools > Recorder** (ouvrez les DevTools
   avec `F12`, puis le menu `⋮` > **More tools > Recorder**).
2. **Create a new recording**, nommez-la (le nom devient le nom du contrôle) et déroulez votre
   flux : connexion, recherche, ajout au panier.
3. **End recording**, puis rejouez-la une fois dans Chrome pour vérifier qu'elle est stable.
4. Cliquez sur **Export** et choisissez **JSON**.

## Importer {#import}

Ouvrez **Checks > More actions > Import**, choisissez **Chrome Recorder (exported JSON)**,
collez ou téléversez le fichier, examinez l'aperçu du dry-run et confirmez. Vous pouvez aussi
appeler l'API : `POST /api/v1/orgs/:org/checks/import/convert?source=chrome-recorder`
avec le JSON en corps (ajoutez `dryRun=true` pour un aperçu).

Le flux doit commencer par une étape `navigate` (Chrome en enregistre une quand vous partez
d'un onglet vierge ou saisissez une URL).

## Ce qui est converti {#what-is-converted}

| Étape de l'enregistreur | Script généré |
|---|---|
| `navigate` | `page.goto(url)` |
| `click`, `doubleClick` | `page.click([...selectors])`, les sélecteurs enregistrés sont essayés dans l'ordre |
| `change` | `page.fill(selectors, value)` |
| `keyDown` + `keyUp` | `page.press(last field, key)` |
| `waitForElement` | `page.waitFor`, plus les assertions de nombre, visibilité, attribut et propriété |
| `waitForExpression` | sonde l'expression jusqu'à ce qu'elle soit vraie |
| navigation des `assertedEvents` | après l'étape, l'URL de la page doit correspondre |
| `hover`, `scroll`, `setViewport`, `emulateNetworkConditions`, `close` | un commentaire (aucun effet sur un contrôle) |

Chaque étape est enveloppée dans une `step()` nommée, donc une exécution en échec indique
quelle étape a échoué.

## Mots de passe {#passwords}

Une étape `change` voit sa valeur déplacée vers les **secrets chiffrés** du contrôle
(`RECORDER_SECRET_1`, ...), et le script lit `secrets.RECORDER_SECRET_1`, quand l'une de ces
conditions est vraie :

- l'un de ses sélecteurs ressemble à un champ d'identifiant : il correspond à `password`,
  `pwd`, `pass`, `pin`, `otp`, `secret`, `token`, `api key`, `mot de passe`,
  `passwort` ou `contraseña`, ou porte `type=password` ;
- la valeur ressemble à un identifiant : un jeton `Bearer `, ou une longue chaîne aléatoire
  sans espace.

Les autres valeurs saisies (e-mails, termes de recherche) restent en clair dans le script, et
l'import avertit avec leur nombre (« N typed value(s) stayed in the script ») : déplacez tout
identifiant parmi elles vers `secrets.NAME` avant de confirmer.

## Ce qui n'est pas converti {#what-is-not-converted}

Les étapes qui ne peuvent pas être traduites laissent une ligne `// TODO` et un avertissement,
et le contrôle est créé **en pause** : les étapes dans un iframe, les étapes sur un autre
onglet ou popup, les étapes personnalisées et les types d'étape inconnus. Les sélecteurs qui
traversent un shadow root ou un frame sont ignorés, de même que les boutons de souris non
principaux et les événements de touche isolés (modificateurs).
