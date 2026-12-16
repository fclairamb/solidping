---
sidebar_position: 18
title: Journal d'audit
---

# Journal d'audit

SolidPing enregistre qui a fait quoi, quand, et depuis où — connexions, changements d'adhésion,
tokens d'API et chaque modification de configuration — dans une seule piste append-only limitée à
l'organisation. C'est la réponse aux questions qu'un évaluateur ISO 27001 ou SOC 2 pose, et aux
plus urgentes que vous vous posez à 3 h du matin (« qui a modifié cette politique d'escalade ? »).
[Utiliser SolidPing pour ISO 27001 et SOC 2](../guides/iso-27001-soc-2.md) liste les mesures
pour lesquelles il apporte une preuve.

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
| Organisation | paramètres mis à jour ; export du journal d'audit (`org.audit_log.exported`) ; rétention du journal d'audit modifiée (`org.audit_retention.changed`, avec le nombre de jours avant et après) |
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
| Rétention la plus longue qu'une organisation peut choisir, en jours | `SP_AUDIT_RETENTION_MAX_DAYS` | `1095` |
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

### Conserver plus longtemps le journal d'audit de votre organisation {#keeping-your-organizations-audit-log-longer}

*Depuis la v0.70.*

Un propriétaire peut conserver les événements d'audit de son organisation plus longtemps que la
fenêtre du serveur : **Organisation → Paramètres → Rétention du journal d'audit**, ou `PATCH
/api/v1/orgs/:org/settings` avec `auditRetentionDays`. La valeur doit être supérieure à la fenêtre
du serveur et au plus égale au maximum du serveur (`SP_AUDIT_RETENTION_MAX_DAYS`, ou le paramètre
système `audit.retention_max_days`, 1095 jours par défaut ; un maximum inférieur à la fenêtre
signifie que rien ne peut être allongé). `0` revient à la fenêtre du serveur. Les administrateurs
voient la valeur mais ne peuvent pas la modifier, et l'API des paramètres d'organisation ne peut pas
l'atteindre non plus.

- La rétention peut seulement être **allongée** au-delà de la fenêtre du serveur, jamais raccourcie
  en dessous.
- L'allonger ne fait **pas** revenir les événements déjà supprimés : cela arrête seulement les
  suppressions suivantes.
- La raccourcir de nouveau rend les événements plus anciens supprimables au prochain nettoyage
  quotidien, ce qui est irréversible. Le tableau de bord demande une confirmation et affiche la date
  avant laquelle les événements seront supprimés.
- Quand le serveur conserve tout (`SP_AUDIT_RETENTION_DAYS=0`), le réglage n'est pas proposé. Si
  l'opérateur abaisse le maximum plus tard, une valeur enregistrée au-dessus est lue comme le
  maximum.
- Chaque modification est enregistrée comme `org.audit_retention.changed`.

La page Audit indique combien de temps vos événements sont conservés.

**Préparer un audit SOC 2 Type II ou ISO 27001 :** allongez la rétention au début de la fenêtre
d'observation, pas à la fin. Une fenêtre d'observation de douze mois auditée quelques mois plus tard
demande plus que les 365 jours par défaut ; allongée une fois la fenêtre close, les premiers mois
ont déjà disparu. Le [dossier de preuves](./evidence-pack.md) indique la rétention dans son manifeste
et prévient quand une partie de la période a déjà été supprimée.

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

Un collecteur de conformité peut lire le journal d'audit et son export avec un
[jeton de preuves](./evidence-api.md) en lecture seule, qui n'atteint rien d'autre.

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
même flux par une intégration [OpenTelemetry (logs OTLP)](#opentelemetry-otlp-logs), et un
SIEM sur site qui accepte syslog par une intégration [Syslog (TCP / TLS)](#syslog-tcp--tls).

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


### Syslog (TCP / TLS) {#syslog-tcp--tls}

*Depuis la v0.70.*

Les SIEM et piles de logs sur site (Wazuh, Graylog, rsyslog, syslog-ng, QRadar,
ArcSight) acceptent syslog. Une intégration **Syslog (TCP / TLS)** leur écrit le flux
d'audit sous forme de messages RFC 5424, en TLS (RFC 5425) ou en TCP simple, avec les
mêmes catégories, le même ordre, les mêmes nouvelles tentatives, avis et **Ignorer**
qu'un flux webhook. Ouvrez **Intégrations → Nouvelle**, choisissez-la dans le groupe
**Destinations du journal d'audit**, saisissez l'hôte du récepteur et enregistrez :
son flux est actif dès la création, avec les catégories par défaut. Comme les logs
OTLP, ce n'est pas un canal de notification. UDP n'est pas proposé : il ne garantit
pas la livraison.

| Réglage | Signification |
|---|---|
| Hôte (`host`) | Nom d'hôte ou IP du récepteur. Obligatoire. Les mêmes [règles de sortie](../configuration/notifications.md) s'appliquent que pour un webhook |
| Port (`port`) | `6514` en TLS, `514` sans, par défaut |
| Transport (`transport`) | `tls` (par défaut) ou `tcp`. Le TCP simple envoie les événements en clair : réservez-le à un réseau privé |
| Certificat de l'autorité (`caCertificate`) | PEM. S'il est renseigné, il remplace les autorités du système pour cette destination : c'est ainsi qu'on fait confiance à un récepteur au certificat auto-signé ou interne. Il n'existe pas d'option pour ignorer la vérification |
| Certificat et clé du client (`clientCertificate`, `clientKey`) | PEM, pour le TLS mutuel. La clé est stockée chiffrée et n'est plus jamais affichée ; laissez le champ vide pour la garder |
| Nom du serveur (`serverName`) | Le nom vérifié dans le certificat du récepteur, sous **Avancé**. Par défaut : l'hôte |
| Délimitation (`framing`) | `octet-counting` (par défaut, RFC 6587, la seule délimitation que RFC 5425 autorise) ou `newline` (un message par ligne, pour les entrées TCP qui l'attendent), sous **Avancé** |
| Facility (`facility`) | Un nom (`kern`, `auth`, `authpriv`, `local0` à `local7`…) ou un nombre de 0 à 23. Par défaut `logaudit` (13), la facility que RFC 5424 réserve aux journaux d'audit |
| Nom de l'application (`appName`) | L'APP-NAME, par défaut `solidping`. 1 à 48 caractères ASCII imprimables, sans espace |
| Nom d'hôte (`hostname`) | Le HOSTNAME, par défaut l'hôte de l'URL publique du serveur |

Les réglages sont vérifiés à l'enregistrement : un certificat illisible, une clé qui
ne correspond pas à son certificat, un certificat expiré (sa date d'expiration figure
dans le message) ou un réglage TLS avec le TCP simple sont refusés. Le formulaire
montre un aperçu de la ligne que reçoit le récepteur.

**Un message par événement :**

```
<109>1 2026-12-16T09:12:44.512000Z solidping.acme.com solidping - member.role_changed - {"uid":"0b0c6f8e-...","eventType":"member.role_changed",...}
```

| Partie | Valeur |
|---|---|
| PRI | facility × 8 + sévérité. La sévérité est `warning` (4) pour `auth.login_failed`, `auth.token_misuse`, `integration.audit_stream.disabled`, `integration.audit_stream.skipped` et `integration.audit_stream.failing`, `notice` (5) pour tous les autres événements. `<109>` correspond à `logaudit` et `notice` |
| TIMESTAMP | le moment où l'événement a été enregistré (`createdAt`), en UTC, avec six décimales |
| HOSTNAME, APP-NAME | les réglages ci-dessus |
| PROCID, STRUCTURED-DATA | `-` |
| MSGID | le type d'événement, coupé à 32 caractères (le type complet est dans le JSON) |
| MSG | l'événement en JSON compact, exactement l'objet `data` d'une [livraison webhook](../configuration/notifications.md#audit-events), en UTF-8, sur une ligne |

Avec le comptage d'octets, chaque message est précédé de sa longueur en octets et
d'une espace ; avec `newline`, il est suivi d'un saut de ligne. Un événement fait en
général moins de 2 Ko, mais les messages ne sont jamais coupés : augmentez la taille
maximale des messages du récepteur (64 Ko suffisent). Un événement dont le message
dépasserait 32 Ko voit son `payload` remplacé par `{"truncated": true}` ; son `uid`
est conservé, pour le lire en entier [via l'API](#reading-it-through-the-api). Une
[connexion échouée](#failed-sign-ins) dont le compteur augmente est renvoyée dans un
second message, avec le même `uid` et un `payload.count` plus élevé.

**Ce qui est garanti.** Les messages sont écrits dans l'ordre, et rien n'est perdu
tant que le récepteur est injoignable : le flux garde sa position et réessaie, comme
pour un webhook. SolidPing garde une connexion ouverte par flux et vérifie, après
chaque lot, que le récepteur ne l'a pas fermée ; s'il l'a fait, le lot est renvoyé sur
une nouvelle connexion, si bien qu'un message peut arriver deux fois : dédupliquez sur
`uid`. **Ce qui ne l'est pas :** syslog n'a pas d'accusé de réception. Un message écrit
juste avant que le récepteur ne plante peut être perdu sans que SolidPing le sache.
Si vous avez besoin d'une livraison acquittée, utilisez un webhook ou les logs OTLP.

**Envoyer un événement de test**, sur la page de l'intégration, ouvre une nouvelle
connexion, envoie un message `integration.audit_stream.test` et la ferme : cela
valide l'hôte, le port, le TLS et la délimitation. Un échec TLS est affiché tel quel,
par exemple `x509: certificate signed by unknown authority`.

#### Exemple : rsyslog {#example-rsyslog}

L'entrée `imtcp` de rsyslog prend en charge le TLS avec son pilote `gtls` et détecte
seule la délimitation par comptage d'octets. Cette configuration écoute sur 6514 et
écrit chaque événement d'audit, en JSON, sur sa propre ligne d'un fichier :

```
global(
  DefaultNetstreamDriver="gtls"
  DefaultNetstreamDriverCAFile="/etc/rsyslog.d/tls/ca.pem"
  DefaultNetstreamDriverCertFile="/etc/rsyslog.d/tls/server.pem"
  DefaultNetstreamDriverKeyFile="/etc/rsyslog.d/tls/server-key.pem"
  maxMessageSize="64k"
)

module(load="imtcp" StreamDriver.Name="gtls" StreamDriver.Mode="1" StreamDriver.AuthMode="anon")
input(type="imtcp" port="6514" ruleset="solidping")

template(name="solidping-json" type="string" string="%msg%\n")

ruleset(name="solidping") {
  if $app-name == "solidping" then {
    action(type="omfile" file="/var/log/solidping-audit.jsonl" template="solidping-json")
  }
}
```

Si le certificat du serveur est signé par une autorité interne, collez-la dans
**Certificat de l'autorité**. Pour le TLS mutuel, réglez
`StreamDriver.AuthMode="x509/certvalid"` et donnez à SolidPing un certificat client
signé par l'autorité à laquelle rsyslog fait confiance.

#### Exemple : Wazuh {#example-wazuh}

Le manager Wazuh reçoit le syslog en TCP sur sa propre entrée : SolidPing peut donc
lui envoyer le flux directement, sans rsyslog entre les deux. Dans
`/var/ossec/etc/ossec.conf` du manager, ouvrez un `remote` syslog et listez les
adresses autorisées à émettre :

```xml
<remote>
  <connection>syslog</connection>
  <port>514</port>
  <protocol>tcp</protocol>
  <allowed-ips>203.0.113.10</allowed-ips>
</remote>
```

Créez ensuite une destination SolidPing de type **Syslog** avec le manager comme
hôte, le même port, le transport `tcp` et le cadrage `newline` (l'entrée syslog de
Wazuh lit un message par ligne).

**Pas de TLS.** L'entrée syslog de Wazuh n'a pas de TLS : les événements circulent
en clair. N'utilisez le transport `tcp` qu'au sein d'un réseau privé, ou placez
devant le manager un relais qui termine le TLS (stunnel, HAProxy, ou le récepteur
rsyslog ci-dessus, qui retransmet en clair sur la machine locale) et pointez
SolidPing vers ce relais avec le transport `tls`.

Le manager reçoit chaque ligne telle qu'elle est écrite
(`... solidping - member.role_changed - {...}`). Un décodeur dans
`/var/ossec/etc/decoders/local_decoder.xml` reconnaît le nom d'application et le
MSGID, puis confie le corps JSON au décodeur JSON de Wazuh :

```xml
<decoder name="solidping-audit">
  <prematch>solidping - \S+ - \{</prematch>
</decoder>

<decoder name="solidping-audit-json">
  <parent>solidping-audit</parent>
  <prematch offset="after_parent">solidping - \S+ - </prematch>
  <plugin_decoder offset="after_prematch">JSON_Decoder</plugin_decoder>
</decoder>
```

Si vous avez changé le **Nom d'application**, mettez-le dans les deux `prematch`.
Chaque champ de l'événement (`eventType`, `actorEmail`, `sourceIp`, `payload.*`…)
devient alors un champ de l'alerte. Des règles dans
`/var/ossec/etc/rules/local_rules.xml` enregistrent chaque événement d'audit et
font ressortir les connexions échouées et les jetons mal utilisés :

```xml
<group name="solidping,audit,">
  <rule id="100200" level="3">
    <decoded_as>solidping-audit</decoded_as>
    <description>SolidPing audit: $(eventType)</description>
  </rule>
  <rule id="100201" level="8">
    <if_sid>100200</if_sid>
    <field name="eventType">^auth.login_failed$|^auth.token_misuse$</field>
    <description>SolidPing audit: $(eventType) from $(sourceIp)</description>
  </rule>
</group>
```

Redémarrez le manager (`systemctl restart wazuh-manager`) et vérifiez une ligne avec
`/var/ossec/bin/wazuh-logtest`.

### Pour tout le serveur (auto-hébergé) {#for-the-whole-server-self-hosted}

*Depuis la v0.70.*

Les flux ci-dessus appartiennent à une organisation, et ses administrateurs les
configurent. Un opérateur qui fait tourner SolidPing pour de nombreuses
organisations peut aussi envoyer les événements d'audit de **toutes** les
organisations vers un seul collecteur, configuré par variables d'environnement.
Cela couvre toutes les organisations, y compris celles créées plus tard, sans
aucun réglage dans chacune. C'est désactivé par défaut.

Deux destinations, utilisables ensemble et en plus des flux propres aux
organisations (un événement peut alors arriver à la fois dans le SIEM d'une
organisation et dans votre collecteur) :

- **OpenTelemetry**, via la [configuration OpenTelemetry](./observability.md#opentelemetry)
  du serveur : même collecteur, même protocole (`http` ou `grpc`) et même
  réglage `SP_OTEL_INSECURE`.

  | Variable | Défaut | Effet |
  |---|---|---|
  | `SP_OTEL_AUDIT_ENABLED` | `false` | Envoie les événements d'audit comme enregistrements de logs OTLP. Exige `SP_OTEL_ENABLED=true` : sans lui, le serveur refuse de démarrer |
  | `SP_OTEL_AUDIT_CATEGORIES` | l'ensemble par défaut | [Catégories](#streaming-to-a-siem) séparées par des virgules |

  Il n'a pas besoin de `SP_OTEL_LOGS` : on peut exporter les événements d'audit
  sans les logs applicatifs, et inversement. Les enregistrements suivent le
  [format OTLP](#opentelemetry-otlp-logs) de l'intégration, sous le scope
  d'instrumentation `solidping.audit`, avec un `event_name` qui commence par
  `solidping.audit.`, et la ressource du serveur (`service.name = solidping`).
  Filtrez sur l'un ou l'autre pour les distinguer des logs applicatifs.

- **Syslog en TCP ou TLS**, avec le message, le cadrage et la garantie de
  l'[intégration Syslog](#syslog-tcp--tls). Renseigner l'hôte l'active.

  | Variable | Défaut | Effet |
  |---|---|---|
  | `SP_AUDIT_SYSLOG_HOST` | - | Le récepteur. Le renseigner active le flux |
  | `SP_AUDIT_SYSLOG_PORT` | 6514 en TLS, 514 sinon | |
  | `SP_AUDIT_SYSLOG_TRANSPORT` | tls | `tls` ou `tcp` |
  | `SP_AUDIT_SYSLOG_CA_FILE` | racines du système | Fichier PEM des certificats d'autorité |
  | `SP_AUDIT_SYSLOG_CLIENT_CERT_FILE`, `SP_AUDIT_SYSLOG_CLIENT_KEY_FILE` | - | Fichiers PEM, pour le TLS mutuel |
  | `SP_AUDIT_SYSLOG_SERVER_NAME` | l'hôte | Nom vérifié dans le certificat du récepteur |
  | `SP_AUDIT_SYSLOG_FRAMING` | octet-counting | ou `newline` |
  | `SP_AUDIT_SYSLOG_FACILITY` | logaudit | Un nom de facility ou un nombre de 0 à 23 |
  | `SP_AUDIT_SYSLOG_APP_NAME` | solidping | |
  | `SP_AUDIT_SYSLOG_HOSTNAME` | hôte de l'URL de base | |
  | `SP_AUDIT_SYSLOG_CATEGORIES` | l'ensemble par défaut | [Catégories](#streaming-to-a-siem) séparées par des virgules |

  Les certificats sont des fichiers, montés depuis un secret : leur contenu
  n'apparaît jamais dans l'environnement. Ils sont relus à chaque connexion : un
  certificat renouvelé ne demande pas de redémarrage. Le JSON de chaque message
  porte `organization` (`uid`, `slug`) : c'est ainsi que le collecteur distingue
  les organisations. Le collecteur relève de votre configuration, comme le
  serveur SMTP : il est joint directement, sans la
  [politique de sortie](../configuration/egress-policy.md), donc un collecteur sur
  un réseau privé fonctionne.

Une valeur erronée (catégorie inconnue, `SP_OTEL_AUDIT_ENABLED` sans
`SP_OTEL_ENABLED`, transport autre que `tls` ou `tcp`, fichier de certificat
illisible) arrête le serveur au démarrage, avec un message qui nomme la variable.

**Livraison.** C'est le même moteur que pour les flux des organisations : au moins
une fois, dans l'ordre, avec les mêmes reprises. La destination OTLP envoie chaque
lot au collecteur et n'avance qu'une fois l'export réussi : une panne du
collecteur ne fait rien perdre. Un flux démarre à sa première activation, sans
rattrapage, et reprend où il s'était arrêté après un redémarrage ou une mise à
jour. Désactivé, il s'arrête ; réactivé plus tard, il repart de ce moment.
L'activation et la désactivation sont journalisées en `WARN`.

**État.** L'onglet **Flux d'audit** des réglages du serveur (super-admins) montre
chaque flux configuré : son état, le dernier événement livré, le nombre
d'événements en attente, la dernière erreur, et **Réessayer maintenant** tant
qu'il échoue. `GET /api/v1/system/audit-streams` renvoie la même chose.

**En cas d'échec.** Après une heure d'échecs, puis 24 heures plus tard, puis
chaque semaine, et une fois quand il livre de nouveau, les opérateurs abonnés à
**Flux d'audit du serveur en échec** sur la page des
[notifications opérateur](../configuration/operator-notifications.md) du serveur
sont prévenus, par leurs propres canaux. Ils le sont aussi quand des événements
ont été supprimés par la [durée de conservation](#privacy-and-retention) avant
d'avoir pu être livrés. Sans abonné, chaque avis est une ligne `WARN` dans les
logs du serveur.

**Confidentialité.** Cela envoie à votre collecteur les noms des membres, leurs
adresses e-mail et, sauf si `SP_AUDIT_CAPTURE_IP=false`, les adresses IP de toutes
les organisations du serveur.
