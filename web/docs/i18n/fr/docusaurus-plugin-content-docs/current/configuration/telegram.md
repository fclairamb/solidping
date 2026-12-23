---
sidebar_position: 10
title: Telegram
---

# Alertes Telegram

SolidPing peut page les ingénieurs d'astreinte via **Telegram**, en utilisant directement l'API
officielle des bots. C'est le seul canal push majeur qui ne coûte **rien par
message** : pas de solde Twilio, pas d'approbation de template, pas de palier de
messagerie.

Telegram se situe aux côtés de SMS, de la voix et de WhatsApp comme un **canal
direct** : un utilisateur connecte son propre chat, et les sévérités y sont routées avec le
jeton de canal `telegram`.

## Fonctionnement {#how-it-works}

- **Un bot par installation.** Les identifiants sont au niveau de l'instance, exactement comme
  SMTP — pas par organisation. Un déploiement SaaS en fournit un jeu ; un auto-hébergeur
  fournit les siens. Aucun chemin de code ne diffère.
- **Les utilisateurs se connectent, ils ne vérifient pas.** Un utilisateur clique sur **Connect Telegram** sous
  **Account → Notifications**, ce qui ouvre `t.me/<yourbot>?start=<token>` et il
  appuie sur **Start**. C'est tout — il n'y a aucun code à taper. Appuyer sur Start
  prouve que l'utilisateur contrôle le chat et *constitue* l'opt-in.
- **La désactivation se fait depuis Telegram.** `/stop` (ou `/unlink`) dans le chat, ou
  simplement bloquer le bot, supprime le contact. Les utilisateurs n'ont jamais besoin de
  revenir au tableau de bord pour arrêter les alertes.
- **Les alertes se groupent par incident.** La première alerte d'un incident ancre un
  thread ; les alertes suivantes y répondent, et l'originale est éditée en ✅ lorsque
  l'incident se résout. Le threading est un raffinement : s'il est impossible, l'alerte est
  quand même délivrée en message autonome.
