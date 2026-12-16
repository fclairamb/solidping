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
| Intégrations | créées, mises à jour, supprimées ; flux d'audit activé, mis à jour, désactivé, ignoré, en échec, rétabli (voir [Diffusion vers un SIEM](#streaming-to-a-siem)) |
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

## Diffusion vers un SIEM {#streaming-to-a-siem}

*Depuis la v0.70.*

Un **flux** envoie chaque nouvel événement d'audit de l'organisation à un
destinataire, au fil de l'eau : un SIEM, une chaîne de logs ou n'importe quel
endpoint HTTPS. Il se configure sur une [intégration webhook](../configuration/notifications.md#audit-events) :
ouvrez **Intégrations**, créez ou modifiez un webhook, et activez **Envoyer les
événements d'audit**. Seuls les admins et les propriétaires voient cette option.
**Organisation → Audit** y mène. Une plateforme de logs qui accepte OpenTelemetry reçoit le
même flux par une intégration [OpenTelemetry (logs OTLP)](#opentelemetry-otlp-logs).

- **Au moins une fois, dans l'ordre.** Les événements partent du plus ancien au
  plus récent, et un événement n'est jamais envoyé avant que tous les précédents
  aient été acceptés. Après un crash, un événement peut partir deux fois :
  dédupliquez sur son `uid`.
- **Le flux commence quand vous l'activez.** Un nouveau flux envoie les événements
  enregistrés à partir de ce moment. Pour le passé, utilisez
  l'[export](#exporting-for-an-audit). Désactiver puis réactiver un flux repart de
  la nouvelle heure.
- **Catégories.** Un flux transporte les familles cochées. Un nouveau flux commence
  avec celles de sécurité et de configuration : authentification, adhésion,
  intégrations, politiques d'escalade, astreintes, pages de statut, fenêtres de
  maintenance, équipes, configuration as code, organisation, agents des
  emplacements privés et clés des régions privées. Les familles d'exploitation sont
  décochées tant que vous ne les cochez pas : checks, incidents, publications des
  pages de statut, mises à jour de statut, régions et découverte. Quelle que soit la
  sélection, un flux transporte toujours les événements de sa propre intégration
  (mise à jour, suppression, et les événements `integration.audit_stream.*`
  ci-dessous).
- **Jamais envoyés :** les étapes d'onboarding (`org.activation.*`) et les relevés
  d'usage de l'IA (`check.ai_usage`).
- **Connexions échouées.** Une entrée de [connexion échouée](#failed-sign-ins) voit
  son compteur grandir après son écriture. Le flux la renvoie, avec le même `uid`
  et un `payload.count` plus élevé, tant que sa fenêtre de regroupement est
  ouverte. Gardez le compteur le plus élevé.
- **Pannes.** Quand le destinataire échoue (statut d'erreur, délai dépassé,
  connexion refusée), rien n'est perdu : le flux réessaie le même événement après
  30 secondes, puis 1, 2, 5, 15 et 30 minutes, puis toutes les heures, et respecte
  un `Retry-After`. La page de l'intégration affiche **En échec**, l'erreur et le
  nombre d'événements en attente ; **Réessayer maintenant** relance aussitôt. Tant
  que l'intégration est désactivée, le flux est en pause, et les événements en
  attente partent quand elle est réactivée. La seule limite est la
  [durée de rétention](#privacy-and-retention) : les événements supprimés avant
  d'avoir pu partir sont ignorés, et cet abandon est enregistré.
- **Ignorer.** **Ignorer les événements en attente** fait passer le flux au-delà de
  ce qui attend, quand un arriéré ne vaut plus la peine d'être envoyé. L'abandon est
  enregistré (`integration.audit_stream.skipped`) et c'est le prochain événement que
  reçoit le destinataire.
- **Le dernier mot.** Désactiver un flux, désactiver son intégration ou la supprimer
  est d'abord enregistré, et le flux livre jusqu'à cet événement inclus avant de
  s'arrêter. Celui qui coupe le flux ne peut pas le cacher au destinataire. Si le
  destinataire reste injoignable plus d'une heure, le changement s'applique quand
  même.

| Événement | Quand |
|---|---|
| `integration.audit_stream.enabled` | un flux est activé, avec ses catégories |
| `integration.audit_stream.updated` | ses catégories changent (`categories_added`, `categories_removed`) |
| `integration.audit_stream.disabled` | il est désactivé |
| `integration.audit_stream.skipped` | des événements n'ont pas été livrés : `reason` vaut `admin` (Ignorer, avec `skipped_count`) ou `retention` |
| `integration.audit_stream.failing` | les administrateurs ont été prévenus que le flux est en échec (`reminder` vaut 0 pour le premier avis) |
| `integration.audit_stream.recovered` | la première livraison après cet avis (`outage_seconds`) |

### Quand un flux est en échec depuis une heure {#when-a-stream-has-been-failing-for-an-hour}

Un destinataire qui redémarre ou est redéployé ne mérite pas un e-mail : le flux
réessaie, tout simplement. Une fois en échec depuis **une heure** (la septième
tentative), chaque propriétaire et administrateur de l'organisation reçoit un
e-mail, dans sa langue, et `integration.audit_stream.failing` est enregistré :

| Moment | Ce qui se passe |
|---|---|
| en échec depuis 1 heure | premier e-mail : l'intégration, depuis quand, la dernière erreur et son statut HTTP, le nombre d'événements en attente, et si quelque chose peut être perdu |
| 24 heures plus tard | rappel (« Toujours en échec après … ») |
| tous les 7 jours ensuite | rappel |
| première livraison réussie après un e-mail | e-mail de rétablissement : la durée de la panne, le nombre d'événements livrés en retard, et si certains ont été perdus à cause de la rétention ; `integration.audit_stream.recovered` est enregistré |

Rien n'est perdu tant que la panne dure moins que la
[rétention de l'audit](#privacy-and-retention). Les e-mails ne contiennent jamais
un événement, un en-tête ou la query string de l'URL du destinataire. Un flux en
pause parce que son intégration est désactivée, ou en cours d'arrêt, n'en envoie
aucun, et désactiver un flux met fin à la panne sans e-mail de rétablissement.

Ces avis ne sont pas des incidents : ni escalade d'astreinte, ni message de chat.
Pour être alerté quand votre collecteur tombe, surveillez-le avec un contrôle. Le
destinataire reçoit les deux événements une fois rétabli, quelles que soient les
catégories choisies : le SIEM garde la trace de sa propre période aveugle.

Le corps d'une livraison, ses en-têtes et un exemple de destinataire sont dans la
[documentation des webhooks](../configuration/notifications.md#audit-events).

### OpenTelemetry (logs OTLP) {#opentelemetry-otlp-logs}

*Depuis la v0.70.*

Grafana (Loki), Datadog, Elastic, Splunk, Honeycomb et tout OpenTelemetry Collector
acceptent les logs OTLP. Une intégration **OpenTelemetry (logs OTLP)** y envoie le
flux d'audit sous forme d'enregistrements de logs OpenTelemetry, avec les mêmes
catégories, le même ordre, les mêmes nouvelles tentatives, avis et **Ignorer** qu'un
flux webhook. Ouvrez **Intégrations → Nouvelle**, choisissez-la dans le groupe
**Destinations du journal d'audit**, saisissez l'endpoint et enregistrez : son flux
est actif dès la création, avec les catégories par défaut. Ce n'est pas un canal de
notification : elle n'est jamais proposée pour une vérification, une sévérité ou une
étape d'escalade, et ne peut pas être une intégration par défaut des nouvelles
vérifications.

| Réglage | Rôle |
|---|---|
| URL de l'endpoint (`url`) | L'endpoint des logs, utilisé tel quel (`http` ou `https`). Il se termine en général par `/v1/logs` ; aucun chemin n'est ajouté |
| En-têtes (`headers`, `secretHeaders`) | Envoyés avec chaque requête. Mettez la clé d'API du fournisseur dans un en-tête **secret** : il est stocké chiffré et n'est plus jamais affiché. `Content-Type`, `Content-Encoding`, `Content-Length` et `User-Agent` sont définis par SolidPing et refusés |
| Compression (`compression`) | `gzip` (par défaut) ou `none`, sous **Avancé** |
| Nom du service (`serviceName`) | Le `service.name` des enregistrements, sous **Avancé**. Par défaut `solidping-audit`, pour que les enregistrements d'audit ne se mêlent pas aux logs du serveur |

Les requêtes sont en OTLP/HTTP, encodage protobuf binaire
(`Content-Type: application/x-protobuf`), jusqu'à 100 enregistrements chacune. Ni
gRPC ni l'encodage JSON ne sont proposés. Une réponse `2xx` accepte le lot. Si son
`partial_success` signale des enregistrements rejetés, rien n'est considéré comme
livré : OTLP ne dit pas lequel a été refusé, donc le flux renvoie le lot un
enregistrement à la fois et s'arrête sur celui qui est refusé, jusqu'à ce que le
destinataire soit corrigé ou que vous utilisiez **Ignorer**. Un enregistrement
envoyé deux fois garde le même `solidping.event.uid` : dédupliquez dessus.

**Ressource et scope.** `service.name` est le nom du service ci-dessus et
`service.version` la version de SolidPing. Le scope est `solidping.audit`, avec la
même version.

**Un enregistrement de log par événement :**

| Champ | Valeur |
|---|---|
| `time_unix_nano` | le moment où l'événement a été enregistré (`createdAt`) |
| `observed_time_unix_nano` | le moment de l'envoi |
| `event_name` | `solidping.audit.` + le type d'événement, par exemple `solidping.audit.member.role_changed` |
| `severity_number` / `severity_text` | `WARN` (13) pour `auth.login_failed`, `auth.token_misuse`, `integration.audit_stream.disabled`, `integration.audit_stream.skipped` et `integration.audit_stream.failing` ; `INFO` (9) pour tous les autres |
| `body` | une chaîne : l'événement en JSON compact, exactement l'objet `data` d'une [livraison webhook](../configuration/notifications.md#audit-events) |

**Attributs**, omis quand l'événement n'a pas de valeur pour eux :

| Attribut | Source |
|---|---|
| `solidping.event.uid`, `solidping.event.type`, `solidping.event.category` | `uid`, `eventType`, `category` |
| `solidping.organization.uid`, `solidping.organization.slug` | `organization` |
| `solidping.actor.type` | `actorType` |
| `user.id`, `user.full_name`, `user.email` | `actorUid`, `actorName`, `actorEmail` |
| `client.address`, `user_agent.original` | `sourceIp`, `userAgent` (absents quand l'organisation ne capture pas les IP) |
| `solidping.target.type`, `solidping.target.uid`, `solidping.target.name` | `payload.target_type`, `payload.target_uid`, `payload.target_name` |
| `solidping.changed_fields` | `payload.changed_fields` (un tableau de chaînes) |
| `solidping.incident.uid`, `solidping.check.uid` | `incidentUid`, `checkUid` |
| `solidping.login_failed.count` | `payload.count` d'un `auth.login_failed` (un entier) |

Une [connexion échouée](#failed-sign-ins) dont le compteur augmente est renvoyée en
second enregistrement, avec le même `solidping.event.uid` et un
`solidping.login_failed.count` plus élevé : gardez le plus haut.

#### Exemple : un OpenTelemetry Collector {#example-an-opentelemetry-collector}

Le récepteur `otlp` du Collector accepte l'OTLP/HTTP sur le port 4318, à
`/v1/logs`. Cette configuration affiche chaque enregistrement (`debug`) et les
ajoute à un fichier (`file`, dans la distribution contrib) :

```yaml
receivers:
  otlp:
    protocols:
      http:
        endpoint: 0.0.0.0:4318

exporters:
  debug:
    verbosity: detailed
  file:
    path: /var/log/otel/solidping-audit.jsonl

service:
  pipelines:
    logs:
      receivers: [otlp]
      exporters: [debug, file]
```

Saisissez `https://otel-collector.acme.com:4318/v1/logs` comme endpoint (le nom
public du Collector). Il doit être joignable depuis SolidPing à une adresse
publique : les mêmes [règles sortantes](../configuration/notifications.md) que pour
un webhook s'appliquent.

#### Exemple : Grafana Cloud {#example-grafana-cloud}

La passerelle OTLP de Grafana Cloud reçoit les logs à
`https://otlp-gateway-<region>.grafana.net/otlp/v1/logs` : prenez l'hôte exact dans
la tuile **OpenTelemetry** de votre stack. Cette tuile génère un jeton et la valeur
de l'en-tête `Authorization` (`Basic …`) : ajoutez-la comme en-tête **secret**
nommé `Authorization`. Loki indexe `service.name` comme label `service_name` et
garde les autres attributs en métadonnées structurées, les points devenant des
tirets bas. Pour lister les événements d'audit, puis seulement les avertissements :

```logql
{service_name="solidping-audit"}
{service_name="solidping-audit"} | severity_text="WARN"
```

et un seul type : `{service_name="solidping-audit"} | solidping_event_type="member.role_changed"`.

