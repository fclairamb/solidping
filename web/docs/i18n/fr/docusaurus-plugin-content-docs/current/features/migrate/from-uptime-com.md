---
sidebar_position: 6
title: Migrer depuis Uptime.com
description: Importez vos checks Uptime.com dans SolidPing avec un jeton d'API ou un export JSON collé.
---

# Migrer depuis Uptime.com

*Depuis la v0.74.*

SolidPing convertit vos checks Uptime.com (API REST v1) en checks SolidPing.
Ouvrez **Checks > Plus d'actions > Importer**, choisissez **Uptime.com**, puis :

- collez votre **jeton d'API** (Uptime.com > Settings > API). SolidPing lit vos
  checks une seule fois, page par page, et **ne conserve jamais le jeton** ; ou
- collez le JSON renvoyé par `GET https://uptime.com/api/v1/checks/` (une page,
  un tableau de pages ou un tableau de checks) si vous préférez ne pas confier de jeton :

  ```bash
  curl -s -H "Authorization: Token $UPTIME_TOKEN" \
    'https://uptime.com/api/v1/checks/?page_size=250' > uptime-checks.json
  ```

Vérifiez l'aperçu (dry-run), puis confirmez. Une nouvelle importation met à jour
les mêmes checks sur place (ils portent le label `solidping-managed=uptime-com`).

## Ce qui est converti {#what-is-converted}

| Uptime.com | SolidPing |
|---|---|
| HTTP(S) | check `http` (URL et port, chaîne attendue en texte, regex ou regex inverse, codes de statut attendus, données POST, en-têtes ; les en-têtes qui ressemblent à des identifiants, comme `Authorization`, vont dans le champ chiffré des en-têtes secrets ; le seuil de temps de réponse devient le timeout) |
| DNS | `dns` (type d'enregistrement, serveur DNS, IP ou valeurs attendues) |
| ICMP (ping) | `icmp` |
| TCP, UDP | `tcp` (avec TLS quand le chiffrement est activé), `udp`, avec les chaînes envoyées et attendues |
| SSH | `ssh` |
| SMTP, POP, IMAP | `smtp`, `pop3`, `imap` (chiffrement, bannière attendue) |
| NTP | `ntp` |
| Blacklist | `dnsbl` |
| Certificat SSL | `ssl` (le seuil « jours avant expiration ») |
| WHOIS, RDAP | `domain` (le seuil « jours avant expiration ») |
| Heartbeat, webhook | `heartbeat` (l'URL de ping change : repointez la tâche qui l'appelle) |
| Intervalle, pause, tags, notes | période, état désactivé, labels, description |

## Ce qui n'est pas converti {#what-is-not-converted}

- Les checks API (multi-étapes) et transaction : recréez-les en
  [checks JavaScript ou navigateur](../javascript-checks.md).
- Les checks de groupe : utilisez les [groupes de checks](/features/check-groups) et
  les sections de page de statut.
- Les checks page speed, malware, RUM et cloud status n'ont pas d'équivalent.
- Les identifiants d'authentification basique et les logins de serveur mail ne sont
  **pas** importés (un avertissement les liste) : saisissez-les à nouveau sur le check.
- Les règles de code de statut autres qu'une liste de codes (`200,301`) ou des jokers
  (`2XX`), le réglage de proxy et la chaîne « enregistrement attendu » du WHOIS.
- Les emplacements de sonde, les réglages de tentatives et de sensibilité, les groupes
  de contacts, les escalades, les fenêtres de maintenance et les SLA. Choisissez des
  régions SolidPing sur le check et configurez les [intégrations](/features/incidents)
  après l'import.
