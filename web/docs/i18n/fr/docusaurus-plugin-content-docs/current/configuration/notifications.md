---
sidebar_position: 3
title: Notifications
---

# Configuration des notifications

SolidPing prend en charge plusieurs canaux de notification pour vous alerter
quand des incidents surviennent.

## Canaux pris en charge {#supported-channels}

| Canal | Statut | Configuration |
|---------|--------|---------------|
| [Slack](#slack) | Disponible | Intégration OAuth |
| [Slack (webhook)](#slack-webhook) | Disponible | URL de webhook entrant (unidirectionnel, sans installation d'app) |
| [Teams (bot)](#teams-bot--the-slack-grade-option) | Disponible | Azure Bot / Bot Framework (bidirectionnel) |
| [Teams (webhook)](#teams-webhook--the-zero-infra-option) | Disponible | Webhook Teams Workflow (unidirectionnel) |
| [Discord](#discord) | Disponible | Bot (installation OAuth, bidirectionnel) ou webhook (unidirectionnel) |
| [Email](#email-smtp) | Disponible | SMTP |
| [Webhooks](#webhooks) | Disponible | HTTP POST |
| [Google Chat](#google-chat) | Disponible | Webhook |
| [Mattermost](#mattermost) | Disponible | Webhook |
| [ntfy](#ntfy) | Disponible | Push HTTP |
| [Gotify](#gotify) | Disponible | Push HTTP |
| [WAHA (WhatsApp auto-hébergé)](#waha) | Disponible | API HTTP WhatsApp auto-hébergée (non officiel — risque de bannissement) |
| [MQTT](#mqtt) | Disponible | Broker MQTT (Home Assistant, Node-RED, n8n) |
| [Matrix](#matrix) | Disponible | API Client-Server |
| [Zulip](#zulip) | Disponible | API Bot |
| [PagerDuty](#pagerduty) | Disponible | Events API v2 |
| [Agent IA (A2A)](../features/ai-agent-a2a.md) | Disponible | [Protocole Agent2Agent](../features/ai-agent-a2a.md) |
| [Pushover](#pushover) | Disponible | Intégration API |
| [Web Push](#web-push) | Disponible | Push navigateur (VAPID) |
| [SMS / Voix](./sms.md) | Disponible | [SMS & Voix](./sms.md) (fourni par le serveur par défaut, Twilio par organisation en remplacement) |
| [SMS Factor](#sms-factor) | Disponible | Token API SMS Factor (SMS uniquement) |
| [WhatsApp](./whatsapp.md) | Disponible | [Meta WhatsApp Business Cloud API](./whatsapp.md) (au niveau de l'instance) |
| [Telegram](./telegram.md) | Disponible | [Telegram Bot API](./telegram.md) (bot au niveau de l'instance, gratuit par message) |
| [Telegram (votre propre bot)](#telegram-your-own-bot) | Disponible | Votre propre token de bot @BotFather + chat id (par organisation) |

OpenTelemetry (logs OTLP) et Syslog (TCP / TLS) figurent aussi dans **Intégrations**,
mais ce ne sont pas des canaux de notification : elles diffusent le journal d'audit
vers une plateforme de logs ou un SIEM. Voir
[Journal d'audit → OpenTelemetry (logs OTLP)](../features/audit-log.md#opentelemetry-otlp-logs)
et [Journal d'audit → Syslog (TCP / TLS)](../features/audit-log.md#syslog-tcp--tls).

## Email (SMTP) {#email-smtp}

Configurez les notifications par courriel via SMTP.

### Variables d'environnement {#environment-variables}

```bash
SP_EMAIL_ENABLED=true
SP_EMAIL_HOST=smtp.example.com
SP_EMAIL_PORT=587
SP_EMAIL_USERNAME=noreply@example.com
SP_EMAIL_PASSWORD=your-smtp-password
SP_EMAIL_FROM=noreply@example.com
SP_EMAIL_FROMNAME=SolidPing
SP_EMAIL_AUTHTYPE=login
SP_EMAIL_PROTOCOL=starttls
SP_EMAIL_INSECURESKIPVERIFY=false
SP_EMAIL_MAX_CONCURRENT_SENDS=2
SP_EMAIL_MAX_SENDS_PER_SECOND=3
```

### Fichier de configuration {#configuration-file}

```yaml
email:
  enabled: true
  host: smtp.example.com
  port: 587
  username: noreply@example.com
  password: your-smtp-password
  from: noreply@example.com
  from_name: SolidPing
  auth_type: login
  protocol: starttls
  insecure_skip_verify: false
  max_concurrent_sends: 2
  max_sends_per_second: 3
```

### Régulation des envois {#send-pacing}

Chaque courriel ouvre sa propre connexion SMTP. Beaucoup de relais limitent le
rythme des nouvelles connexions par seconde et par IP distante, et abandonnent
l'excédent sans réponse SMTP (journalisé comme `dial failed: EOF`).

| Réglage | Variable d'env | Défaut | Description |
|---------|-----|---------|-------------|
| `email.max_concurrent_sends` | `SP_EMAIL_MAX_CONCURRENT_SENDS` | `2` | Connexions SMTP ouvertes simultanément, à l'échelle du processus |
| `email.max_sends_per_second` | `SP_EMAIL_MAX_SENDS_PER_SECOND` | `3` | Envois SMTP démarrés par seconde, à l'échelle du processus. `0` = illimité |

`max_concurrent_sends` seul ne plafonne pas le rythme : une connexion refusée
revient immédiatement et l'envoi suivant démarre aussitôt. Réglez
`max_sends_per_second` sous la limite par IP de votre relais. Un envoi qui
devrait attendre plus de quelques secondes son tour retourne dans la file et
s'exécute 10 à 30 secondes plus tard, sans consommer l'une de ses tentatives.

Un courriel qui échoue avec une erreur temporaire (connexion refusée ou
abandonnée, une réponse SMTP 4xx) est réessayé après environ 1, 5, 15, 15 et
30 minutes (avec un jitter de ±20 %), de sorte qu'un relais qui refuse le
courrier jusqu'à environ une heure ne le perd pas. Les alertes d'incident par
courriel reçoivent ce budget d'environ une heure de réessais. Une tentative ne
cible que les destinataires pas encore livrés : ceux déjà servis, ou refusés
de façon permanente (5xx), ne reçoivent plus rien.

Les courriels d'escalade envoyés à des personnes (utilisateurs, plannings
d'astreinte, tous les administrateurs) sont réessayés de la même façon. Un
réessai est abandonné dès que l'incident est acquitté, résolu ou mis en
snooze. Quand le relais refuse à cause de son débit, les autres courriels de
la même étape attendent eux aussi le réessai au lieu d'être envoyés aussitôt.

### Types d'authentification {#auth-types}

`auth_type` (`SP_EMAIL_AUTHTYPE`) accepte ces valeurs :

| Type | Description |
|------|-------------|
| `login` | Authentification LOGIN (défaut, aussi utilisée quand la valeur est vide) |
| `plain` | Authentification PLAIN |
| `cram-md5` | Authentification CRAM-MD5 |
| `noauth` | Pas d'authentification : `username` et `password` sont ignorés |

Toute autre valeur retombe sur `login`.

#### Relais sans authentification {#unauthenticated-relay}

Utilisez `noauth` pour un relais qui accepte le courrier sans authentification,
comme un Postfix local ou un relais qui liste les IP de serveurs SolidPing :

```bash
SP_EMAIL_ENABLED=true
SP_EMAIL_HOST=relay.internal
SP_EMAIL_PORT=25
SP_EMAIL_FROM=noreply@example.com
SP_EMAIL_AUTHTYPE=noauth
SP_EMAIL_PROTOCOL=none
```

### Options de protocole {#protocol-options}

| Protocole | Description |
|----------|-------------|
| `none` | Pas de chiffrement |
| `starttls` | STARTTLS (défaut) |
| `ssl` | SSL/TLS |

### Exemples de fournisseurs {#provider-examples}

#### Gmail {#gmail}

```bash
SP_EMAIL_HOST=smtp.gmail.com
SP_EMAIL_PORT=587
SP_EMAIL_USERNAME=your-email@gmail.com
# Use App Password, not your account password
SP_EMAIL_PASSWORD=your-app-password
SP_EMAIL_AUTHTYPE=login
```

:::note Gmail App Password
Gmail exige un App Password quand la 2FA est activée. Générez-en un sur https://myaccount.google.com/apppasswords
:::

#### SendGrid {#sendgrid}

```bash
SP_EMAIL_HOST=smtp.sendgrid.net
SP_EMAIL_PORT=587
SP_EMAIL_USERNAME=apikey
SP_EMAIL_PASSWORD=your-sendgrid-api-key
SP_EMAIL_AUTHTYPE=login
```

#### Amazon SES {#amazon-ses}

```bash
SP_EMAIL_HOST=email-smtp.us-east-1.amazonaws.com
SP_EMAIL_PORT=587
SP_EMAIL_USERNAME=your-ses-smtp-username
SP_EMAIL_PASSWORD=your-ses-smtp-password
SP_EMAIL_AUTHTYPE=login
```

#### Mailgun {#mailgun}

```bash
SP_EMAIL_HOST=smtp.mailgun.org
SP_EMAIL_PORT=587
SP_EMAIL_USERNAME=postmaster@your-domain.mailgun.org
SP_EMAIL_PASSWORD=your-mailgun-smtp-password
SP_EMAIL_AUTHTYPE=login
```

## Slack {#slack}

L'intégration Slack utilise OAuth pour un accès sécurisé.

### Variables d'environnement {#environment-variables-1}

```bash
SP_SLACK_APP_ID=A0XXXXXXXXX
SP_SLACK_CLIENT_ID=1234567890.1234567890123
SP_SLACK_CLIENT_SECRET=your-client-secret
SP_SLACK_SIGNING_SECRET=your-signing-secret
```

### Fichier de configuration {#configuration-file-1}

```yaml
slack:
  app_id: A0XXXXXXXXX
  client_id: "1234567890.1234567890123"
  client_secret: your-client-secret
  signing_secret: your-signing-secret
```

### Signing secret {#signing-secret}

La manière dont Slack atteint SolidPing décide si le signing secret est
nécessaire :

- **Livraison HTTP** (les Request URLs d'Event Subscriptions, Interactivity et
  Slash Commands pointent vers `/api/v1/integrations/slack/...`) : le signing
  secret est **obligatoire**. SolidPing vérifie la signature de chaque requête
  et rejette toute requête avec `401` tant que `SP_SLACK_SIGNING_SECRET` n'est
  pas défini. Le serveur journalise un avertissement au démarrage quand Slack
  est activé en mode HTTP sans en avoir un.
- **Socket Mode** (`SP_SLACK_SOCKET_MODE_ENABLED=true` avec
  `SP_SLACK_APP_TOKEN`) : le signing secret n'est pas nécessaire. Slack livre
  via le WebSocket ouvert avec le token d'app et n'appelle jamais les
  endpoints HTTP.

Le secret est lu au démarrage du serveur : après l'avoir défini depuis
**Server settings**, redémarrez le serveur.

Les requêtes Slack entrantes sont plafonnées à 1 MiB. Un suivi de slash
command n'est jamais publié que vers une URL de réponse
`https://hooks.slack.com/`.

### Créer une app Slack {#setting-up-a-slack-app}

1. Allez sur https://api.slack.com/apps
2. Cliquez "Create New App" → "From scratch"
3. Nommez-la "SolidPing" et sélectionnez votre workspace
4. Allez dans "OAuth & Permissions" et ajoutez les scopes :
   - `chat:write`
   - `chat:write.public`
   - `channels:read`
   - `im:history` — requis pour la [capture des messages directs](#direct-messages-and-the-support-inbox)
5. Allez dans "Basic Information" pour obtenir vos identifiants
6. Installez l'app dans votre workspace

Les manifestes de référence dans `wiki/slack/` font foi pour la liste des
scopes ; les cinq ci-dessus sont le minimum pour l'alerting plus la capture
des DM.

### Slash commands {#slash-commands}

| Commande | Ce qu'elle fait |
|---|---|
| `/check <url>` | Crée un contrôle HTTP pour l'URL. |
| `/comment [#42] <texte>` | Ajoute un commentaire à la chronologie d'un incident. |

`/comment` est la manière **explicite** d'ajouter un commentaire depuis Slack.
Une slash command ne publie rien de visible dans le canal, donc SolidPing
répond avec une confirmation éphémère puis diffuse le commentaire vers chaque
canal attaché au contrôle en échec — y compris le thread Slack propre de
l'incident, pour que le canal qui l'a tapé le voie toujours.

Le payload de Slack pour une slash command ne contient **pas** `thread_ts`,
donc la commande ne peut pas savoir dans quel thread elle a été tapée.
L'incident est déterminé depuis le canal à la place :

1. Un `#42` explicite l'emporte toujours.
2. Sinon, si le canal a exactement **un** thread d'incident actif, c'est la
   cible.
3. Sinon vous recevez une erreur éphémère listant les candidats — SolidPing ne
   devine jamais à quel incident une note appartient.

### Conduire un incident depuis Slack {#running-an-incident-from-slack}

Une équipe qui vit dans Slack peut déclarer, mettre à jour, résoudre et
rédiger un incident sans ouvrir le tableau de bord :

| Commande | Ce qu'elle fait |
|---|---|
| `/solidping declare [titre]` | Ouvre un formulaire (titre, sévérité, contrôle ou groupe facultatif, description) et déclare un incident. Son message, avec les boutons d'action, est publié dans le canal. |
| `/solidping update [#42] [investigating\|identified\|monitoring] <texte>` | Publie une mise à jour de statut : un commentaire d'incident, plus une mise à jour sur chaque page de statut où l'incident est publié. |
| `/solidping resolve [#42] [note]` | Résout l'incident. |
| `/solidping postmortem [#42]` | Rédige le post-mortem d'un incident résolu à partir de sa chronologie et publie un lien vers lui. |

Les messages d'incident portent aussi un bouton **Post update** et, dès que
quelqu'un a pris en charge l'incident, un bouton **Resolve**. Le raccourci
**Declare an incident** ouvre le même formulaire depuis n'importe où dans
Slack.

Chacune de ces actions, et le bouton **Acknowledge** d'une alerte, agit en tant
que **votre utilisateur SolidPing**, avec votre rôle : liez d'abord votre
compte Slack (Account → Notifications, ajoutez votre utilisateur Slack, ou
demandez à un admin de vous mapper sur le canal Slack), et détenez le rôle
`user` ou au-dessus. Un utilisateur non lié, un membre retiré ou un `viewer`
reçoit un refus privé et rien ne change : une alerte sur laquelle il appuie
Acknowledge continue d'escalader. La chronologie enregistre à la fois votre
utilisateur SolidPing et votre nom Slack, `via slack`.

Un incident déclaré n'est jamais résolu automatiquement par le rétablissement
d'un contrôle : seule une personne le résout. Quand il ne nomme aucun contrôle,
il alerte les canaux par défaut de l'organisation. L'ébauche de post-mortem
laisse Root cause, Impact et Action items à votre charge ; modifiez-la dans
l'onglet **Post-mortem** de la page de l'incident.

### Aperçus de liens {#link-previews}

Quand quelqu'un colle un lien du tableau de bord vers un contrôle ou un
incident dans un workspace connecté à la même organisation, l'app Slack le
déploie en une courte carte :

- **Contrôle** : son état (up, down, degraded, paused, no recent data) et
  depuis combien de temps, puis son type, sa période, sa disponibilité sur les
  dernières 24 heures et la dernière exécution.
- **Incident** : son numéro et son titre, puis s'il est en cours (et pris en
  charge) ou quand il a été résolu et combien de temps il a duré.

Slack récupère cela via l'app, pas comme un visiteur anonyme, donc rien ne
devient public. Un lien vers une autre organisation, ou un lien qui ne résout
pas, garde l'aperçu générique « SolidPing Link ».

### Capture des réponses de thread (`comment_ingestion`) {#capturing-thread-replies-comment_ingestion}

Chaque intégration Slack a un interrupteur **« Capture every thread reply as a
comment »** sur sa page d'édition, stocké comme `comment_ingestion` :

| Valeur | Comportement |
|---|---|
| `explicit` (**défaut**) | Seul `/comment` crée un commentaire d'incident. Les échanges de triage dans le thread — « on déjeune ? », « qui est d'astreinte ? » — restent des échanges. |
| `all` | Chaque réponse humaine dans un thread d'incident suivi est enregistrée dans la chronologie de l'incident. |

Une intégration créée avant que ce réglage n'existe ne porte aucune valeur et
est donc traitée comme `explicit`, pour qu'aucun workspace ne sur-capture après
une mise à niveau. Les messages écrits par des bots (y compris les réponses de
thread de SolidPing lui-même) ne sont jamais ingérés, dans les deux modes.

### Messages directs et boîte de réception de support {#direct-messages-and-the-support-inbox}

Un message direct au bot SolidPing est capturé dans la
[boîte de réception de support](../features/support-inbox.md) de l'instance
au lieu d'être abandonné. Les messages de canal et les mentions `@SolidPing`
ne sont pas concernés — seul `channel_type: "im"` est capturé.

:::warning Les workspaces existants doivent réinstaller l'app

Cela exige le scope de bot `im:history`, et **Slack n'accorde pas de nouveaux
scopes à une installation existante**. Chaque workspace qui s'est connecté
avant que SolidPing ne le demande conserve son ancien grant, et Slack ne nous
livre tout simplement jamais `message.im` — si bien que les DM vers le bot ne
vont nulle part et que la boîte paraît vide plutôt que cassée.

Réinstaller l'app est tout le correctif, et cela ne change rien d'autre à
l'intégration. SolidPing expose l'état à trois endroits pour qu'il ne doive pas
être découvert dans un silence :

- la page d'édition de l'intégration affiche une bannière **"Direct messages
  are not being captured"** avec un bouton **Reinstall Slack app** ;
- le serveur journalise un avertissement au boot nommant combien de workspaces
  doivent encore une réinstallation ;
- la jauge `solidping_support_dm_unavailable{channel="slack"}` rapporte le même
  nombre pour l'alerting.

Discord n'exige aucune étape équivalente : son support des DM est un gateway
intent, pas un scope accordé par l'utilisateur.

:::

### Format des notifications {#notification-format}

Les notifications Slack incluent :
- le nom du service et son URL
- le changement de statut (Up → Down, Down → Up)
- les détails de l'erreur (pour les échecs)
- un lien direct vers le contrôle dans SolidPing

## Slack (webhook) {#slack-webhook}

Si vous ne pouvez pas installer l'app Slack (auto-hébergé sans app Slack, ou
pas d'admin de workspace pour l'approuver), ajoutez une intégration
**Slack (webhook)**. C'est un type distinct de l'intégration `slack` OAuth, et
une organisation peut utiliser les deux.

1. Dans Slack, créez un [incoming webhook](https://api.slack.com/messaging/webhooks)
   et choisissez le canal.
2. Dans SolidPing, allez dans **Intégrations** → **Nouvelle** → **Slack (webhook)**.
3. Collez l'URL (`https://hooks.slack.com/services/...`) dans **Webhook URL**
   et enregistrez.

L'URL doit être sur `hooks.slack.com`. Les autres hôtes, `http://` et les
adresses privées sont rejetés à l'enregistrement.

Chaque événement (créé, résolu, escaladé, rouvert, commentaire, pris en
charge, pris en charge retiré) est publié comme un message autonome qui porte
la référence de l'incident (`#42`). Les nouvelles organisations reçoivent
`slack-webhook` dans leurs sévérités `default` et `critical`. Les organisations
existantes gardent leurs sévérités actuelles, ajoutez-le donc vous-même.

Ce qu'il ne peut pas faire par rapport à l'app Slack :

- pas de threads (un webhook ne renvoie pas d'identifiant de message, les mises
  à jour ne sont donc pas regroupées sous l'alerte)
- pas de boutons Acknowledge / Escalate
- pas de slash commands (`/check`, `/comment`)
- pas de capture des réponses de thread en commentaires d'incident
- pas de mentions d'astreinte (les ids d'utilisateur Slack ne sont connus que
  de l'app)

## Microsoft Teams {#microsoft-teams}

Il existe **deux** intégrations Teams, et elles sont indépendantes — choisissez
l'une ou l'autre, ou utilisez les deux :

| Type d'intégration | Ce qu'elle fait | Ce qu'elle exige |
|---|---|---|
| `msteams` | Unidirectionnelle : publie des Adaptive Cards dans un canal | Une URL Teams Workflow. Aucune configuration serveur, fonctionne derrière un pare-feu. |
| `msteams-bot` | Bidirectionnelle : alertes **plus** commandes `@SolidPing`, et cartes d'incident qui se mettent à jour sur place | Une app Entra ID + un Azure Bot, et un **endpoint HTTPS publiquement joignable**. |

### Teams (webhook) — l'option sans infrastructure {#teams-webhook--the-zero-infra-option}

1. Dans Teams, ouvrez **Workflows** → "Post to a channel when a webhook request is
   received"
2. Terminez l'assistant et copiez l'URL de workflow qu'il vous donne
3. Collez-la dans une intégration `msteams` dans SolidPing

Le connecteur Office 365 historique « Incoming Webhook » est retiré par
Microsoft et ne fonctionnera pas.

### Teams (bot) — l'option de niveau Slack {#teams-bot--the-slack-grade-option}

:::warning Endpoint HTTPS public requis
Le Bot Framework n'a **pas d'équivalent du Socket Mode** : les serveurs de
Microsoft poussent les activités vers votre instance, ils ne composent jamais
depuis elle. Votre instance SolidPing doit donc être joignable depuis
l'Internet public en HTTPS à :

```
https://<your-base-url>/api/v1/integrations/msteams/messages
```

Une instance auto-hébergée derrière un pare-feu ou sur un réseau privé **ne
peut pas utiliser le bot Teams**. Utilisez plutôt l'intégration webhook
`msteams` — elle ne fait que des requêtes sortantes.
:::

#### 1. Enregistrer l'app Entra et l'Azure Bot {#1-register-the-entra-app-and-azure-bot}

1. Dans le [portail Azure](https://portal.azure.com), créez une ressource
   **Azure Bot** (multi-tenant pour un déploiement partagé, single-tenant pour
   le vôtre).
2. Notez le **Microsoft App ID** et créez un **client secret**.
3. Définissez le **messaging endpoint** du bot sur
   `https://<your-base-url>/api/v1/integrations/msteams/messages`.
4. Activez le canal **Microsoft Teams** sur le bot.

#### 2. Configurer SolidPing {#2-configure-solidping}

```bash
SP_MSTEAMS_ENABLED=true
SP_MSTEAMS_APP_ID=00000000-0000-0000-0000-000000000000
SP_MSTEAMS_APP_SECRET=your-client-secret
# Optional: restrict inbound activities to a single Microsoft 365 tenant.
SP_MSTEAMS_TENANT_ID=11111111-1111-1111-1111-111111111111
```

```yaml
msteams:
  enabled: true
  app_id: 00000000-0000-0000-0000-000000000000
  app_secret: your-client-secret
  tenant_id: ""   # empty = multi-tenant
```

`msteams.enabled` vaut par défaut **false** — le bot reste éteint tant que vous
ne l'activez pas, précisément à cause de l'exigence d'endpoint public
ci-dessus.

#### 3. Installer l'app dans Teams et lier votre tenant {#3-install-the-app-in-teams-and-link-your-tenant}

1. Dans SolidPing, créez une intégration **Teams (bot)** et ouvrez-la.
2. Cliquez **Download Teams app package** — le zip est généré avec l'app ID et
   l'URL de votre instance déjà renseignés, rien ne doit être modifié.
3. Dans Teams : **Apps → Manage your apps → Upload a custom app**, choisissez
   le zip, et ajoutez SolidPing à une équipe.
4. De retour dans SolidPing, cliquez **Connect Microsoft Teams**. Vous recevez
   un code de liaison à usage unique.
5. Dans un canal Teams auquel le bot a été ajouté, envoyez :

   ```
   @SolidPing link ABCDE-FGHIJ
   ```

   Le bot confirme dans le canal, et l'intégration est connectée.

Chaque canal auquel vous ajoutez le bot devient une destination de notification
sélectionnable ; le premier devient le défaut.

:::note Pourquoi un code de liaison plutôt qu'un champ d'ID de tenant
Un ID de tenant Microsoft 365 est un identifiant semi-public, pas un secret,
donc simplement en saisir un dans un formulaire ne prouve rien — n'importe qui
pourrait revendiquer n'importe quel tenant, puis recevoir les noms de canaux de
ce tenant et publier dans ses canaux. Bot Framework n'a pas de redirection
OAuth qui pourrait porter votre organisation SolidPing à travers l'installation
comme le fait celui de Slack, donc le code de liaison comble ce vide :
SolidPing l'émet à un admin connecté d'une organisation, et il ne peut être
racheté que depuis un vrai message signé par Microsoft. Citer le code en retour
est ce qui prouve que les deux parties sont le même acteur.

Le code est à usage unique et expire après 30 minutes. Un tenant ne peut être
lié qu'à exactement une organisation SolidPing. La commande doit être lancée
dans un canal d'équipe, pas dans une conversation privée, pour que le lien soit
visible par votre équipe.
:::

:::caution Qui peut lancer la commande de liaison
Le code de liaison prouve que celui qui le rachète détient un code émis à un
admin SolidPing connecté — il ne prouve **pas** que la personne qui le rachète
est un owner de l'équipe Teams. Le Bot Connector de Microsoft ne dit pas à un
bot le rôle de l'expéditeur, et le déterminer exigerait des permissions
Microsoft Graph et un consentement admin que cette intégration ne demande pas
délibérément. En pratique, cela signifie que **tout membre d'une équipe à
laquelle le bot a été ajouté pourrait racheter un code divulgué**.

Traitez un code de liaison comme un mot de passe : générez-le quand vous êtes
prêt à l'utiliser, collez-le une fois, et laissez-le expirer sinon.

Si un tenant finit lié à la mauvaise organisation, l'admin du tenant lui-même
peut se rétablir sans le support SolidPing : **retirez l'app SolidPing du
tenant dans Teams**, puis réinstallez-la et reliez à nouveau avec un code de la
bonne organisation. La désinstallation libère la revendication du tenant —
c'est le seul levier que la partie qui contrôle réellement le tenant détient
toujours. (Un admin de l'organisation porteuse peut aussi simplement supprimer
l'intégration.)
:::

Publier sur le store Teams est hors périmètre — le téléversement d'app
personnalisée (« sideloading ») est la voie prise en charge, ce que votre admin
Teams devra peut-être autoriser dans le centre d'administration Teams.

#### Ce que le bot peut faire {#what-the-bot-can-do}

- Publie une Adaptive Card quand un incident s'ouvre, **met cette même carte à
  jour** quand l'incident escalade ou se résout, et répond dessous pour qu'un
  canal montre un incident comme une conversation groupée.
- Répond aux commandes `@SolidPing` dans un canal :
  - `@SolidPing help`
  - `@SolidPing checks list`
  - `@SolidPing results -check <slug>`
  - `@SolidPing incidents list [-check <slug>]`
  - `@SolidPing link <code>` — lie ce tenant Microsoft 365 à une organisation
    SolidPing (voir l'étape 5 ci-dessus)
- Refuse les commandes qui modifient l'organisation (`checks add`, `checks rm`,
  `config default-channel`) avec un renvoi vers le tableau de bord. N'importe
  qui dans le tenant peut écrire au bot, et SolidPing ne sait pas encore quel
  utilisateur SolidPing est un expéditeur Teams, donc il ne peut pas appliquer
  votre rôle : ajoutez et retirez les contrôles, et choisissez le canal par
  défaut, dans le tableau de bord.
- Cesse le routage quand l'app est retirée du tenant, et reprend à la
  réinstallation sans perdre le câblage de notification de l'organisation.

Les messages directs à périmètre personnel ne sont pas encore pris en charge.

#### Sécurité {#security}

Chaque activité entrante est authentifiée avant quoi que ce soit. Le JWT du
Bot Connector est vérifié contre le JWKS publié de Microsoft, et l'émetteur,
l'audience (votre app ID), l'algorithme de signature, la fenêtre de validité et
la liaison `serviceurl` sont tous vérifiés — la vérification `serviceurl` est
obligatoire, de sorte qu'un token capturé ne peut pas être rejoué avec un corps
différent pour rediriger les appels sortants de SolidPing.

Le token Connector-to-Bot de Microsoft ne porte aucune revendication de tenant,
donc l'identité du tenant vient du corps de l'activité — qui est digne de foi
précisément parce que la requête qui le porte a passé cette vérification de
signature. La possession d'un tenant est une autre question, et c'est ce que le
code de liaison établit. Quand `msteams.tenant_id` est défini, les activités de
tout autre tenant sont rejetées.

Les destinations de notification sont tenues au même standard. Un ID de
conversation Teams est découvrable (il apparaît dans les URL « Get link to
channel »), donc SolidPing n'accepte une destination que si le bot y a réellement
été ajouté — appliqué au moment où le canal est choisi dans le tableau de bord,
au moment où un override par contrôle est défini, et à nouveau à l'envoi.
Nommer un ID de conversation que vous connaissez ne suffit pas pour que
SolidPing y publie.

#### Limitations connues {#known-limitations}

- **Les bots à identité managée ne sont pas pris en charge.** Les tokens
  sortants sont forgés avec un client secret, contre l'endpoint multi-tenant
  par défaut ou l'endpoint de votre propre tenant quand `msteams.tenant_id`
  est défini. Un bot enregistré avec une identité managée assignée par
  l'utilisateur obtient son token depuis l'endpoint de métadonnées d'instance
  à la place, ce qui est un modèle d'identifiants différent.
- **La publication sur le store Teams est hors périmètre** — téléversement
  d'app personnalisée uniquement.
- **La commande de liaison ne peut pas vérifier que l'expéditeur est un owner
  d'équipe** — voir la caution ci-dessus pour le raisonnement et le chemin de
  rétablissement.

## Discord {#discord}

Discord se présente sous deux formes, et une organisation peut utiliser l'une
ou l'autre.

| | Bot | Webhook |
|---|---|---|
| Mise en place | Installer le bot SolidPing dans votre serveur | Coller une URL de webhook |
| Alertes | Rich embed | Rich embed |
| Un thread par incident | Oui | Non — chaque événement est un nouveau post |
| Resolve modifie le message original | Oui | Non |
| Bouton Acknowledge | Oui | Non |
| Mentions @ d'astreinte | Oui | Non |
| Message direct à une personne | Oui | Non |
| Commandes slash + mention | Oui | Non |
| Réponses de thread → commentaires d'incident | Oui (exige le Gateway) | Non |
| Exige une configuration au niveau de l'instance | Oui | Non |

Le bot est le mode recommandé quand l'instance en a un. Le mode webhook n'a
besoin d'aucune application Discord, donc c'est ce qu'utilise une instance sans
bot Discord, et une intégration créée avant que le bot n'existe continue de
fonctionner sans migration.

Le mode qu'utilise une intégration est décidé à l'envoi :

- une destination bot (serveur et canal, ou un message direct) est définie : le
  bot ;
- sinon une URL de webhook est définie : le webhook ;
- sinon le test et chaque alerte échouent avec « This Discord integration has
  no destination. Install the bot or add a webhook URL. ».

### Configurer le bot (admins d'organisation) {#setting-up-the-bot-organization-admins}

1. Ouvrez l'intégration Discord dans SolidPing et appuyez **Install Discord bot**.
2. Approuvez l'installation pour votre serveur dans Discord.
3. De retour dans SolidPing, choisissez le canal vers lequel les alertes doivent
   partir.
4. Facultativement, activez **Mention the on-call person** et **Capture every
   thread reply as a comment**.

SolidPing ne demande que les permissions qu'il utilise : View Channel, Send
Messages, Embed Links, Read Message History, Create Public Threads, Send
Messages in Threads et Manage Threads. Manage Threads est ce qui permet à
SolidPing de rouvrir un thread auto-archivé par Discord, pour que la notice
« resolved » d'un long incident atterrisse encore dans le thread propre de
l'incident au lieu de disparaître.

### Messages directs à une personne {#direct-messages-to-one-person}

Discord peut alerter un individu, pas seulement un canal. Il existe deux choses
distinctes portant le même nom, configurées à des endroits différents :

| | Contact DM personnel | Destination DM |
|---|---|---|
| Qui le configure | Le membre, sous **Account → Notifications** | Un admin d'organisation, sur l'intégration Discord |
| Ce que c'est | Une route de notification que la politique d'escalade alerte | Une destination de canal qui se trouve être un DM |
| Ce qui arrive | Seuls les incidents qui alertent *vous* | Chaque alerte que l'intégration envoie |
| Exige une intégration Discord d'organisation | Non | Oui |

#### Connecter votre propre Discord (membres) {#connecting-your-own-discord-members}

Sous **Account → Notifications**, la ligne Discord propose l'une de deux
choses :

- **Connect Discord** — vous vous êtes déjà connecté avec Discord, donc
  SolidPing connaît déjà votre compte et le lie en un clic ;
- **Link Discord** — ce n'est pas le cas, donc il vous envoie chez Discord une
  fois puis vous ramène.

Il n'existe délibérément **aucun champ où taper un id d'utilisateur Discord**,
et l'API en rejette un. Un id d'utilisateur Discord est public — n'importe qui
peut copier celui d'un inconnu depuis un client Discord en deux clics — donc
accepter un id saisi permettrait à tout utilisateur de pointer nos DM
d'incident vers le compte de quelqu'un d'autre, indéfiniment, sans rien qui
indique à cette personne d'où viennent les messages. Les deux chemins de
liaison sont des liaisons attestées par Discord lui-même, voilà pourquoi
aucun n'a besoin d'un code de vérification.

Un contact DM passe par le bot de **l'instance**, comme Telegram, donc il n'a
besoin d'aucune intégration Discord dans votre organisation. Il exige que
l'instance ait un bot configuré — la ligne est simplement absente sinon.

Les alertes qui arrivent en DM portent le même bouton **Acknowledge** qu'une
alerte de canal, et l'appuyer prend en charge l'incident exactement comme dans
un canal. Seule une personne dont le compte Discord est connecté à un membre de
l'organisation de cet incident peut le faire.

#### Router les alertes d'un contrôle vers une personne (admins) {#routing-a-checks-alerts-to-one-person-admins}

Sur une intégration Discord avec bot installé, le sélecteur de destination a
des onglets **Channel** et **Direct message**. L'onglet DM liste les membres de
l'organisation dont SolidPing peut déjà résoudre le compte Discord — un mapping
d'admin, un contact Discord personnel, ou une connexion Discord. Ce n'est **pas**
la liste des membres du serveur : la lire exige le intent privilégié
`GUILD_MEMBERS`, et cela nous dirait qui est dans le serveur sans nous dire à
quel compte SolidPing chacun correspond.

Une destination DM se comporte comme une destination de canal avec deux
différences, toutes deux imposées par Discord : un DM ne peut pas héberger un
thread, donc les suivis sont publiés comme messages simples qui renvoient à
l'original au lieu de s'enchaîner dessous ; et la mention d'astreinte est
omise, parce qu'un DM n'a déjà qu'exactement un lecteur.

#### Quand Discord refuse un DM {#when-discord-refuses-a-dm}

Discord ne permet pas à un bot d'envoyer un DM à quelqu'un qui a désactivé les
messages directs des membres du serveur, qui l'a bloqué, ou qui ne partage
aucun serveur avec lui. Ce n'est pas quelque chose qu'un opérateur peut
contourner par configuration — c'est le réglage de confidentialité du
destinataire lui-même.

**Utilisez le bouton Test pour le savoir.** Sur **Account → Notifications**, il
rapporte le refus en toutes lettres (« open your DMs for server members, or
join the server the bot is in ») plutôt qu'un échec générique, et l'onglet DM
le rapporte au moment du choix plutôt que pendant votre premier vrai incident.

Quand un refus survient pendant un vrai déclenchement, SolidPing le traite
comme *cette route ne peut pas être utilisée* et passe à la route de
notification suivante du membre. Ce n'est pas compté comme une livraison et
n'est pas rapporté comme une panne.

### Configuration au niveau de l'instance (opérateurs) {#instance-level-configuration-operators}

Le bot est une seule application Discord par instance SolidPing. Configurez-le
sous **Server → Discord** :

| Réglage | Variable d'env | Objectif |
|---|---|---|
| Enabled | `SP_DISCORD_ENABLED` | Interrupteur principal : rien de Discord (routes de connexion, bot) n'est monté sans lui |
| Client ID | `SP_DISCORD_CLIENT_ID` | Identifie l'application pendant l'installation |
| Client secret | `SP_DISCORD_CLIENT_SECRET` | Complète l'échange de tokens d'installation |
| Bot token | `SP_DISCORD_BOT_TOKEN` | Authentifie chaque appel sortant |
| Public key | `SP_DISCORD_PUBLIC_KEY` | Vérifie les requêtes d'interaction signées de Discord |
| Gateway enabled | `SP_DISCORD_GATEWAY_ENABLED` | Active le WebSocket entrant |

#### Configuration de l'application Discord {#discord-application-setup}

Créez l'application sur le [Discord Developer Portal](https://discord.com/developers/applications),
puis remplissez ces pages dans l'ordre où le portail les affiche. **Server →
Discord** et **Server → Authentication** dans le tableau de bord affichent les
URL exactes ci-dessous pour votre instance, chacune avec un bouton de copie.
`{SP_BASE_URL}` est l'adresse publique de votre instance.

1. **OAuth2 → Redirects** : ajoutez **les deux** URI. La connexion et
   l'installation du bot sont deux flux différents sur la même application, et
   chacun exige sa propre entrée. N'en enregistrer qu'un seul fait échouer
   l'autre avec le « Invalid OAuth2 redirect_uri » de Discord.
   - `{SP_BASE_URL}/api/v1/auth/discord/callback` (Sign in with Discord)
   - `{SP_BASE_URL}/api/v1/integrations/discord/oauth` (Install Discord bot)
2. **Installation** : scopes `bot`, `applications.commands` et `identify`.
   Permissions du bot : View Channels, Send Messages, Embed Links, Read Message
   History, Manage Threads, Create Public Threads, Send Messages in Threads.
3. **General Information → Interactions Endpoint URL** :
   `{SP_BASE_URL}/api/v1/integrations/discord/interactions`. Enregistrez-le
   **après** avoir défini `SP_DISCORD_PUBLIC_KEY` : Discord sonde l'URL à
   l'enregistrement et la rejette si SolidPing ne peut pas encore vérifier les
   signatures. Cette étape est facultative quand le Gateway est activé : sans
   URL d'endpoint, Discord livre les pressions de boutons et slash commands via
   le Gateway à la place, ce qui n'exige aucun accès entrant.
4. **Bot → Privileged Gateway Intents** : activez **Message Content Intent** si
   vous activez le Gateway.

Si `SP_BASE_URL` vaut toujours `http://localhost:4000`, Discord redirige le
navigateur vers localhost. Définissez-le à l'adresse sur laquelle les
utilisateurs atteignent SolidPing. Le tableau de bord avertit à ce sujet à côté
des URL.

`SP_DISCORD_REDIRECT_URL` n'existe plus. Les deux URI se déduisent de
`SP_BASE_URL`, et définir la variable ne fait que journaliser un avertissement
au démarrage.

Trois choses valent la peine d'être comprises avant d'activer le bot :

- **Le bot exige les quatre valeurs, et il échoue fermé sans elles.** La
  *connexion* Discord fonctionne sur le client id et le secret seuls, il est
  donc tout à fait possible d'avoir la connexion fonctionnelle et aucun bot.
  Quand le token de bot ou la clé publique manque, SolidPing ne monte pas les
  routes d'installation et le tableau de bord n'offre pas le bouton
  d'installation — le canal n'est simplement pas proposé, plutôt que de
  déboucher sur un cul-de-sac côté Discord. Un avertissement nommant les
  variables manquantes est journalisé au boot.

- **La clé publique n'est pas facultative.** Discord sonde l'endpoint
  d'interactions avec des signatures délibérément invalides et le **désactive**
  si ces sondes ne sont pas rejetées. Sans clé publique configurée, SolidPing
  rejette toute interaction plutôt que de s'y fier — donc les boutons et slash
  commands ne font rien tant que la clé n'est pas définie.
- **Le Gateway exige le intent privilégié `MESSAGE_CONTENT`.** Les boutons et
  slash commands arrivent en HTTPS quand une URL d'Interactions Endpoint est
  définie, et via le Gateway sinon. Discord n'a pas d'abonnement HTTP aux
  événements pour les messages ordinaires — tout ce qu'un humain *tape* (une
  réponse de thread qui devrait devenir un commentaire d'incident, un
  `@SolidPing checks list`) n'arrive que via le Gateway. Activez le intent sous
  **Bot → Privileged Gateway Intents** dans le Discord Developer Portal.
  Discord l'accorde librement tant que votre application est dans moins de 100
  serveurs et exige une revue au-delà, donc demandez-le tôt si vous comptez
  croître. Sans le intent, le bot se connecte et paraît sain, mais chaque
  message arrive avec un contenu vide et il ignore silencieusement tout.

Les notes complètes de configuration opérateur vivent dans
`wiki/discord/README.md` dans le dépôt SolidPing.

### Commandes {#commands}

Disponibles comme slash commands (`/solidping …`) et comme mentions du bot
(`@SolidPing …`) :

| Commande | Ce qu'elle fait |
|---|---|
| `checks list` | Liste les contrôles surveillés |
| `checks add <url>` | Commence à surveiller une URL |
| `checks rm <slug>` | Cesse de surveiller un contrôle |
| `incidents list [check]` | Incidents récents |
| `comment [#N] <texte>` | Ajoute une note à un incident — dans un thread d'incident le numéro est facultatif |
| `config default-channel #channel` | Change où partent les alertes |
| `help` | Référence des commandes |

`checks add`, `checks rm` et `comment` agissent en tant que **votre utilisateur
SolidPing**, avec votre rôle : connectez d'abord votre compte Discord (Account
→ Notifications, ou connectez-vous avec Discord), et détenez le rôle `user` ou
au-dessus. `config default-channel` exige le rôle `admin`. Tout autre personne
dans le serveur, un utilisateur non lié, un membre retiré ou un `viewer`,
reçoit un refus privé et rien ne change. `checks list`, `incidents list` et
`help` restent ouverts à tout le monde dans le serveur. Le journal d'audit
enregistre à la fois votre utilisateur SolidPing et votre compte Discord.

### Configurer un webhook à la place {#setting-up-a-webhook-instead}

Utilisez un webhook quand cette instance n'a pas de bot Discord configuré (pas
de `SP_DISCORD_BOT_TOKEN`), ou quand vous ne voulez que des alertes
unidirectionnelles dans un canal.

1. Dans votre serveur Discord, allez dans Server Settings → Integrations
2. Cliquez "Webhooks" → "New Webhook"
3. Nommez-le "SolidPing" et sélectionnez le canal
4. Copiez l'URL du webhook
5. Ajoutez l'URL du webhook dans les réglages de l'intégration SolidPing

Format de l'URL de webhook :

```
https://discord.com/api/webhooks/{webhook.id}/{webhook.token}
```

Seules les URL de webhook Discord sont acceptées à l'enregistrement :
`https://discord.com/api/webhooks/…` ou `https://discordapp.com/api/webhooks/…`
(et leurs variantes `canary.` / `ptb.`). Tout le reste est rejeté avec une
erreur de validation.

## Google Chat {#google-chat}

Les notifications Google Chat utilisent des webhooks entrants.

### Configurer les webhooks Google Chat {#setting-up-google-chat-webhooks}

1. Dans Google Chat, ouvrez l'espace où vous voulez les notifications
2. Cliquez le nom de l'espace → "Apps & integrations" → "Manage webhooks"
3. Cliquez "Add webhook", nommez-le "SolidPing", et copiez l'URL
4. Ajoutez l'URL du webhook dans les réglages de l'intégration SolidPing

## Mattermost {#mattermost}

Les notifications Mattermost utilisent des webhooks entrants, comme Slack.

### Configurer les webhooks Mattermost {#setting-up-mattermost-webhooks}

1. Dans Mattermost, allez dans Main Menu → Integrations → Incoming Webhooks
2. Cliquez "Add Incoming Webhook"
3. Sélectionnez le canal et remplissez les détails
4. Copiez l'URL du webhook
5. Ajoutez l'URL du webhook dans les réglages de l'intégration SolidPing

### Mattermost Blocks {#mattermost-blocks}

Mattermost v11.10 et plus récent peut rendre les **Mattermost Blocks**, le
format de carte structuré qui remplace les pièces jointes de messages
historiques. Activez **Use Mattermost Blocks** dans les réglages de
l'intégration pour envoyer :

- une carte avec le nom du contrôle lié à sa page du tableau de bord ;
- des boutons pour **Acknowledge** et **Open incident** ;
- un lien cliquable vers l'incident.

Les Mattermost Blocks sont contrôlés par le feature flag `MmBlocksEnabled`,
activé par défaut. La carte exige Mattermost v11.10+ et un client web, desktop
ou mobile récent. Si le flag est éteint ou le client plus ancien, la carte n'est
pas rendue, laissez donc cette option éteinte sur un serveur qui ne peut pas
afficher les Blocks.

Acknowledge est un callback serveur à serveur : le serveur Mattermost doit
pouvoir atteindre le `SP_BASE_URL` public de SolidPing.

Prendre en charge un incident depuis Mattermost enregistre le nom d'utilisateur
Mattermost sur l'événement d'incident. Les comptes Mattermost ne sont pas
mappés aux utilisateurs SolidPing, donc l'attribution est une identité de chat
plutôt qu'un compte du tableau de bord. La connexion dont la carte a été cliquée
ne reçoit pas une seconde notice d'accusé ; son post original est mis à jour
sur place à la place.

Les messages down, escalated, reopened et reminder sont envoyés avec la
priorité `urgent` de Mattermost ; un incident dégradé est `important` ; les
messages de rétablissement et de commentaire gardent la priorité par défaut.

## ntfy {#ntfy}

[ntfy](https://ntfy.sh) est un service simple de notification pub/sub basé sur
HTTP. SolidPing peut pousser des notifications vers n'importe quel topic ntfy.

### Configuration {#configuration}

Ajoutez une connexion ntfy dans SolidPing avec :
- **Server URL** (clé de réglage `server_url`) : `https://ntfy.sh` (ou votre
  instance auto-hébergée)
- **Topic** (`topic`) : le nom de votre topic (p. ex. `solidping-alerts`)
- **Priority** (`priority`, facultatif) : de 1 à 5. Remplace la priorité par
  défaut de chaque alerte sauf les rétablissements, qui gardent la priorité
  par défaut.
- **Access token** (`auth_token`, facultatif, API uniquement) : envoyé comme
  bearer token, stocké chiffré.

Les notifications portent un lien cliquable vers l'incident (le champ `Click`
de ntfy) quand l'URL de base de SolidPing est configurée. Un programme qui lit
le topic en tire l'uid de l'incident.

### Exemple {#example}

```
# Subscribe to notifications
ntfy subscribe solidping-alerts
```

## Gotify {#gotify}

[Gotify](https://gotify.net) est un serveur simple de notifications push
auto-hébergé, populaire aux côtés de ntfy dans le public homelab/auto-hébergé.
SolidPing publie des alertes vers une application Gotify via son API HTTP.

### Configuration {#configuration-1}

1. Dans l'interface web de votre Gotify, allez dans **Apps** et créez une
   nouvelle application pour SolidPing. Copiez le token d'application généré.
2. Ajoutez une connexion Gotify dans SolidPing avec :
   - **Server URL** : l'URL de base de votre instance Gotify (p. ex.
     `https://gotify.example.com`) — Gotify est toujours auto-hébergé, il n'y a
     pas de défaut.
   - **Application token** : le token de l'étape 1. Traité comme un secret —
     stocké chiffré, plus jamais affiché après l'enregistrement.
   - **Priority** (facultatif) : la priorité Gotify par défaut (0-10) pour les
     alertes, défaut `5`. Un incident résolu est toujours envoyé à basse
     priorité (2) pour qu'un rétablissement ne re-vibre pas votre téléphone
     comme le ferait un déclenchement.

Les notifications portent un lien cliquable vers l'incident quand l'URL de base
de SolidPing est configurée, de sorte qu'appuyer sur la notification push ouvre
l'incident directement.

## WAHA {#waha}

[WAHA](https://waha.devlike.pro/) (WhatsApp HTTP API) est un service auto-hébergé qui pilote
un compte WhatsApp via un client WhatsApp Web non officiel et l'expose sous forme d'API REST.
Il est distribué sous licence Apache-2.0. SolidPing publie des alertes vers le point de
terminaison `/api/sendText` de WAHA.

:::warning
WAHA utilise un client WhatsApp non officiel. WhatsApp peut bannir le numéro utilisé :
utilisez un numéro dédié et gardez un autre canal dans votre politique d'escalade.
:::

### Configuration {#configuration-waha}

Exécutez WAHA sur un hôte joignable par SolidPing :

```bash
docker run -d --name waha -p 3000:3000 devlikeapro/waha
```

Ensuite :

1. Ouvrez le tableau de bord WAHA, créez une session (le nom par défaut est `default`) et
   scannez le code QR avec WhatsApp jusqu'à ce que le statut de la session soit `WORKING`.
2. Définissez une clé API sur le serveur WAHA (recommandé) et configurez-la dans SolidPing
   afin que seul SolidPing puisse envoyer via la session.
3. Trouvez l'identifiant de destination : une personne est `<phone>@c.us` et un groupe est
   `<id>@g.us`. Listez les groupes du numéro avec `GET /api/{session}/groups` (envoyez
   `X-Api-Key` lorsqu'une clé API est définie).
4. Ajoutez une connexion WAHA dans SolidPing avec :
   - **URL du serveur** : l'URL de base de WAHA (p. ex. `https://waha.acme.com`). Les cibles
     privées et locales sont refusées sous une politique d'egress stricte.
   - **Clé API** (facultative, recommandée) : envoyée via l'en-tête `X-Api-Key` et stockée chiffrée.
   - **Nom de la session** : le nom de la session WAHA, `default` s'il est laissé vide.
   - **Identifiant de discussion ou de groupe** : un identifiant de groupe (`120363…@g.us`), de personne
     (`33612345678@c.us`), ou un numéro international seul comme `+33 6 12 34 56 78`
     (normalisé en `<number>@c.us`).

Utilisez **Envoyer un test** sur la connexion pour vérifier que la session est connectée et que la
clé API est acceptée. Une session déconnectée, une mauvaise clé API ou un échec de livraison
apparaît dans le résultat du test et dans l'historique des livraisons.

Sur un déploiement SaaS, le serveur WAHA doit être joignable depuis SolidPing via l'Internet
public ; les adresses privées sont refusées sauf si l'opérateur autorise les cibles privées.
Pour une intégration de production officielle à base de modèles sur solidping.io, préférez le
[canal WhatsApp officiel](./whatsapp.md).

## MQTT {#mqtt}

Le canal MQTT publie les états des contrôles (retenus) et les événements
d'incident vers un broker MQTT, pour les outils de domotique : Home Assistant,
Node-RED, n8n.

### Configuration {#configuration-2}

- **Broker URL** : `mqtt://` ou `mqtts://` (TLS), port 1883 ou 8883 par défaut.
- **Username** / **Password** (facultatifs). Le mot de passe est stocké chiffré.
- **State topic**, défaut `solidping/$org/checks/$check_slug/state`, et
  **Events topic**, défaut `solidping/$org/events` : templates avec les
  variables `$org`, `$check_slug` et `$check_id`. Le topic d'état doit nommer
  le contrôle.
- **QoS** 0 ou 1 ; **Retain check states** (activé par défaut) ; **Skip TLS
  certificate verification** pour un broker auto-signé.

Les événements d'incident portent le JSON webhook. Topics, payloads et un
exemple Home Assistant :
[Home Assistant et Node-RED (MQTT)](../features/home-assistant-mqtt.md).

### Utilisable aussi par les contrôles {#also-usable-by-checks}

Un contrôle `mqtt` peut prendre son broker dans cette intégration au lieu de
répéter l'URL du broker, les identifiants et l'option TLS : voir
[le contrôle MQTT](../features/check-types.md#mqtt). Une telle intégration ne
peut pas être supprimée tant que des contrôles l'utilisent.

## Matrix {#matrix}

[Matrix](https://matrix.org) est un protocole de chat ouvert et décentralisé —
le standard du chat auto-hébergé (Element, Synapse, Conduit, beeper). SolidPing
envoie les notifications comme un utilisateur bot dédié publiant dans un salon,
via l'API Matrix Client-Server — aucun bridge ni webhook générique requis.

### Configuration {#configuration-3}

Ajoutez une connexion Matrix dans SolidPing avec :
- **Homeserver URL** : l'URL de base du homeserver du compte bot (p. ex.
  `https://matrix.org`, ou votre instance Synapse/Conduit auto-hébergée). Un
  slash final ne pose pas de problème.
- **Access token** : le token d'accès du bot/utilisateur dédié. Traité comme un
  secret — stocké chiffré, plus jamais affiché après l'enregistrement.
- **Room** : l'ID du salon (`!abcdef:matrix.org`) ou l'alias
  (`#alerts:matrix.org`) dans lequel publier. Le compte bot doit déjà avoir été
  invité et avoir rejoint le salon — SolidPing n'auto-rejoint pas.

### Créer un utilisateur bot et un access token {#creating-a-bot-user-and-access-token}

1. Enregistrez un compte dédié pour SolidPing sur votre homeserver (ne
   réutilisez pas un compte personnel — le token d'accès peut publier en tant
   que cet utilisateur indéfiniment).
2. Obtenez un access token pour ce compte, soit :
   - Dans [Element](https://element.io) : connectez-vous comme utilisateur bot,
     puis allez dans **Settings → Help & About → Advanced → Access Token**, ou
   - Via l'API : `POST /_matrix/client/v3/login` avec les identifiants du bot,
     qui renvoie un `access_token` dans la réponse.
3. Trouvez l'ID du salon : dans Element, ouvrez le salon, allez dans
   **Room settings → Advanced**, et copiez l'ID interne du salon (commence par
   `!`). Un alias de salon (commence par `#`) fonctionne aussi — SolidPing le
   résout vers l'ID du salon courant à chaque envoi.
4. Invitez le compte bot dans le salon et acceptez l'invitation en tant que bot
   (rejoignez-le) — SolidPing ne publie que dans les salons dont le bot est déjà
   membre.

### Limitations {#limitations}

- Les salons chiffrés de bout en bout ne sont pas pris en charge (y publier
  exigerait un SDK crypto Matrix complet). Utilisez un salon non chiffré pour
  les alertes.
- SolidPing n'auto-rejoint pas un salon sur invitation — rejoignez-le
  manuellement en tant que compte bot d'abord.

## Zulip {#zulip}

[Zulip](https://zulip.com) est un outil de chat open source dont le modèle de
threading — chaque message vit dans un **topic** nommé à l'intérieur d'un
stream — se transpose naturellement en « un thread par incident ». SolidPing
publie via l'API bot de Zulip, en utilisant la même chaîne de topic pour chaque
événement du cycle de vie d'un incident (créé, escaladé, commentaires,
accusé de prise en charge, résolu), pour que Zulip enfile tout l'incident
ensemble automatiquement, sans aucune configuration supplémentaire.

### Configuration {#configuration-4}

Ajoutez une connexion Zulip dans SolidPing avec :
- **Site URL** : l'URL de base de votre realm Zulip (p. ex.
  `https://acme.zulipchat.com` pour Zulip Cloud, ou l'URL de votre realm
  auto-hébergé).
- **Bot email** : l'identité courriel du bot (p. ex.
  `solidping-bot@acme.zulipchat.com`).
- **API key** : la clé d'API du bot. Traitée comme un secret — stockée
  chiffrée, plus jamais affichée après l'enregistrement.
- **Stream** : le nom du stream (canal) dans lequel publier. Le bot doit déjà
  y être abonné — SolidPing n'auto-abonne pas.

### Créer un bot et trouver sa clé d'API {#creating-a-bot-and-finding-its-api-key}

1. Dans votre organisation Zulip, allez dans **Settings → Personal → Bots** (ou,
   pour un bot à l'échelle de l'organisation, **Organization settings → Bots**)
   et ajoutez un nouveau bot — un **Generic bot** est le bon type pour publier
   des alertes.
2. Zulip affiche le courriel du bot et sa clé d'API sur sa page de détail
   immédiatement après la création. Si vous avez besoin de la clé plus tard,
   ouvrez la ligne du bot dans **Bots** et cliquez l'icône de clé pour la
   révéler.
3. Abonnez le bot au stream dans lequel SolidPing doit publier — en tant
   qu'admin d'organisation, ajoutez le courriel du bot comme abonné depuis
   **Organization settings → Channels** (streams), ou invitez-le dans le stream
   de la même manière que vous inviteriez tout autre utilisateur.

### Un topic par incident {#topic-per-incident}

Le topic Zulip de chaque incident est dérivé de façon déterministe du nom du
contrôle et de la référence courte de l'incident, p. ex. `API health (#42)`,
tronqué à la limite de 60 caractères du topic Zulip si nécessaire. Chaque
événement de cet incident réutilise la même chaîne, si bien que tout le cycle
de vie — l'alerte initiale, toute escalation, les commentaires, un accusé de
prise en charge et la résolution finale — se lit comme un thread continu dans
Zulip au lieu de messages séparés sans lien.

Quand un nom de contrôle est assez long pour que la chaîne complète dépasse 60
caractères, le nom du contrôle est raccourci, jamais la référence `(#42)` —
cette référence est la seule partie du topic qui distingue deux incidents sur
le même contrôle, elle survit donc toujours intacte.

## Telegram (votre propre bot) {#telegram-your-own-bot}

Le [canal Telegram au niveau de l'instance](./telegram.md) alerte des
utilisateurs individuels via un seul bot hébergé par l'opérateur. Si vous
préférez posséder le bot — coller un token, choisir un groupe ou un canal,
recevoir les alertes — ajoutez plutôt une connexion **Telegram (votre propre
bot)**. Elle crée un canal de bot par organisation : chaque organisation
apporte son propre token @BotFather et publie dans tout chat que le bot peut
contacter (groupe, supergroupe, canal, ou chat privé).

### Configuration {#configuration-5}

Ajoutez une connexion Telegram (votre propre bot) dans SolidPing avec :

| Réglage | Requis | Description |
|---------|----------|-------------|
| `bot_token` | oui | Le token @BotFather (`123456789:AA…`). Traité comme un secret — stocké chiffré, plus jamais affiché après l'enregistrement. |
| `chat_id` | oui | Chat de destination : un id numérique négatif pour les groupes/supergroupes (p. ex. `-100200300`), un id numérique pour les chats privés, ou `@channelname` (5 à 32 lettres, chiffres ou underscores, commençant par une lettre) pour un canal public dans lequel le bot publie. |
| `thread_id` | non | Id de forum-topic quand la destination est un supergroupe avec topics activés. `0` (le défaut) publie sans topic. |
| `format` | non | `html` (défaut) ou `plain`. Les messages HTML utilisent des titres en gras ; les messages plain sont du texte littéral. |
| `silent` | non | `true` publie sans son de notification (`disable_notification`). |
| `show_context` | non | `false` retire les lignes Organization, Group et Labels. Activé par défaut. |

Chaque alerte nomme l'organisation, le groupe de contrôles auquel le contrôle
en échec appartient (quand il en a un) et les labels du contrôle, de sorte qu'un
message lu sur un téléphone dise où se situe le problème sans ouvrir le tableau
de bord :

```text
🔴 [DOWN] Ping solidping.io
Organization: Acme Inc
Group: Network
Labels: env=prod, group=network
Check: Ping solidping.io
Type: icmp
Cause: timeout
View in SolidPing
```

La dernière ligne lie vers l'incident dans le tableau de bord. Elle n'est
ajoutée que lorsque l'URL de base du serveur (`SP_SERVER_BASE_URL`) peut être
ouverte depuis un autre appareil : avec le défaut `http://localhost:4000`, ou
toute adresse de boucle locale, l'alerte ne porte pas de lien plutôt qu'un lien
mort.

### Obtenir un token de bot et un chat id {#getting-a-bot-token-and-a-chat-id}

1. Écrivez à [@BotFather](https://t.me/BotFather) dans Telegram et lancez
   `/newbot`. Il vous donne un token comme `123456789:AA...`. C'est
   `bot_token`.
2. Ajoutez le bot au groupe ou canal de destination et faites-en un membre (pour
   les canaux, un admin avec droits de publication).
3. Dans SolidPing, collez le token, puis signalez-vous au bot : ouvrez-le dans
   Telegram et envoyez `/start`, ou ajoutez-le au groupe ou au canal et
   publiez-y un message.
4. Cliquez sur **Trouver ma conversation** et choisissez le chat dans la liste :
   son identifiant remplit `chat_id`. Cela fonctionne avant le premier
   enregistrement, et c'est réservé aux administrateurs de l'organisation. Les
   canaux publics peuvent aussi utiliser `@channelname`.

*Depuis la v0.78.* **Trouver ma conversation** lit les mises à jour récentes du
bot sans les consommer. Cela ne fonctionne pas pour un bot qui a déjà un
webhook, ou qu'un autre programme interroge : saisissez alors l'identifiant à la
main.

### Dépanner un test {#troubleshooting-a-test}

*Depuis la v0.78.* Un **test** en échec nomme la cause :

| Message | Que faire |
|---|---|
| *Cet identifiant de conversation appartient à un bot. Saisissez celui de la personne, du groupe ou du canal qui doit recevoir les alertes.* | L'identifiant est celui d'un bot. Utilisez celui d'une personne, d'un groupe ou d'un canal. |
| *Telegram ne connaît pas cette conversation. Envoyez /start au bot, ou ajoutez-le au groupe ou au canal, puis relancez le test.* | La personne n'a jamais envoyé `/start` au bot, le bot n'est pas dans le groupe ou le canal, ou l'identifiant est faux. |
| *Le bot ne peut pas écrire dans cette conversation : il a été bloqué ou retiré. Débloquez-le ou ajoutez-le à nouveau, puis relancez le test.* | La personne a bloqué le bot, ou il a été retiré du groupe ou du canal. |
| *Telegram a refusé le jeton du bot. Copiez-le à nouveau depuis @BotFather.* | Le jeton est faux ou a été révoqué : récupérez-le avec `/token` chez @BotFather. |
| *Telegram limite ce bot. Attendez une minute, puis relancez le test.* | Transitoire : patientez puis relancez le test. |
| *SolidPing n'a pas pu joindre Telegram. Relancez le test dans un instant.* | Pas de réponse de Telegram. Le journal du serveur dit pourquoi (`telegram request failed`) : vérifiez l'accès sortant à `api.telegram.org`. |
| *Ce bot est utilisé par un autre service, ses conversations ne peuvent donc pas être listées. Saisissez l'identifiant à la main.* | Seulement avec **Trouver ma conversation** : le bot a un webhook ou un autre programme lit ses mises à jour. SolidPing ne le supprime jamais. |

### Comportement et limites {#behaviour-and-limits}

- **Un thread par incident.** La première alerte d'un incident est un message
  autonome ; les suivantes (escalade, prise en charge, rappel, résolution)
  répondent à celle-ci, pour qu'un groupe chargé garde chaque incident ensemble.
  Si ce premier message a été supprimé, l'alerte suivante est publiée autonome
  et devient la nouvelle ancre. Les réponses s'arrêtent après 7 jours.
- **Unidirectionnel.** Contrairement au bot au niveau de l'instance, il n'y a
  pas de boutons Acknowledge ni de commandes dans le chat.
- **Pas de vérification à l'enregistrement.** Le token et le chat id sont
  vérifiés pour leur forme à l'enregistrement, mais pas sondés contre le Bot
  API (une sonde manquerait le chat id ou spamerait le chat). De mauvais
  identifiants apparaissent sur la piste d'audit de la notification à l'envoi.
- Contrairement au [bot Telegram au niveau de l'instance](./telegram.md) — un
  bot partagé dont les utilisateurs connectent leurs propres chats — ce canal
  est une destination par organisation. Les deux peuvent coexister.

## PagerDuty {#pagerduty}

Intégration PagerDuty pour la gestion d'incidents et l'alerte d'astreinte, via
l'**Events API v2** uniquement — pas d'OAuth, pas de REST API v2, pas d'import
de planning.

### Configuration {#configuration-6}

Ajoutez une connexion PagerDuty dans SolidPing avec :
- **Integration key** : la routing key d'une intégration PagerDuty Events API
  v2

### Configurer PagerDuty {#setting-up-pagerduty}

1. Dans PagerDuty, ouvrez le service qui doit recevoir les alertes SolidPing
2. Allez dans **Intégrations** → **Add integration**
3. Choisissez **Events API v2**
4. Copiez la clé d'intégration générée
5. Ajoutez-la dans les réglages de l'intégration SolidPing

### Comportement {#behavior}

- Un incident qui s'ouvre (ou se rouvre) envoie un événement `trigger` ; le
  résoudre envoie un événement `resolve`. Les deux portent l'UID de l'incident
  comme `dedup_key`, pour qu'ils se correllent à **un** incident PagerDuty sur
  tout son cycle de vie.
- Un commentaire ou une escalation n'envoie **rien** à PagerDuty : l'Events API
  v2 n'a pas de concept de note/annotation, et réutiliser la `dedup_key` sur un
  `trigger` rouvrirait un incident déjà résolu.
- La sévérité (`critical`/`error`/`warning`/`info`) est dérivée du résultat qui
  a déclenché l'incident ou l'alimente actuellement.

## Pushover {#pushover}

Pushover livre des notifications en temps réel sur vos appareils mobiles et
votre bureau.

### Configuration {#configuration-7}

Ajoutez une connexion Pushover dans SolidPing avec :
- **User Key** (clé de réglage `user_key`) : votre clé utilisateur Pushover
- **API Token** (clé de réglage `api_token`) : le token d'API de votre
  application Pushover

Les deux sont stockés chiffrés. Quand vous créez l'intégration via l'API ou
`apply`, utilisez ces deux clés :

```json
{ "type": "pushover", "name": "Phone", "settings": { "user_key": "u...", "api_token": "a..." } }
```

Les intégrations enregistrées avant v0.39 avec les clés `user`/`token` ou
`userKey`/`apiToken` sont réécrites en `user_key`/`api_token` au démarrage.

Si **Send test** dit que l'intégration manque d'un réglage, rien n'a été
envoyé : remplissez ce champ et enregistrez avant de tester à nouveau.

### Configurer Pushover {#setting-up-pushover}

1. Créez un compte sur https://pushover.net
2. Créez une nouvelle Application/API Token pour SolidPing
3. Ajoutez votre user key et votre API token dans les réglages de
   l'intégration SolidPing

## SMS Factor {#sms-factor}

[SMS Factor](https://www.smsfactor.com) envoie des SMS (pas de voix). Une
intégration SMS Factor fait deux choses :

- Comme canal, elle envoie un SMS à chaque numéro de `to_numbers` sur les
  événements d'incident, comme tout autre canal. Les commentaires, accusés de
  prise en charge et rappels ne sont pas envoyés : chacun serait un SMS payant.
- Quand l'organisation n'a pas d'intégration Twilio, elle est aussi le
  fournisseur SMS propre de l'organisation pour l'alertage de téléphone par
  utilisateur (voir
  [SMS & Voix](./sms.md#bring-your-own-mode-per-organization-twilio-or-sms-factor)).

### Configuration {#configuration-8}

| Clé de réglage | Requis | Notes |
|---|---|---|
| `token` | oui | Token d'API de [my.smsfactor.com/developers/api-tokens](https://my.smsfactor.com/developers/api-tokens). Stocké chiffré, jamais renvoyé par l'API. |
| `sender` | non | Expéditeur alphanumérique enregistré sur votre compte SMS Factor, de 1 à 11 lettres, chiffres ou espaces. Vide utilise l'expéditeur par défaut de SMS Factor. |
| `to_numbers` | non | Destinataires partagés, E.164 (`+33612345678`). Nécessaire pour les envois de canal ; laissez vide si l'intégration ne sert que l'alertage par utilisateur. |

```json
{
  "type": "smsfactor",
  "name": "On-call phone",
  "settings": { "token": "eyJ0...", "sender": "ACME", "to_numbers": ["+33612345678"] }
}
```

À la création, et à toute mise à jour qui change `token`, SolidPing appelle
SMS Factor (`GET /credits`) pour vérifier le token. Un token rejeté, ou SMS
Factor injoignable, refuse l'enregistrement.

Les messages sont envoyés comme alertes transactionnelles. Ils ne portent pas
de pied de page `STOP` (ce pied est une exigence Twilio/US), et SMS Factor ne
rapporte pas d'accusés de livraison à SolidPing. SMS Factor abandonne un
message identique envoyé au même numéro dans l'heure.

## Web Push {#web-push}

Web Push livre des notifications navigateur directement sur l'appareil d'un
utilisateur — aucun service tiers requis. Il est typiquement utilisé comme
contact d'astreinte/escalade pour qu'un opérateur soit alerté même quand
l'onglet du tableau de bord est fermé.

Web Push s'appuie sur des clés [VAPID](https://datatracker.ietf.org/doc/html/rfc8292)
que le serveur détient. Une fois configuré, chaque utilisateur s'abonne depuis
ses réglages de notification, et le navigateur enregistre une souscription
push.

### Variables d'environnement {#environment-variables-2}

```bash
SP_WEBPUSH_ENABLED=true
SP_WEBPUSH_VAPID_PUBLIC_KEY=your-vapid-public-key
SP_WEBPUSH_VAPID_PRIVATE_KEY=your-vapid-private-key
# contact URI advertised to push services
SP_WEBPUSH_SUBJECT=mailto:admin@example.com
```

### Fichier de configuration {#configuration-file-2}

```yaml
webpush:
  enabled: true
  vapid_public_key: your-vapid-public-key
  vapid_private_key: your-vapid-private-key
  subject: mailto:admin@example.com
```

:::note Génération des clés VAPID
Générez une paire de clés VAPID avec n'importe quel outil web-push (p. ex.
`npx web-push generate-vapid-keys`). Gardez la clé privée secrète.
:::

## Webhooks {#webhooks}

Les webhooks génériques envoient un HTTP `POST` avec un corps JSON vers
n'importe quelle URL. Chaque requête est signée selon la spécification
[Standard Webhooks](https://www.standardwebhooks.com/), de sorte que les
récepteurs peuvent vérifier qu'elle vient de SolidPing.

:::warning URL de webhooks de chat
Un webhook générique ne peut pas publier vers une URL de webhook Discord, Slack
ou Microsoft Teams : ces endpoints rejettent le payload SolidPing (par exemple
Discord répond `Cannot send an empty message`). SolidPing refuse d'enregistrer
un webhook générique pointant vers une telle URL et nomme l'intégration native
à utiliser à la place.
:::

### Échecs de livraison {#delivery-failures}

Quand la notification la plus récente envoyée via une intégration a échoué, la
page de l'intégration affiche une bannière d'avertissement avec l'heure,
l'événement, le statut HTTP et l'erreur, et la liste des intégrations affiche
un badge « Last delivery failed ». L'avertissement disparaît après la
prochaine livraison réussie. Les mêmes informations sont renvoyées comme
`lastDeliveryError` (`at`, `eventType`, `error`, `httpStatusCode`) par l'API
d'intégration.

Sur une intégration qui diffuse aussi les [événements d'audit](#audit-events), la
bannière et le badge montrent le plus récent des deux échecs.
`lastDeliveryError.source` indique lequel : `notification` (« La dernière
notification n'a pas pu être livrée ») ou `audit_stream` (« Les événements d'audit
ne sont pas livrés »).

### Format du payload {#payload-format}

```json
{
  "type": "incident.resolved",
  "timestamp": "2026-01-15T10:42:00Z",
  "data": {
    "incident": {
      "uid": "550e8400-e29b-41d4-a716-446655440001",
      "kind": "check",
      "startedAt": "2026-01-15T10:30:00Z",
      "resolvedAt": "2026-01-15T10:42:00Z",
      "durationSeconds": 720,
      "title": "api-health is down",
      "failureCount": 3,
      "relapseCount": 0,
      "recoveryPeriodSeconds": null,
      "resolutionType": "auto",
      "regions": {
        "failingRegions": ["eu-west", "us-east"],
        "regionCount": 3,
        "failQuorum": 2
      }
    },
    "check": {
      "uid": "550e8400-e29b-41d4-a716-446655440000",
      "name": "API Health Check",
      "type": "http"
    }
  }
}
```

- `kind` dit de quoi parle l'incident : `check` (le contrôle est en panne),
  `degraded` (un schéma d'intermittence sur un contrôle habituellement up) ou
  `slo_burn` (une alerte de consommation du budget d'erreur d'un SLO). Les
  trois utilisent les mêmes types d'événements, lisez donc `kind` avant de
  traiter un `incident.created` comme une panne.
- `resolvedAt` et `durationSeconds` sont `null` tant que l'incident est actif.
- `resolutionType` (`auto`, `manual`, `expired`, `escalated`, `disabled`,
  `check_deleted`, `check_disabled`) n'est présent qu'une fois l'incident résolu.
- `acknowledgedAt` n'est présent qu'une fois l'incident pris en charge.
- `recoveryPeriodSeconds` est `null` tant que l'incident n'a pas rechuté au
  moins une fois.
- `regions` porte les slugs (pas les labels) des régions qui ont vu l'échec,
  combien de régions exécutent le contrôle et le quorum qui le rend down. Il
  est omis quand aucune région n'est connue, et un contrôle à région unique
  donne `{"failingRegions": ["eu-west"], "regionCount": 1, "failQuorum": 1}`.
  C'est un instantané pris à l'ouverture (ou la réouverture) de l'incident et
  rafraîchi à l'escalade, pas l'état en direct.
- Les événements `incident.comment` ajoutent `data.comment`
  (`{"text", "authorName", "source"}`).
- Les événements `incident.acknowledged` et `incident.unacknowledged` ajoutent
  `data.acknowledgment` (`{"actorName", "via"}`).
- Les événements `incident.reminder` ajoutent `data.incident.reminderCount`, le
  numéro de ce rappel (`1` pour le premier). Il est absent sur tout autre
  événement.

### Types d'événements {#event-types}

| Événement | Description |
|-------|-------------|
| `incident.created` | Nouvel incident (le contrôle a commencé à échouer) |
| `incident.escalated` | L'incident a atteint une étape d'escalade |
| `incident.reopened` | Un incident résolu a recommencé à échouer |
| `incident.resolved` | Incident résolu (le contrôle s'est rétabli) |
| `incident.acknowledged` | Quelqu'un a pris l'incident en charge |
| `incident.unacknowledged` | La prise en charge a été retirée |
| `incident.reminder` | Toujours ouvert et non pris en charge après l'intervalle de rappel (désactivé par défaut, voir [Rappels](/features/incidents#reminders)) |
| `incident.comment` | Un commentaire a été ajouté à l'incident |

### Configuration du webhook {#webhook-configuration}

Dans le tableau de bord SolidPing :
1. Allez dans **Intégrations** et ajoutez une intégration **Webhook**
2. Définissez la **Webhook URL** sur votre endpoint et enregistrez
3. Ouvrez à nouveau l'intégration : le **Signing secret** y est affiché, avec
   des boutons **Copy** et **Rotate**

Des en-têtes de requête personnalisés (par exemple `Authorization`) se
définissent sous **En-têtes de requête** dans le formulaire de l'intégration, ou
via l'API dans `settings.headers`. Cochez **Confidentiel** sur un en-tête qui porte
un identifiant : il va dans `settings.secretHeaders`, est stocké chiffré et n'est
plus jamais affiché (voir [Événements d'audit](#audit-events)). Aucun des deux ne
peut outrepasser les trois en-têtes de signature.

Une réponse avec un code de statut de 300 ou plus, ou aucune réponse dans les
30 secondes, compte comme une livraison échouée.

### Vérification de la signature {#signature-verification}

Chaque requête porte trois en-têtes :

| En-tête | Contenu |
|--------|---------|
| `Webhook-Id` | ID unique de cette livraison (un UUID). Servez-vous-en pour dédupliquer. |
| `Webhook-Timestamp` | Horodatage Unix, en secondes, de la livraison |
| `Webhook-Signature` | Liste séparée par des espaces d'entrées `v1,<signature>` |

La signature est calculée ainsi :

1. Le contenu signé est `{Webhook-Id}.{Webhook-Timestamp}.{corps brut}`,
   joint par des points. Utilisez le corps brut de la requête exactement comme
   reçu, pas une copie re-sérialisée.
2. La clé est le signing secret avec son préfixe `whsec_` retiré, puis décodé
   en base64. SolidPing génère 32 octets aléatoires encodés en **base64
   standard avec padding** (le secret se termine par un unique `=`).
3. La signature est le HMAC-SHA256 du contenu signé avec cette clé, encodé en
   base64 standard, préfixé de `v1,`.

Acceptez la requête si une entrée de `Webhook-Signature` correspond. Comparez
en temps constant, et rejetez les requêtes dont l'horodatage est trop éloigné
de votre horloge (les bibliothèques Standard Webhooks tolèrent 5 minutes) pour
bloquer les rejeux.

```python
import base64
import hashlib
import hmac
import time


def decode_secret(secret: str) -> bytes:
    key = secret.removeprefix("whsec_")
    # Older secrets were URL-safe base64 without padding; the dashboard now
    # shows the same key in standard form. Accept both spellings.
    key = key.replace("-", "+").replace("_", "/")
    return base64.b64decode(key + "=" * (-len(key) % 4))


def verify_webhook(body: bytes, headers: dict, secret: str, tolerance: int = 300) -> bool:
    msg_id = headers["webhook-id"]
    timestamp = headers["webhook-timestamp"]
    if abs(time.time() - int(timestamp)) > tolerance:
        return False

    signed = f"{msg_id}.{timestamp}.".encode() + body
    digest = hmac.new(decode_secret(secret), signed, hashlib.sha256).digest()
    expected = base64.b64encode(digest).decode()

    for entry in headers["webhook-signature"].split():
        version, _, signature = entry.partition(",")
        if version == "v1" and hmac.compare_digest(signature, expected):
            return True
    return False
```

:::tip Bibliothèques Standard Webhooks
Les [bibliothèques officielles Standard Webhooks](https://github.com/standard-webhooks/standard-webhooks/tree/main/libraries)
(`standardwebhooks` sur PyPI et npm, plus Go, Rust, Java, Ruby, PHP, C# et
Elixir) vérifient ces requêtes. Passez-leur le secret exactement comme le
tableau de bord l'affiche, préfixe `whsec_` compris. Aucune conversion n'est
nécessaire.
:::

### Rotation du secret {#rotating-the-secret}

**Rotate** (ou `POST /api/v1/orgs/{org}/integrations/{uid}/rotate-secret`)
génère un nouveau secret. Le précédent reste valide 24 heures : pendant cette
fenêtre, chaque requête porte deux signatures `v1,`, une par secret, pour que
les récepteurs puissent basculer sans perdre de livraisons. Tourner à nouveau
abandonne immédiatement le secret le plus ancien : le courant devient le
précédent.

Un secret copié avant que SolidPing ne soit passé au base64 standard est la
même clé sous une autre orthographe (URL-safe, sans padding). Il continue de
fonctionner, aucune rotation nécessaire.

### Événements d'audit {#audit-events}

*Depuis la v0.70.*

Une intégration webhook peut aussi transporter le
[journal d'audit](../features/audit-log.md#streaming-to-a-siem) de l'organisation,
au fil de son écriture. Activez **Envoyer les événements d'audit** sur
l'intégration (admins et propriétaires seulement) et choisissez les catégories. La
même intégration peut transporter des notifications d'incident, des événements
d'audit, ou les deux.

Chaque événement d'audit est un `POST`, signé comme les notifications, avec une
enveloppe Standard Webhooks :

- `type` vaut `audit.` suivi du type d'événement, par exemple
  `audit.member.role_changed`. Aiguillez sur le préfixe `audit.` : les événements
  `incident.*` existent à la fois comme notifications et comme événements d'audit.
- `timestamp` est l'heure d'enregistrement de l'événement.
- `data` est l'événement, sous la forme de l'API du journal d'audit, avec
  `category` et `organization` en plus.

```json
{
  "type": "audit.member.role_changed",
  "timestamp": "2026-12-16T09:12:44.512Z",
  "data": {
    "uid": "0b0c6f8e-9a51-4c43-a2a8-0e7d5c1e7f20",
    "eventType": "member.role_changed",
    "category": "member",
    "createdAt": "2026-12-16T09:12:44.512Z",
    "organization": { "uid": "5e6f7a8b-1c2d-4e3f-8a9b-0c1d2e3f4a5b", "slug": "acme" },
    "actorType": "user",
    "actorUid": "1a2b3c4d-5e6f-4a7b-8c9d-0e1f2a3b4c5d",
    "actorName": "alice",
    "actorEmail": "alice@acme.com",
    "sourceIp": "203.0.113.7",
    "userAgent": "Mozilla/5.0",
    "targetUserName": "bob",
    "payload": {
      "target_type": "member",
      "target_uid": "6f7a8b9c-0d1e-4f2a-9b3c-4d5e6f7a8b9c",
      "changes": { "role": { "from": "user", "to": "admin" } }
    }
  }
}
```

`sourceIp` est absent quand la capture des IP est désactivée.

- **`Webhook-Id`** est l'`uid` de l'événement, identique à chaque nouvel essai :
  dédupliquez dessus. Une [connexion échouée](../features/audit-log.md#failed-sign-ins)
  renvoyée avec un `payload.count` plus élevé a pour `Webhook-Id` `<uid>.<count>`,
  et le même `data.uid`.
- **`Webhook-Timestamp`** est l'heure de la tentative : un événement réessayé passe
  donc encore une vérification anti-rejeu de 5 minutes.
- **Les en-têtes de requête** sont aussi envoyés avec les événements d'audit.
  Cochez **Confidentiel** sur un en-tête (ou nommez-le `Authorization`, `Cookie`, ou
  avec `key`, `token`, `secret` ou `password` dedans, ce qui coche la case pour
  vous) : il est stocké chiffré, renvoyé par son nom seulement (`secretHeaderNames`
  dans l'API), et n'est plus jamais affiché. Via l'API, les en-têtes secrets vont
  dans `settings.secretHeaders` ; une valeur vide garde celle qui est stockée.
- **État de la livraison.** La page de l'intégration a une carte **Livraison des
  événements d'audit** : En livraison, En échec (avec l'erreur, le statut HTTP,
  l'événement bloquant et la prochaine tentative), En pause (l'intégration, ou son
  type sur ce serveur, est désactivée) ou En arrêt. Elle indique quand le dernier
  événement a été livré et combien attendent (`1000+` au-delà de mille), et propose
  **Envoyer un événement de test**, **Réessayer maintenant** et **Ignorer les
  événements en attente**. L'événement de test,
  `audit.integration.audit_stream.test`, n'est pas enregistré et fonctionne avant
  l'activation du flux.

Une livraison d'audit échouée est réessayée jusqu'à ce qu'elle passe, elle n'est
jamais abandonnée : voir [Diffusion vers un SIEM](../features/audit-log.md#streaming-to-a-siem).

#### Exemple : Splunk HTTP Event Collector {#example-splunk-http-event-collector}

Splunk reçoit les livraisons sur l'endpoint brut de HEC, sans code intermédiaire :

1. Dans Splunk, **Settings → Data inputs → HTTP Event Collector → New Token**.
   Nommez-le `solidping-audit`, laissez **Enable indexer acknowledgement**
   désactivé, choisissez un index (par exemple `solidping`) et le source type
   `_json`. Copiez le token.
2. Vérifiez que **Global Settings** a **All Tokens** activé et notez le port HEC
   (8088 par défaut).
3. Dans SolidPing, ajoutez une intégration **Webhook** avec l'URL
   `https://splunk.acme.com:8088/services/collector/raw?sourcetype=_json`.
4. Sous **En-têtes de requête**, ajoutez `Authorization` avec la valeur
   `Splunk <votre token>`. **Confidentiel** est coché pour vous.
5. Activez **Envoyer les événements d'audit**, gardez les catégories par défaut,
   enregistrez.
6. Cliquez sur **Envoyer un événement de test** sur la page de l'intégration : la
   réponse doit être `200 OK`.

Si vous activez l'acquittement d'indexation sur le token, Splunk exige un canal sur
l'endpoint brut : ajoutez `&channel=<un GUID de votre choix>` à l'URL.

Puis listez les événements, du plus récent au plus ancien :

```text
index=solidping sourcetype=_json type="audit.*"
| table _time, type, data.actorName, data.actorEmail, data.sourceIp, data.uid
| dedup data.uid
```

#### Un destinataire générique {#a-generic-receiver}

Pour un SIEM qui ne sait pas recevoir un webhook directement, ce destinataire
(bibliothèque standard de Python uniquement) vérifie la signature et ajoute chaque
événement à un fichier NDJSON que l'agent du SIEM peut lire :

```python
import base64, hashlib, hmac, json, os, time
from http.server import BaseHTTPRequestHandler, HTTPServer

SECRET = os.environ["SOLIDPING_WEBHOOK_SECRET"]  # whsec_... from the integration page
KEY = base64.b64decode(SECRET.removeprefix("whsec_"))


def valid(headers, body: bytes) -> bool:
    msg_id, ts = headers["webhook-id"], headers["webhook-timestamp"]
    if abs(time.time() - int(ts)) > 300:
        return False
    digest = hmac.new(KEY, f"{msg_id}.{ts}.".encode() + body, hashlib.sha256).digest()
    expected = base64.b64encode(digest).decode()
    return any(hmac.compare_digest(e.partition(",")[2], expected)
               for e in headers["webhook-signature"].split())


class Receiver(BaseHTTPRequestHandler):
    def do_POST(self):
        body = self.rfile.read(int(self.headers["content-length"]))
        if not valid(self.headers, body):
            self.send_response(401)
        else:
            event = json.loads(body)
            if event["type"].startswith("audit."):
                with open("solidping-audit.ndjson", "a") as out:
                    out.write(json.dumps(event["data"]) + "\n")
            self.send_response(204)
        self.end_headers()


HTTPServer(("0.0.0.0", 8080), Receiver).serve_forever()
```

Placez-le derrière votre reverse proxy HTTPS. Une livraison qui ne reçoit pas de
réponse 2xx est réessayée : un destinataire en panne ne perd rien.

## Seuils d'incident {#incident-thresholds}

Chaque contrôle définit quand ses notifications sont envoyées :

| Réglage | Défaut | Description |
|---------|---------|-------------|
| `confirmationPeriodSeconds` | `120` | Secondes pendant lesquelles le contrôle doit continuer d'échouer avant que l'incident s'ouvre et que `incident.created` soit envoyé. `0` l'envoie au premier échec |
| `recoveryPeriodSeconds` | `120` | Secondes pendant lesquelles le contrôle doit continuer de passer avant que l'incident se résolve et que `incident.resolved` soit envoyé. `0` l'envoie au premier succès |
| `escalationThreshold` | `10` | Résultats en échec qu'un incident compte avant que `incident.escalated` soit envoyé (une fois). Non modifiable |

Les deux périodes acceptent 0 à 2592000 secondes (30 jours). Dans le tableau
de bord elles sont **Confirmation Period** et **Recovery Period** sous
**Incident tracking**. En config as code elles sont `confirmationPeriod` et
`recoveryPeriod`, écrites comme des durées (`2m`). Contrôles à plusieurs
régions, backoff de flap et chronologie travaillée : voir
[Incidents](/features/incidents#thresholds).

### Exemple {#example-1}

Notifier après 5 minutes d'échecs, résoudre après 10 minutes de résultats
passants :

```bash
curl -X PATCH http://localhost:4000/api/v1/orgs/default/checks/{uid} \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"confirmationPeriodSeconds": 300, "recoveryPeriodSeconds": 600}'
```

:::tip Rotations d'astreinte
Pour les plannings de rotation et l'alertage multi-étapes (alerter la personne
suivante si personne ne prend en charge), voir
[Astreinte & Escalade](/features/on-call).
:::

## Tester les notifications {#testing-notifications}

Testez votre configuration de notification :

1. Créez un contrôle pour un endpoint en échec connu
2. Attendez que l'incident se déclenche
3. Vérifiez que les notifications sont reçues
4. Réparez l'endpoint et vérifiez la notification de résolution

Ou utilisez l'API :

```bash
# Send test notification (requires auth)
curl -X POST http://localhost:4000/api/v1/orgs/default/integrations/{uid}/test \
  -H "Authorization: Bearer $TOKEN"
```
