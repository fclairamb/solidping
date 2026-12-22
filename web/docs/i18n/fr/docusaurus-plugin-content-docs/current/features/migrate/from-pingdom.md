---
sidebar_position: 5
title: Migrer depuis Pingdom
description: Importez vos contrôles Pingdom dans SolidPing avec un jeton d'API en lecture seule ou un export JSON collé.
---

# Migrer depuis Pingdom

SolidPing convertit vos contrôles Pingdom (API 3.1) en contrôles SolidPing. Ouvrez
**Checks > More actions > Import**, choisissez **Pingdom**, puis au choix :

- collez un **jeton d'API en lecture seule** (My Pingdom > Settings > Pingdom API >
  Add API token, accès en lecture). SolidPing lit vos contrôles une seule fois et
  **ne stocke jamais le jeton** ; ou
- collez le JSON renvoyé par `GET https://api.pingdom.com/api/3.1/checks?include_tags=true`
  (ou un tableau de réponses `GET /checks/{id}`) si vous préférez ne pas partager de
  jeton.

Passez en revue l'aperçu à sec, puis confirmez. Réimporter met à jour les mêmes
contrôles en place (ils portent le libellé `solidping-managed=pingdom`).

## Exporter le JSON vous-même {#export-the-json-yourself}

```bash
curl -s -H "Authorization: Bearer $PINGDOM_TOKEN" \
  'https://api.pingdom.com/api/3.1/checks?include_tags=true' \
  > pingdom-checks.json
```

L'endpoint de liste omet certains réglages. Pour l'import le plus complet, collez
plutôt un tableau JSON de réponses `GET /api/3.1/checks/{id}`.

Via l'API :

```bash
curl -s -X POST \
  -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' \
  --data-binary @pingdom-checks.json \
  'https://your-instance/api/v1/orgs/myorg/checks/import/convert?source=pingdom&dryRun=true' | jq '.'
```

Retirez `&dryRun=true` pour appliquer. L'endpoint exige un jeton
d'**administrateur d'organisation**.

## Ce qui est converti {#what-is-converted}

| Pingdom | SolidPing |
|---|---|
| HTTP / HTTPS | contrôle `http` (URL, port, texte attendu et interdit, en-têtes de requête, données POST ; les en-têtes ressemblant à des identifiants comme `Authorization` atterrissent dans le champ de headers secrets chiffré) |
| HTTP custom | contrôle `http` sur l'URL, avec un avertissement |
| TCP, UDP | `tcp`, `udp` (chaînes send et expect) |
| Ping | `icmp` |
| DNS | `dns` (IP attendue, serveur de noms) |
| SMTP, POP3, IMAP | `smtp`, `pop3`, `imap` |
| Intervalle, état en pause, tags | période, état désactivé, libellés |
| « Alert after n failures » | période de confirmation de n intervalles |

## Ce qui n'est pas converti {#what-is-not-converted}

- Les contrôles Transaction (TMS) (types « script » et « recording ») sont importés
  comme [contrôles navigateur JavaScript](../javascript-checks.md) : chaque étape
  devient une ligne d'un script généré. Les étapes sans équivalent (`wpm_click_xy`,
  mouvements de souris, fermeture d'onglet, fonctions inconnues) laissent une ligne
  `// TODO` et un avertissement, et le contrôle est créé en pause. Les identifiants
  `basic_auth` vont dans les secrets chiffrés du contrôle, pas dans le script. Une
  valeur de `fill` va aussi dans les secrets chiffrés (`PINGDOM_FILL_1`, ..., lus
  comme `secrets.PINGDOM_FILL_1`) quand le champ ressemble à un champ d'identifiant
  (`password`, `pwd`, `pin`, `otp`, `secret`, `token`, `api key`, `mot de passe`,
  ...) ou que la valeur ressemble à un identifiant (un jeton `Bearer `, une longue
  chaîne aléatoire). Toute autre valeur saisie reste dans le script, et un
  avertissement les comptabilise : déplacez tout identifiant vers `secrets.NAME`
  avant de confirmer. Les régions Pingdom ne sont pas mappées.
- Les identifiants basic-auth ne sont **pas** importés (un avertissement les liste) :
  ressaisissez-les sur le contrôle.
- Les filtres de sondes, contacts d'alerte, intégrations et fenêtres de maintenance.