- **Les alertes portent un bouton Acknowledge, et le bot répond aux commandes.** Chaque
  alerte d'incident ouvert est livrée avec un bouton inline **✅ Acknowledge** ; le presser
  accuse réception de l'incident, répond par un toast et réécrit le message en
  « ✅ Acknowledged by … » avec le bouton retiré. Les commandes tapées (`/status`,
  `/incidents`, `/ack`, `/incident`, `/help`) couvrent les parcours de lecture et le
  repli — voir [Commandes dans le chat](#in-chat-commands).

## Étape 1 — Créer les bots avec @BotFather {#step-1--create-the-bots-with-botfather}

:::caution Vous avez besoin de DEUX bots : un pour le dev, un pour la production
Un bot Telegram ne peut détenir qu'exactement **une** URL de webhook. Pointer votre bot de
production vers un hôte de staging casse silencieusement l'alerting de production, et il
n'y a aucun moyen d'avoir les deux à la fois. La séparation dev/prod est une contrainte
de plateforme, pas une convention — créez `YourApp` et `YourApp (dev)` dès le début.
:::

Parlez à [@BotFather](https://t.me/BotFather) et exécutez :

| Commande | Ce qu'il faut définir |
|---|---|
| `/newbot` | Nom et nom d'utilisateur. **Conservez le jeton** — il n'est montré qu'une fois. |
| `/setabouttext` | Court texte affiché sur le profil du bot. |
| `/setdescription` | Ce que les utilisateurs voient avant d'appuyer sur Start. |
| `/setuserpic` | Votre logo. |
| `/setcommands` | Rien — SolidPing enregistre sa propre liste à chaque démarrage. |
| `/setprivacy` | **Enable** (le bot ne voit que les commandes qui lui sont adressées). |
| `/setjoingroups` | **Enable** — voir la note ci-dessous. |
| `/setinline` | **Disable** (SolidPing n'implémente aucune requête inline). |

Vous n'avez **pas** besoin de définir `/setcommands` à la main : SolidPing appelle
`setMyCommands` à chaque démarrage, si bien que le menu correspond toujours aux commandes que
la version en cours implémente réellement. Le définir manuellement ne risque que d'annoncer
une commande qui ne répond à rien — ce qui est pire qu'un menu court.

`/setjoingroups` reste **activé** même si cette version ne prend en charge que les
messages directs par utilisateur. Le routage de groupe est une addition plausible plus tard, et
le laisser activé signifie que l'ajouter serait additif plutôt qu'une ré-enregistrement
cassant du bot.

## Étape 2 — Configurer SolidPing {#step-2--configure-solidping}

**Un jeton de bot suffit.** Tout le reste, SolidPing le déduit lui-même à son
premier démarrage et s'en souvient.

| Réglage | Variable d'environnement | Requis | Secret | Notes |
|---|---|---|---|---|
| Jeton du bot | `SP_TELEGRAM_BOT_TOKEN` | **oui** | **oui** | `123456789:AA…` de @BotFather. C'est *l'* identité du bot. |
| Interrupteur | `SP_TELEGRAM_ENABLED` | non | non | **Laissez-le non défini.** Non défini = auto (activé si et seulement si un jeton est présent) ; `false` = désactivé quoi que le reste soit configuré ; `true` = explicitement activé, mais nécessite quand même un jeton. Un `SP_TELEGRAM_ENABLED=` nu — ce que produit un fichier dotenv — compte comme *non défini*, jamais comme `false`. |
| Nom d'utilisateur du bot | `SP_TELEGRAM_BOT_USERNAME` | non | non | Dédit de `getMe` et persisté. Définissez-le seulement pour sauter cet appel ou en configuration déclarative/GitOps. |
| Secret du webhook | `SP_TELEGRAM_WEBHOOK_SECRET` | non | **oui** | Généré (32 octets aléatoires, base64url) et persisté lorsqu'il n'est pas défini. Définissez-le à la main seulement si autre chose doit aussi le connaître. |
| URL de base de l'API | `SP_TELEGRAM_BASE_URL` | non | non | Remplace `https://api.telegram.org`. Pour un proxy d'egress ou une fake de test. |

Toute la configuration est donc :

```bash
# SECRET
SP_TELEGRAM_BOT_TOKEN=123456789:AAExampleTokenReplaceMe
```

ou, dans le fichier de config :

```yaml
telegram:
  bot_token: "123456789:AAExampleTokenReplaceMe"
```

**`SP_TELEGRAM_BOT_TOKEN` et `SP_TELEGRAM_WEBHOOK_SECRET` sont des secrets** : gardez-les
dans votre magasin de secrets (SSM, Docker secrets, Kubernetes secrets), jamais dans un
fichier de config committé. SolidPing ne les journalise jamais, ne les renvoie jamais depuis
une API et ne les envoie jamais à un navigateur.

### Ce que SolidPing déduit, et où il le conserve {#what-solidping-derives-and-where-it-keeps-it}

Au premier démarrage avec un jeton, **avant de servir toute route**, SolidPing
résout les deux valeurs restantes et les stocke comme paramètres système :

| Paramètre | Secret | D'où il vient |
|---|---|---|
| `telegram.bot_username` | non | Un appel `getMe`, borné à 3 secondes. Jamais effectué autrement que lorsque ni l'environnement ni la base de données ne connaissent le nom d'utilisateur — après le premier démarrage, le démarrage ne fait aucun appel réseau du tout. |
| `telegram.webhook_secret` | **oui** | 32 octets de `crypto/rand`, encodés en base64url. |

L'ordre de résolution pour les deux est **environnement → paramètre stocké → déduit**. Une
valeur explicitement configurée l'emporte toujours et le paramètre stocké est laissé
intact, si bien qu'un opérateur en config GitOps, ou qui place le webhook derrière un
proxy devant connaître le secret, n'est jamais contredit par le serveur.

La création est atomique, si bien que plusieurs pods d'API démarrant en même temps convergent vers
**un seul** secret plutôt que de générer chacun le leur.

:::note Premier démarrage avec seulement un jeton
Si Telegram est injoignable pendant ce premier `getMe`, le démarrage se termine quand même
(dans la borne de 3 secondes) et tout fonctionne sauf la surface de *connexion* :
la route du webhook est active et les alertes vers les chats déjà connectés partent
toujours. Le bouton **Connect Telegram** reste masqué tant que le nom d'utilisateur n'est pas résolu.

Cette résolution ne dépend pas d'être plus chanceux la fois suivante. Le `getMe`
du démarrage est borné à 3 secondes parce qu'il bloque le boot, mais le bootstrap
asynchrone qui suit fait son propre `getMe` avec un budget de 15 secondes — et lorsqu'il
réussit, il **persiste** le nom d'utilisateur. Ainsi le démarrage qui a perdu la course est
aussi celui qui écrit la réponse, et le prochain redémarrage la résout depuis la base de
données sans appel réseau. Un cache DNS froid sur le premier pod d'un cluster suffit à
perdre cette course, et avant que le nom d'utilisateur ne soit persisté de cette façon, le
bouton de connexion pouvait rester masqué indéfiniment.
:::

:::tip Un nom d'utilisateur explicitement configuré est quand même vérifié au démarrage
Lorsque vous *définissez* `SP_TELEGRAM_BOT_USERNAME`, SolidPing appelle `getMe` et
compare. Un décalage est un **avertissement sonore, pas un crash** — un nom d'utilisateur
périmé produit des liens de connexion pointant vers le mauvais bot, ce qui serait sinon un
échec silencieux et parfaitement déroutant (« le lien ouvre un bot qui ne fait rien »). Un
nom d'utilisateur déduit n'a rien avec quoi être en désaccord, donc il n'avertit de rien.
:::

## Commandes dans le chat {#in-chat-commands}

Les commandes fonctionnent dans tout chat **connecté** à un compte SolidPing ; un
chat non connecté reçoit une réponse identique « link your account » pour chaque commande,
si bien que le bot ne peut pas servir à sonder l'existence d'une organisation ou d'un incident.

| Commande | Ce qu'elle répond |
|---|---|
| `/status` | Une ligne sur la santé de l'org — `✅ all 45 checks up` ou `🔥 3 incidents open, 42/45 checks up`. |
| `/incidents` | Les incidents ouverts, du plus ancien au plus récent, chacun en message propre avec un bouton **Acknowledge**. |
| `/ack #42` | Acquitte un incident. Sans numéro, il acquitte l'unique incident ouvert, et liste les candidats lorsqu'il y en a plusieurs. |
| `/incident #42` | État, durée, régions en échec, dernière erreur, et qui l'a acquitté. |
| `/comment your note` | Ajoute un commentaire à un incident. Sans `#42`, il commente l'unique incident ouvert, et liste les candidats lorsqu'il y en a plusieurs. |
| `/help` | La liste des commandes. `/start` sans jeton sur un chat connecté montre la même chose. |
| `/stop` | Déconnecte ce chat (aussi `/unlink`). |
| `/support your question` | Écrit à l'équipe SolidPing. Fonctionne dans **n'importe quel** chat, connecté ou non. Voir [Mode support](#support-mode). |
| `/done` | Termine la conversation de support. |

### Mode support {#support-mode}

Le bot exécute les commandes ; parler à une personne est un choix explicite. `/support`
(avec ou sans message) ouvre une conversation dans la
[boîte de réception support](../features/support-inbox.md) et le confirme dans le chat. À partir de
là, tout ce qui est tapé dans le chat va vers cette conversation, pour que la
personne puisse répondre aux réponses qu'elle reçoit. `/done` la termine, tout comme un
opérateur fermant le thread dans la boîte de réception.

Hors mode support, le texte simple n'est pas enregistré : le bot répond par un court
renvoi vers `/support` et `/help`. Les commandes inconnues reçoivent la réponse « unknown
command » et ne sont jamais enregistrées, dans ou hors du mode support.

### `#42` — la référence courte d'incident {#42--the-short-incident-reference}

Chaque incident porte un numéro court par organisation, à la manière des issues GitHub. Il
est attribué à l'ouverture de l'incident, jamais réutilisé (un incident supprimé garde son
numéro), et c'est la MÊME référence que le tableau de bord, les messages Slack et les
alertes Telegram affichent tous — un numéro lu sur une alerte peut donc être retapé tel
quel en `/ack #42`. Le `#` est optionnel quand vous le tapez.

### Commenter depuis Telegram {#commenting-from-telegram}

`/comment` ajoute une note libre à la timeline d'un incident, et cette note est
**disséquée** vers chaque canal attaché au contrôle en échec — ainsi un intervenant pagé
sur Telegram peut dire au canal Slack ce qu'il a trouvé sans quitter le chat.

```
/comment the central DNS is down, escalating to the network team
/comment #42 restarting the pod
```

Le commentaire est attribué au compte SolidPing auquel ce chat est lié (la seule
identité que la plateforme connaît), avec le prénom Telegram enregistré en parallèle — dans un
chat de groupe, la personne qui tape n'est souvent pas le titulaire du compte, et la timeline le
dit au lieu de créditer discrètement la mauvaise personne.

L'incident cible est résolu exactement comme `/ack` : un `#42` explicite l'emporte ;
sinon l'unique incident ouvert est utilisé ; et lorsque plusieurs sont ouverts, le bot
**les liste au lieu de deviner**. Commenter le mauvais incident est silencieux — la
note finit là où personne ne s'occupant de la vraie panne la lira.

### Acquitter depuis un bouton {#acknowledging-from-a-button}

Une alerte pour un incident ouvert non acquitté porte un bouton inline
**✅ Acknowledge**. Le presser acquitte l'incident, répond au pressage par un toast, et
**réécrit l'alerte** en « ✅ Acknowledged by … at … » avec le bouton retiré — ainsi la
prochaine personne qui fait défiler le chat ne lit pas une page prise en charge comme non
prise en charge. Le presser deux fois, ou sur un incident déjà résolu, rapporte l'état
actuel au lieu d'erreur.

**Attribution.** L'acquittement est crédité au compte SolidPing auquel le
chat est connecté. Dans un groupe, la personne qui a pressé le bouton est souvent quelqu'un
d'autre, aussi la timeline de l'incident enregistre-t-elle en plus
`via Telegram (<prénom>)`. Un mapping complet utilisateur Telegram → membre de l'org n'est pas
encore implémenté.

## Étape 3 — Enregistrer le webhook {#step-3--register-the-webhook}

Les mises à jour entrantes (les commandes, le bouton Acknowledge, les notifications de blocage)
arrivent à :

```text
https://<your-solidping-host>/api/v1/integrations/telegram/webhook
```

**SolidPing l'enregistre pour vous à chaque démarrage**, si bien qu'un déploiement vers un
nouvel hôte — ou un secret de webhook renouvelé — s'auto-répare. L'enregistrement est
délibérément inconditionnel : le `getWebhookInfo` de Telegram renvoie l'`url`
enregistrée mais **jamais** le `secret_token`, donc une comparaison d'URL ne pouvait pas détecter un
secret modifié à URL constante. `setWebhook` est idempotent, donc cela coûte
un appel API par démarrage.

Pour le faire à la main :

```bash
curl -sS "https://api.telegram.org/bot$SP_TELEGRAM_BOT_TOKEN/setWebhook" -d "url=https://solidping.io/api/v1/integrations/telegram/webhook" -d "secret_token=$SP_TELEGRAM_WEBHOOK_SECRET" -d 'allowed_updates=["message","my_chat_member"]'
```

Vérifier ce qui est actuellement enregistré :

```bash
curl -sS "https://api.telegram.org/bot$SP_TELEGRAM_BOT_TOKEN/getWebhookInfo"
```

La route n'existe que lorsque Telegram est configuré — une installation sans
identifiants n'expose aucun endpoint Telegram du tout.

### Sécurité du webhook {#webhook-security}

Chaque `POST` doit porter un en-tête `X-Telegram-Bot-Api-Secret-Token` correspondant à
`SP_TELEGRAM_WEBHOOK_SECRET`. SolidPing le compare en temps constant **avant de
parser le corps**, et répond `403` sans détail pour une valeur manquante ou incohérente.

:::danger Telegram ne signe pas ses payloads
Contrairement au webhook WhatsApp de Meta, il n'y a pas de HMAC sur le corps — **le secret
partagé est la seule ligne de défense** sur un endpoint capable de créer des contacts de
paging. Utilisez au moins 32 octets aléatoires, gardez-le dans votre magasin de secrets, et
renouvelez-le avec le jeton du bot.
:::

## Étape 4 — Les utilisateurs connectent leurs chats {#step-4--users-connect-their-chats}

Chaque utilisateur va à **Account → Notifications**, clique sur **Connect Telegram**,
et appuie sur **Start** dans le chat Telegram qui s'ouvre.

- Le lien de connexion est **à usage unique** et expire après **15 minutes**. Rejouer
  un lien ne fait rien ; le tableau de bord propose un lien frais une fois qu'il a expiré.
- Le bot répond en confirmant la connexion et **en nommant l'organisation**, pour qu'un
  utilisateur qui a connecté le mauvais compte s'en aperçoive immédiatement.
- Connecter à nouveau le même chat met à jour le contact existant au lieu d'ajouter
  un doublon.

:::note Vous ne pouvez pas taper un chat id
Les contacts Telegram ne peuvent pas être créés via l'API générique
`POST /notification-contacts` — cette requête est rejetée. Il n'y a aucun aller-retour de
vérification qui puisse attraper un chat id erroné, donc en accepter un depuis un corps de
requête permettrait à n'importe quel utilisateur de page un inconnu.
:::

## Étape 5 — Router les sévérités vers Telegram {#step-5--route-severities-to-telegram}

Telegram suit la même règle de routage que l'e-mail et le SMS :

| Étape d'escalade | Telegram part-il ? |
|---|---|
| Aucune sévérité attachée | **Oui** — chaque canal que l'utilisateur a connecté est utilisé |
| Sévérité listant `telegram` | **Oui** |
| Sévérité listant d'autres canaux mais pas `telegram` | **Non** |

Ainsi une escalade sans sévérité atteint un chat connecté, et ajouter le
jeton `telegram` à une sévérité est la façon d'y inclure *certaines* sévérités une fois
que vous commencez à les délimiter.

:::note Pourquoi pas jetons explicites uniquement, comme la voix ?
`voice` et `whatsapp` ne partent **que** sur un jeton explicite, parce que chacune de ces
livraisons coûte de l'argent et interrompt brutalement — personne ne devrait découvrir une
surprise d'appel téléphonique. Telegram est gratuit et arrive à l'endroit où l'utilisateur lit
déjà ses alertes, donc connecter le chat est traité comme l'opt-in, exactement
comme l'ajout d'une adresse e-mail.
:::

## Se connecter avec Telegram {#sign-in-with-telegram}

Une fois qu'un utilisateur a connecté son chat, le même bot peut le connecter à son
compte. Définissez le domaine du bot avec `/setdomain` chez @BotFather, puis
`SP_TELEGRAM_LOGIN_ENABLED=true`. Voir [Authentification](authentication.md#telegram).

Activer la connexion fait aussi de chaque chat Telegram déjà connecté par les
utilisateurs un moyen de se connecter à leur compte. Avec cette option, connecter un chat demande le
mot de passe actuel (ou une connexion récente), et le titulaire du compte reçoit un e-mail
lorsqu'un chat est lié.

## Quotas et protection contre l'emballement {#quotas-and-runaway-protection}

Les messages Telegram sont gratuits, donc — contrairement au SMS, à la voix et à WhatsApp — il n'y a
**aucun quota mensuel et aucun compteur d'utilisation** pour ce canal. Mesurer un canal
gratuit serait mesurer pour le plaisir.

Une limite s'applique tout de même :

| Limite | Défaut | Objectif |
|---|---|---|
| `SP_ENTITLEMENTS_TELEGRAM_RUNAWAY_PER_HOUR` | `60` | Garde horaire par organisation contre un contrôle qui bat de l'aile ou une boucle de dispatch cassée |

Les propres limites de Telegram (environ 1 message/seconde par chat et 30/seconde au
total) sont absorbées par la file des tâches ; lorsque Telegram renvoie `429`, SolidPing
honore le `retry_after` qu'il fournit plutôt qu'un backoff générique.

Dépasser le garde saute l'envoi et l'enregistre dans l'historique des notifications ;
il ne fait jamais échouer l'étape d'escalade.

## Dépannage {#troubleshooting}

| Symptôme dans l'historique de livraison | Signification | Correction |
|---|---|---|
| *The Telegram bot was blocked by the user* | L'utilisateur a bloqué le bot ou supprimé le chat | Le contact est automatiquement marqué **Reconnect needed** ; l'utilisateur se reconnecte depuis Account → Notifications |
| *The Telegram chat ID belongs to a bot: enter the ID of a person, group or channel* (`telegram_chat_is_bot`, depuis la v0.78) | Le chat id est celui d'un bot, à qui Telegram ne laisse jamais un bot écrire | Utilisez l'id d'une personne, d'un groupe ou d'un canal |
| *The Telegram chat no longer exists* | Le chat id ne résout plus | Comme ci-dessus — le contact doit être reconnecté |
| *Telegram bot credentials are invalid* | Le jeton du bot est faux ou a été révoqué | Ré-émettez-le avec `/revoke` puis `/token` chez @BotFather et mettez à jour `SP_TELEGRAM_BOT_TOKEN` |
| *Rate limited by Telegram* | Telegram a throtté l'envoi | Transitoire ; la répétition suivante de l'escalade honore le propre `retry_after` de Telegram |
| *Telegram is not configured on this instance* | Pas de jeton de bot, ou `SP_TELEGRAM_ENABLED=false` | Vérifiez `SP_TELEGRAM_BOT_TOKEN` ; assurez-vous que `SP_TELEGRAM_ENABLED` est non défini ou `true` |
| *Hourly Telegram runaway guard reached* | Trop d'envois pour une org en une heure | Généralement un contrôle qui bat de l'aile ; n'augmentez `SP_ENTITLEMENTS_TELEGRAM_RUNAWAY_PER_HOUR` qu'une fois que vous savez pourquoi |
| Le bouton **Connect Telegram** n'apparaît jamais | Le nom d'utilisateur du bot n'est pas encore résolu — le premier `getMe` a échoué | Redémarrez : le démarrage qui a échoué persiste le nom d'utilisateur une fois son `getMe` asynchrone réussi, donc le suivant le récupère. S'il survit à un redémarrage, vérifiez l'accès sortant à `api.telegram.org`, ou définissez `SP_TELEGRAM_BOT_USERNAME` explicitement pour sauter l'appel |
| Rien ne se passe après avoir appuyé sur Start | Le webhook ne vous atteint pas | `getWebhookInfo` montre `last_error_message` ; vérifiez l'URL, le TLS, et que le secret correspond |
| Les alertes s'arrêtent après un changement de nom d'hôte | L'ancienne URL de webhook est encore enregistrée | Redémarrez SolidPing (il se ré-enregistre) ou rejouez l'appel `setWebhook` ci-dessus |

### Renouveler le jeton du bot {#rotating-the-bot-token}

`/revoke` chez @BotFather invalide le jeton courant et en émet un nouveau.
Mettez à jour `SP_TELEGRAM_BOT_TOKEN`, redémarrez, et confirmez que le log de démarrage dit
`Telegram bot ready`. Les chats déjà connectés ne sont pas affectés — les chat ids
appartiennent à l'identité du bot, pas au jeton.

### Renouveler le secret du webhook {#rotating-the-webhook-secret}

Si le secret est **déduit** (défaut), supprimez le paramètre système en tant que
super-admin et redémarrez :

```bash
curl -sS -X DELETE -H "Authorization: Bearer $TOKEN" \
  'https://<your-solidping-host>/api/v1/system/parameters/telegram.webhook_secret'
```

Le prochain démarrage en génère un frais, le persiste, et le pousse vers Telegram avec
`setWebhook` — ce qui arrive désormais inconditionnellement, si bien que le nouveau secret
atterrit réellement. (Avant ce correctif, un secret changeant à URL constante n'était
jamais ré-enregistré et Telegram continuait d'échoer l'ancien, 403 sur chaque mise à jour.)

Si le secret est **explicitement configuré**, changez `SP_TELEGRAM_WEBHOOK_SECRET`
et redémarrez ; le paramètre stocké, s'il existe, est laissé intact.

### Ré-déduire le nom d'utilisateur du bot {#re-deriving-the-bot-username}

Supprimez le paramètre `telegram.bot_username` de la même manière et redémarrez — le
prochain démarrage le re-récupère avec `getMe`.

## Limites de la version actuelle {#limits-of-the-current-version}

- **Webhook uniquement.** SolidPing ne prend pas en charge le long-polling (`getUpdates`), si bien qu'une
  installation auto-hébergée sans URL HTTPS publiquement joignable ne peut pas utiliser
  Telegram aujourd'hui. C'est un choix délibéré, pas un oubli — mais c'est un vrai manque pour
  un produit OSS, et le long-polling est candidat pour une suite.
- **Messages directs uniquement.** Pas encore de routage de groupe ou de canal (`/setjoingroups`
  reste activé pour que l'ajouter plus tard soit additif). Utiliser un lien de connexion dans un
  groupe est refusé avec une note invitant à ouvrir un chat direct à la place — et le lien n'est
  *pas* consommé, donc le même fonctionne toujours en DM.
- **Pas de bot apporté par l'organisation** — les identifiants sont au niveau de l'instance.
- **Pas de `/mute` ni de `/snooze`, et pas d'acquittement par réponse dans un thread.**
  Acquittez avec le bouton inline ou `/ack #42`.
- Les abonnés aux pages de statut ne peuvent pas s'abonner via Telegram.

Vous cherchez un canal au niveau de l'org vers un groupe ou un canal avec votre propre bot ? Voir
[Telegram (votre propre bot)](./notifications.md#telegram-your-own-bot) — cette page couvre uniquement le
bot de canal direct au niveau de l'instance.
