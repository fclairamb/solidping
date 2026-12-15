---
sidebar_position: 18
title: Journal d'audit
---

# Journal d'audit

SolidPing enregistre qui a fait quoi, quand, et depuis où — connexions, changements d'adhésion,
tokens d'API et chaque modification de configuration — dans une seule piste append-only limitée à
l'organisation. C'est la réponse aux questions qu'un évaluateur ISO 27001 ou SOC 2 pose, et aux
plus urgentes que vous vous posez à 3 h du matin (« qui a modifié cette politique d'escalade ? »).

Retrouvez-le dans le tableau de bord sous **Organization → Audit**. Il n'est visible que des
**admins et propriétaires** de l'organisation.

## Ce qui est enregistré {#what-is-recorded}

| Catégorie | Événements |
|---|---|
| Authentification | connexion réussie / échouée, déconnexion |
| Identifiants | token d'API, clé d'enrôlement d'agent et grant OAuth/MCP créés / révoqués |
| Adhésion | invitation, adhésion, retrait, changement de rôle |
| Intégrations | créées, mises à jour, supprimées |
| Politiques d'escalade | créées, mises à jour, supprimées |
| Astreintes | créées, mises à jour, supprimées ; overrides ajoutés / retirés (comme une mise à jour du planning) |
| Pages de statut | créées, mises à jour, supprimées |
| Fenêtres de maintenance | créées, mises à jour, supprimées |
| Config as code | apply, avec les compteurs créés/mis à jour/supprimés |
| Organisation | paramètres mis à jour ; export du journal d'audit (`org.audit_log.exported`) |
| Agents de localisation privée | connectés, déconnectés (avec la raison : ping timeout, révoqué, arrêt du serveur, erreur) |
| Contrôles & incidents | les événements de cycle de vie préexistants des contrôles et incidents, et les réinitialisations d'historique (`check.history_reset`, avec les dates demandée et effective) |

Chaque entrée porte l'utilisateur à l'origine de l'action (ou « system » / un token d'API), l'heure,
l'objet concerné et — sauf si vous le désactivez — l'adresse IP du client et le user agent.

Les événements sont enregistrés par le service qui effectue la modification, pas par un journal de
requêtes placé devant lui. Cela signifie qu'une modification faite via l'API, la CLI, le serveur
MCP ou un apply config-as-code est enregistrée de manière identique, et que chaque entrée indique
ce qui a réellement changé plutôt que quelle URL a été appelée.

## Ce qui n'est jamais enregistré {#what-is-never-recorded}

Le journal d'audit est lisible par chaque admin de l'organisation, il est donc conçu en partant du
principe que tout ce qu'il stocke leur est divulgué :

- **Aucun secret.** Les mots de passe, hachages de mots de passe, valeurs de tokens d'API, tokens
  de bot, URL de webhooks, secrets de signature et identifiants de fournisseurs sont retirés
  avant l'écriture d'une entrée.
- **Aucune charge utile de configuration.** Un apply config-as-code enregistre le nom du manifeste
  et combien de contrôles ont été créés, mis à jour et supprimés — jamais le manifeste, qui
  contient régulièrement des références secrètes.
- **Les noms des champs modifiés, pas toujours les valeurs.** Une entrée de mise à jour liste les
  champs qui ont changé, et n'affiche avant → après que pour les valeurs scalaires non sensibles.
  La rotation d'un secret de webhook apparaît comme « le secret a changé », et rien de plus.

Deux autres absences méritent d'être connues, car ce sont des choses que vous pourriez
raisonnablement chercher :

- **Les rafraîchissements de token ne sont pas des entrées.** Lorsqu'une application connectée via
  OAuth (par exemple un client MCP) échange son refresh token contre un nouveau — ce qu'elle fait
  automatiquement, encore et encore, tant que la connexion dure — rien n'est écrit. Vous obtenez
  une entrée quand l'application a **obtenu** l'accès et une quand cet accès a été **révoqué** ;
  les renouvellements de routine entre les deux produiraient des milliers d'entrées par mois et ne
  vous apprendraient rien que le grant n'ait déjà dit.
- **Révoquer un token déjà disparu n'est pas une entrée.** Demander la révocation d'un token
  inconnu ou déjà révoqué réussit silencieusement, volontairement — le point de terminaison
  répond de la même manière dans les deux cas pour que personne ne puisse l'utiliser pour tester
  si un token volé est toujours actif. Écrire une entrée pour cela révélerait exactement ce que ce
  silence protège. Une révocation que vous voyez réellement dans le journal en est une qui a
  vraiment eu lieu.

  Une révocation **incohérente** est différente et **est** enregistrée : si une application
  présente un token appartenant à une autre application, c'est un signal de sécurité, et il
  apparaît comme une entrée « token misuse » nommant les deux applications.

## Connexions échouées {#failed-sign-ins}

Les connexions échouées sont le seul événement qu'un inconnu peut déclencher à volonté, elles
reçoivent donc un traitement particulier — sinon une attaque par bourrage d'identifiants
ensevelirait votre véritable piste d'audit sous son propre bruit :

- Les échecs répétés pour le même compte depuis la même adresse, dans une courte fenêtre, sont
  regroupés en **une seule entrée avec un compteur** (« 47 tentatives entre 09:02 et 09:11 »),
  ce qui est aussi plus lisible que 47 lignes.
- Un plafond horaire par organisation limite le nombre d'entrées de connexion échouée pouvant être
  créées. Le compteur vit dans la mémoire de chaque processus serveur, donc un déploiement
  multi-répliques applique le plafond **par réplique** — toujours une limite stricte, juste N fois
  celle configurée.

Une tentative de connexion qui ne peut être rattachée à aucune organisation n'est pas enregistrée
— il n'existe aucun compartiment partagé dans lequel un inconnu puisse écrire.

## Confidentialité et rétention {#privacy-and-retention}

| Réglage | Variable d'environnement | Défaut |
|---|---|---|
| Capture des adresses IP des clients | `SP_AUDIT_CAPTURE_IP` | `true` |
| Fenêtre de rétention, en jours | `SP_AUDIT_RETENTION_DAYS` | `365` |
| Fenêtre de regroupement des connexions échouées, en minutes | `SP_AUDIT_FAILED_LOGIN_FOLD_WINDOW_MINUTES` | `10` |
| Connexions échouées enregistrées par organisation et par heure | `SP_AUDIT_FAILED_LOGIN_MAX_PER_ORG_PER_HOUR` | `60` |

Définissez `SP_AUDIT_CAPTURE_IP=false` et aucune adresse IP n'est **stockée** du tout — pas
seulement masquée dans l'interface. C'est l'interrupteur pour les déploiements où les adresses des
clients sont des données personnelles que vous préférez ne pas détenir.

Une tâche de nettoyage quotidienne supprime les entrées plus anciennes que la fenêtre de rétention.
Définir `SP_AUDIT_RETENTION_DAYS=0` (ou toute valeur négative) conserve tout indéfiniment, ce qui
est ce que vous voulez sous une mise sous séquestre juridique. Cela fonctionne de la même manière
pour le paramètre système global `audit.retention_days`. Une valeur qui n'est pas un entier est
ignorée avec un avertissement.

## Le lire via l'API {#reading-it-through-the-api}

Le journal d'audit est le point de terminaison des événements de l'organisation :

```bash
curl -H "Authorization: Bearer $TOKEN" \
  'https://solidping.io/api/v1/orgs/acme/events?type=auth,member&since=2026-08-01T00:00:00Z&limit=100'
```

- `type` filtre par catégorie (`auth`, `member`, `integration`, …)
- `eventType` filtre par type exact (`member.role_changed`)
- `actorUserUid` filtre sur les actions d'une seule personne
- `targetType` filtre sur un genre d'objet ; `targetUid` sur un objet exact ; `target` est un
  texte libre (un UID, ou une partie du nom de l'objet)
- `sourceIp` filtre sur une adresse client (admins et propriétaires uniquement)
- `since` / `until` bornent la fenêtre (RFC3339)
- `cursor` parcourt le résultat ; renvoyez `pagination.cursor` tel quel

Les événements d'authentification, les adresses IP et les user agents ne sont renvoyés qu'aux
admins et propriétaires de l'organisation — la même règle que suit le tableau de bord, appliquée
côté serveur.

## Exporter pour un audit {#exporting-for-an-audit}

Les auditeurs veulent habituellement un fichier, pas une API. Sur **Organization → Audit**, le
bouton **Export** télécharge ce que les filtres actuels montrent sous forme de fichier CSV ou
NDJSON. La période est celle sélectionnée sur la page (« All time » exporte les 366 derniers
jours).

Le même export est disponible via l'API, en flux continu afin qu'une année complète ne réside
jamais en mémoire, du plus ancien au plus récent :

```bash
curl -H "Authorization: Bearer $TOKEN" -o audit.csv \
  'https://solidping.io/api/v1/orgs/acme/events/export?format=csv&since=2026-01-01T00:00:00Z&until=2026-12-31T23:59:59Z'
```

- `format=csv` ou `format=ndjson` (ou un en-tête `Accept: text/csv` /
  `application/x-ndjson`) ; les filtres sont ceux de la liste d'événements
- `since` est obligatoire, `until` vaut maintenant par défaut, et la fenêtre ne peut pas dépasser
  366 jours : exportez une période plus longue en plusieurs fichiers
- Colonnes CSV : `time` (UTC, RFC 3339), `event_type`, `category`, `actor_type`,
  `actor_uid`, `actor_name`, `actor_email`, `target_type`, `target_uid`,
  `target_name`, `changed_fields`, `source_ip`, `user_agent`, `event_uid`,
  `incident_uid`, `check_uid`, `payload`. Les cellules qu'un tableur lirait comme une formule
  reçoivent un `'` en tête.
- NDJSON : un événement par ligne, sous la forme de la liste d'événements plus `category`
- `payload` porte les valeurs avant et après uniquement là où le journal les enregistre déjà ;
  la rédaction est inchangée

L'export suit les mêmes règles de visibilité que l'API : les membres qui ne sont ni admins ni
propriétaires ne reçoivent aucun événement d'authentification, adresse IP ni user agent.

Chaque export est lui-même enregistré comme un événement `org.audit_log.exported`, avec qui a
exporté quelle période et quels filtres.

Le journal d'audit est aussi l'un des fichiers du [pack de preuves](./evidence-pack.md).

L'export en flux continu vers un SIEM (webhook ou syslog) n'est pas encore disponible.
