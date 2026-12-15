---
sidebar_position: 9
title: SMS et voix
---

# Alertes SMS et voix

SolidPing notifie les ingénieurs d'astreinte par **SMS** et par **appels vocaux**.
Ce sont les deux canaux qui réveillent quelqu'un de manière fiable à 3 h du matin,
et un appel vocal peut être **acquiteté depuis le clavier du téléphone** sans
déverrouiller l'écran.

## Les deux modes {#the-two-modes}

Une organisation reçoit les SMS de l'une de deux façons, et elle n'a **pas** à
choisir — le premier est le mode par défaut et ne demande aucune configuration.

| Mode | Qui le configure | Qui paie | Expéditeur |
|---|---|---|---|
| **Fourni par le serveur** (défaut) | L'opérateur, une fois, avec les variables d'environnement `SP_SMS_*` | L'instance | Un expéditeur unique à l'échelle de l'instance |
| **Apportez votre propre** (surcharge) | L'organisation, via une intégration Twilio ou SMS Factor | L'organisation, directement auprès de son fournisseur | Le numéro ou l'expéditeur propre à l'organisation |

La résolution se fait **par organisation et par capacité** :

- Une organisation avec sa propre intégration Twilio envoie via celle-ci — SMS *et*
  voix, car un compte Twilio couvre les deux. Elle ne touche jamais aux identifiants
  de l'instance.
- Une organisation sans intégration Twilio mais avec une intégration **SMS Factor**
  activée envoie ses SMS via celle-ci. SMS Factor n'a pas la voix, donc les appels
  utilisent toujours le fournisseur vocal au niveau de l'instance (ou sont
  indisponibles).
- Une organisation sans intégration retombe sur le fournisseur au niveau de
  l'instance.
- Supprimer l'intégration de l'organisation la ramène au mode fourni par le serveur
  lors de l'envoi suivant — ou vers « SMS indisponible » si l'instance n'a pas de SMS
  configuré. **Aucune organisation n'est jamais laissée sans résolution.**

SMS et voix sont résolus **indépendamment**, car les fournisseurs diffèrent :
OVHcloud et SMS Factor vendent du SMS mais n'ont pas d'API vocale. Une instance peut
donc faire tourner OVH pour les SMS et Twilio pour la voix en même temps, ce qui est
la configuration que nous attendons de la plupart des déploiements.

Le mode **effectif** de l'organisation est affiché sur sa page **Integrations**.

## Comment une alerte atteint un téléphone {#how-an-alert-reaches-a-phone}

Il existe deux chemins indépendants par lesquels une alerte atteint un téléphone :

- **Contacts téléphoniques par utilisateur.** Un utilisateur ajoute son propre
  numéro sous **Account → Notifications** et complète un aller-retour de code à
  6 chiffres. Les jetons de canal de sévérité `sms` et `voice` acheminent alors les
  étapes d'escalade vers ce numéro vérifié. C'est le chemin de notification
  d'astreinte.
- **Un canal de destination partagé.** La liste `to_numbers` de la connexion reçoit
  les mêmes notifications diffusées que tout autre canal (abonnements par contrôle,
  cibles `connection` de l'escalade, bouton **Test**). Utile pour un téléphone
  d'équipe ou un poste NOC, et ne nécessite aucune vérification par utilisateur.

L'état de livraison remonte dans les deux modes pour Twilio et OVH, donc
l'historique des notifications affiche l'état propre du fournisseur
delivered / pending / failed — voir [Accusés de livraison](#delivery-receipts).
Les envois SMS Factor ne rapportent aucun accusé de livraison.

## Mode fourni par le serveur {#server-provided-mode}

### Choisir un fournisseur {#choosing-a-provider}

| | Twilio | OVHcloud | SMS Factor |
|---|---|---|---|
| SMS | oui | oui | oui |
| Voix | oui | **non** | **non** |
| Prix indicatif vers la France | ~0,0798 $ / SMS | ~0,054–0,060 € HT / SMS | voir la grille tarifaire de SMS Factor |
| Accusés de livraison | callback par message | un callback au niveau du service | **aucun** |
| Acquittement par réponse SMS | oui | non | non |
| Apportez votre propre, par organisation | oui | non | oui |

OVH et SMS Factor sont moins chers pour le trafic européen ; Twilio est la seule
option pour la voix et pour l'acquittement par réponse SMS. Faire tourner l'un
d'eux pour les SMS et Twilio pour la voix est normal.

### Réglages communs {#common-settings}

| Variable | Défaut | Notes |
|---|---|---|
| `SP_SMS_ENABLED` | `false` | Interrupteur général. Il ne fait que **désactiver** la fonctionnalité — les identifiants restent requis pour l'activer. |
| `SP_SMS_PROVIDER` | `twilio` | `twilio`, `ovh` ou `smsfactor`. |
| `SP_SMS_SENDER` | — | L'expéditeur à l'échelle de l'instance : un numéro E.164 pour Twilio, un expéditeur alphanumérique enregistré ou un numéro court pour OVH, un expéditeur alphanumérique enregistré pour SMS Factor (facultatif là). |
| `SP_SMS_GLOBAL_RUNAWAY_PER_HOUR` | `500` | Plafond horaire à l'échelle de l'instance — voir [Protection des dépenses](#spend-protection). Une valeur négative le désactive. |
| `SP_SMS_ALLOWED_COUNTRIES` | *(vide = tous)* | Indicatifs de pays E.164 séparés par des virgules, p. ex. `33,1,44`. Des refus répétés signalent l'organisation, voir [Sondage des codes de vérification](#verification-code-probing). |

Il n'y a délibérément **aucun expéditeur par organisation** sur ce chemin : les
identifiants partagés envoient sous un même expéditeur pour toutes les organisations.
Une organisation qui a besoin de sa propre marque utilise l'intégration
« apportez votre propre » à la place.

### Twilio comme fournisseur de l'instance {#twilio-as-the-instance-provider}

| Variable | Notes |
|---|---|
| `SP_SMS_TWILIO_ACCOUNT_SID` | L'identifiant de compte `AC…`. |
| `SP_SMS_TWILIO_AUTH_TOKEN` | **Secret.** Environnement/SSM uniquement — jamais journalisé, jamais renvoyé par aucune API. |
| `SP_SMS_TWILIO_REGION` | `us1` (défaut), `ie1`, `au1`… Voir [Région](#region). |
| `SP_SMS_TWILIO_MESSAGING_SERVICE_SID` | Envoie via un Messaging Service (`MG…`) au lieu de `SP_SMS_SENDER`. |
| `SP_SMS_TWILIO_BASE_URL` | Surcharge la base de l'API. Pour un proxy de sortie, et pour pointer les tests vers une fausse API sans qu'aucun chemin de code ne diffère. |

### OVHcloud comme fournisseur de l'instance {#ovhcloud-as-the-instance-provider}

Créez une application sur
[eu.api.ovh.com/createToken](https://eu.api.ovh.com/createToken)
avec les droits `GET`/`POST`/`PUT` sur `/sms/*`.

| Variable | Notes |
|---|---|
| `SP_SMS_OVH_ENDPOINT` | `ovh-eu` (défaut), `ovh-ca` ou `ovh-us`. |
| `SP_SMS_OVH_APPLICATION_KEY` | La clé d'application. |
| `SP_SMS_OVH_APPLICATION_SECRET` | **Secret.** |
| `SP_SMS_OVH_CONSUMER_KEY` | **Secret.** |
| `SP_SMS_OVH_SERVICE_NAME` | Le compte SMS, `sms-xxxxx-1`. |
| `SP_SMS_OVH_BASE_URL` | Surcharge la base d'API déduite de l'endpoint (proxy / tests). |
| `SP_SMS_OVH_DLR_TOKEN` | Le secret du chemin d'accusé de livraison. Facultatif — dérivé du secret JWT s'il n'est pas défini, sans configuration nécessaire. À chaque démarrage, SolidPing enregistre `{SP_BASE_URL}/api/v1/integrations/ovhsms/dlr/{token}` comme `callBack` du compte, ce qui nécessite un `SP_BASE_URL` public (rien n'est enregistré tant qu'il vaut le défaut `localhost`). Pour définir `callBack` à la main dans le panneau OVH plutôt, définissez cette variable pour connaître le jeton. |

Deux particularités d'OVH à connaître avant de déboguer la mauvaise chose :

- **Le décalage d'horloge est un échec d'authentification.** OVH signe les requêtes
  sur *sa propre* horloge. SolidPing récupère `/auth/time` une fois au démarrage et
  conserve le delta, donc un pod décalé de quelques secondes s'authentifie quand
  même. Si vous voyez des `403` francs avec des identifiants dont vous êtes sûr,
  vérifiez que `/auth/time` est joignable.
- **`noStopClause` est toujours envoyé.** Sans lui, OVH ajoute une clause « STOP »
  qui consomme des caractères — pouvant pousser le message dans un second segment
  facturé — et qui est légalement réservée au marketing, ce que l'alerte
  transactionnelle n'est pas.

### SMS Factor comme fournisseur de l'instance {#sms-factor-as-the-instance-provider}

Créez un jeton d'API sur
[my.smsfactor.com/developers/api-tokens](https://my.smsfactor.com/developers/api-tokens).

| Variable | Notes |
|---|---|
| `SP_SMS_SMSFACTOR_TOKEN` | **Secret.** Le jeton d'API. Requis. |
| `SP_SMS_SMSFACTOR_BASE_URL` | Surcharge `https://api.smsfactor.com` (proxy / tests). |

`SP_SMS_SENDER` est le nom d'expéditeur SMS Factor. Il est facultatif : lorsqu'il
est vide, SMS Factor envoie sous son expéditeur par défaut. Lorsqu'il est défini, il
doit contenir de 1 à 11 lettres, chiffres ou espaces (SolidPing refuse sinon de
démarrer), et l'expéditeur doit d'abord être enregistré et approuvé sur votre compte
SMS Factor.

Particularités de SMS Factor :

- Les messages partent avec `pushtype: alert` (transactionnel), jamais comme du
  marketing.
- **Pas d'accusés de livraison.** La requête d'envoi ne transporte aucun callback
  par message et SolidPing n'a pas d'endpoint d'accusé SMS Factor, donc
  l'historique des notifications montre l'envoi comme accepté, sans plus.
- **Filtre anti-doublon.** SMS Factor rejette un message identique envoyé au même
  numéro dans l'heure. Un envoi où chaque numéro a été filtré (invalide, liste
  noire, doublon, flood, limite pays) est rapporté comme un échec avec les
  compteurs retournés par SMS Factor.
- Une campagne tenue **en modération** part quand même : SolidPing la considère
  comme acceptée et ne la retente jamais.

### Voix (Twilio uniquement) {#voice-twilio-only}

La voix a son propre bloc indépendant, donc désactiver les SMS ne rend jamais les
appels muets :

| Variable | Notes |
|---|---|
| `SP_VOICE_ENABLED` | Interrupteur général. |
| `SP_VOICE_FROM_NUMBER` | Identifiant d'appelant E.164. |
| `SP_VOICE_TWILIO_ACCOUNT_SID` / `SP_VOICE_TWILIO_AUTH_TOKEN` | Identifiants. Le jeton est un **secret**. |
| `SP_VOICE_TWILIO_REGION` | Voir [Région](#region). |
| `SP_VOICE_TWILIO_BASE_URL` | Surcharge proxy / test. |

### Règles sur l'identifiant d'expéditeur {#sender-id-rules}

Un expéditeur n'est pas un texte libre. Depuis la **charte AF2M de mars 2026**, un
identifiant d'expéditeur alphanumérique utilisé pour le trafic français doit :

- utiliser **l'alphabet latin et les chiffres uniquement** — pas d'accents, de
  ponctuation, d'emoji ni d'autres caractères spéciaux ;
- **ne pas ressembler à un numéro de téléphone** (pas d'expéditeur tout en chiffres
  ou assimilé à un numéro) ;
- **correspondre à une marque enregistrée** — l'expéditeur doit identifier
  l'organisation émettrice réelle, et les opérateurs rejettent les expéditeurs qui
  usurpent une identité.

D'autres pays ont leurs propres règles (certains interdisent carrément les
expéditeurs alphanumériques, d'autres exigent un pré-enregistrement). Les
recommandations pays de votre fournisseur font autorité.

### Accusés de livraison {#delivery-receipts}

- **Twilio** reçoit un `StatusCallback` par message, signé et validé avec le jeton
  d'authentification du compte.
- **SMS Factor** : aucun. La requête d'envoi ne transporte aucun callback, donc un
  envoi SMS Factor reste à « sent » dans la chronologie.
- **OVH** n'a **aucun champ de callback par tâche** — l'URL de callback est un
  réglage au niveau du service sur le compte SMS, et OVH ne la signe pas. SolidPing
  enregistre donc
  `/api/v1/integrations/ovhsms/dlr/<token>` au démarrage et authentifie l'endpoint
  **par construction** : le jeton est comparé en temps constant, un jeton inconnu
  reçoit un simple `404`, et chaque champ de la charge utile est traité comme une
  entrée non fiable. Le handler est idempotent, car OVH retente.

  Si l'enregistrement au démarrage échoue (identifiants en lecture seule, par
  exemple), définissez la même URL comme callback du compte dans le panneau
  d'administration OVH.

Pour Twilio et OVH, la chronologie des notifications affiche les mêmes états
delivered / pending / failed.

## Mode « apportez votre propre » (Twilio ou SMS Factor par organisation) {#bring-your-own-mode-per-organization-twilio-or-sms-factor}

Une organisation qui veut son propre compte, sa propre identité d'expéditeur ou sa
propre relation de facturation ajoute une **intégration Twilio** — cela reste inchangé
et pleinement pris en charge. Elle surcharge le fournisseur de l'instance pour les SMS
*et* la voix de cette organisation.

Une organisation peut plutôt ajouter une **intégration SMS Factor** (réglages
`token`, `sender`, `to_numbers`, voir
[Notifications](./notifications.md#sms-factor)). Elle surcharge le fournisseur de
l'instance pour les SMS uniquement ; les appels continuent d'utiliser le fournisseur
vocal de l'instance. Quand une organisation a les deux, Twilio l'emporte. Le jeton
est vérifié auprès de SMS Factor (`GET /credits`) à chaque création et à toute
modification qui le change.

OVH n'est proposé qu'au niveau de l'instance.

Le reste de cette section concerne Twilio.

### Prérequis {#prerequisites}

Du côté de Twilio, il vous faut :

1. Un **compte Twilio** (le compte d'essai fonctionne pour tester — voir [Comptes
   d'essai](#trial-accounts) pour les réserves).
2. Un **numéro de téléphone** avec les capacités souhaitées : **SMS** pour les
   alertes texte, **Voice** pour les appels. Un seul numéro peut faire les deux.
3. Votre **Account SID** et votre **Auth Token**.

Du côté de SolidPing :

4. `SP_BASE_URL` défini sur une URL **que Twilio peut joindre depuis l'internet
   public**. Les appels vocaux et les états de livraison sont des callbacks — Twilio
   les récupère sur votre serveur. Par défaut c'est `http://localhost:4000`, que
   Twilio ne peut pas joindre : l'appel est déclenché puis échoue sur le TwiML
   injoignable, et les états de livraison n'arrivent jamais. L'envoi de SMS
   fonctionne toujours, lui.

:::caution Utilisez l'Auth Token, pas une API Key
SolidPing s'authentifie avec le **Account SID (`AC…`) + l'Auth Token primaire**.
Une **API Key / Secret** Twilio (`SK…`) est rejetée à la validation, et de toute
façon elle ne pourrait pas fonctionner : les callbacks entrants sont authentifiés en
validant `X-Twilio-Signature`, que Twilio calcule avec le **jeton d'authentification
du compte**.
:::

### Étape 1 — Obtenir un numéro de téléphone {#step-1--get-a-phone-number}

Dans la [console Twilio](https://console.twilio.com) : **Phone Numbers → Manage →
Buy a number**.

- Filtrez sur les capacités nécessaires — cochez **SMS** et **Voice**.
- Choisissez un numéro dans (ou proche du) pays vers lequel vous notifiez
  l'astreinte. Les routes nationales sont moins chères, délivrent mieux et évitent
  beaucoup de filtrage.
- Certains pays exigent un **paquet réglementaire** approuvé (justificatifs
  d'adresse / d'identité) avant que le numéro puisse être émis ou utilisé. Twilio le
  demande pendant l'achat ; l'approbation est asynchrone.

Vous n'avez **pas** besoin de configurer autre chose sur le numéro — voir
[Étape 4](#step-4--no-webhook-configuration-needed).

:::tip Un numéro ou deux
Un seul numéro peut envoyer des SMS *et* passer des appels. Configurez-le à la fois
comme `from_number` et `voice_from_number`. N'utilisez deux numéros que si vous
voulez que les alertes proviennent d'un identifiant d'appelant distinct, ou si votre
expéditeur SMS est un Messaging Service et votre numéro vocal est séparé.
:::

#### Alternative : un Messaging Service {#alternative-a-messaging-service}

Au lieu d'un numéro émetteur, vous pouvez envoyer les SMS via un **Messaging
Service** (**Messaging → Services**), qui ajoute des pools d'expéditeurs, le sticky
sender et le routage par pays. Configurez son SID (`MG…`) comme
`messaging_service_sid` et laissez `from_number` vide — SolidPing n'accepte
exactement qu'un des deux.

Un Messaging Service couvre uniquement les SMS. Les appels vocaux exigent toujours
`voice_from_number`.

#### Réglages régionaux et réglementaires {#regional-and-regulatory-setup}

Deux réglages font silencieusement tomber les messages s'ils sont erronés. Vérifiez
les deux avant de conclure que SolidPing est en cause :

- **Permissions géographiques.** Twilio bloque les destinations qui ne sont pas
  explicitement activées : **Messaging → Settings → Geo permissions** et
  **Voice → Settings → Geo permissions**. Activez tous les pays où se trouvent vos
  ingénieurs d'astreinte.
- **Enregistrement de l'expéditeur.** Les longs codes américains exigent un
  enregistrement de marque et de campagne **A2P 10DLC** (**Messaging → Regulatory
  Compliance**) — le trafic non enregistré est fortement filtré. D'autres pays ont
  leurs propres règles (identifiants d'expéditeur alphanumériques,
  pré-enregistrement) ; les recommandations pays de Twilio font autorité.

### Étape 2 — Copier les identifiants {#step-2--copy-the-credentials}

Le **Account SID** et l'**Auth Token** se trouvent sur la page d'accueil de la
console Twilio.

Envisagez de créer un **sous-compte** (**Account → Subaccounts**) dédié à SolidPing :
il possède sa propre paire SID/jeton, donc sa rotation ou sa révocation n'affecte
rien d'autre de ce que vous faites tourner sur Twilio, et sa consommation apparaît
sur sa propre ligne de la facture.

### Étape 3 — Créer la connexion dans SolidPing {#step-3--create-the-connection-in-solidping}

**Integrations → New integration → Twilio**, puis remplissez :

| Champ | Requis | Notes |
|---|---|---|
| `account_sid` | oui | Doit commencer par `AC` et faire 34 caractères. |
| `auth_token` | oui | **Secret** — chiffré au repos quand `SP_ENCRYPTION_MASTER_KEY` est défini (voir [Sécurité](./security.md)). Jamais renvoyé par l'API. |
| `region` | non | Quelle édition régionale de Twilio contacter. Vide = US1 (défaut). Voir [Région](#region) plus bas. |
| `from_number` | l'un des deux | Expéditeur SMS, E.164 (`+15551234567`). |
| `messaging_service_sid` | l'un des deux | Expéditeur SMS sous forme de Messaging Service (`MG…`). Exactement un des deux. |
| `voice_from_number` | non | Identifiant d'appelant pour les appels vocaux, E.164. **La voix est désactivée si vide.** |
| `to_numbers` | non | Destinataires partagés pour les envois diffusés, E.164. Laissez vide si vous ne notifiez que des contacts par utilisateur. |

La validation rejette un SID malformé et tout numéro qui n'est pas en
[E.164](https://en.wikipedia.org/wiki/E.164) (`^\+[1-9]\d{6,14}$`) — un `+` initial,
un indicatif pays, pas d'espaces ni de tirets. C'est délibéré : un mauvais numéro
échouerait sinon silencieusement à 3 h du matin plutôt qu'au moment de la
configuration.

Marquez la connexion comme **default** si l'organisation a plus d'une connexion
Twilio — le flux de vérification téléphonique et la notification d'astreinte par
escalade utilisent toujours la connexion par défaut (ou la seule activée).

À chaque **Create** et à toute **Update** qui change l'Account SID, le jeton
d'authentification ou la région, SolidPing fait un appel réel à Twilio
(`GET /2010-04-01/Accounts/{AccountSid}.json`) pour confirmer que les identifiants
fonctionnent réellement avant d'enregistrer. Un enregistrement est refusé — rien
n'est persisté — si Twilio rejette les identifiants, ou si Twilio n'a pas pu être
joint pour les vérifier. C'est délibéré : cela transforme un mauvais copier-coller
en erreur sur le formulaire de configuration, plutôt qu'un échec silencieux lors de
la prochaine occurrence d'incident. Un enregistrement qui ne change que autre chose
(le nom, `from_number`, `voice_from_number`, `to_numbers`) ne fait jamais cet appel.

#### Région {#region}

Les [éditions régionales](https://www.twilio.com/docs/global-infrastructure) de
Twilio donnent à chaque région son propre hôte d'API ainsi que son propre compte,
ses propres identifiants et sa propre résidence des données. `region` choisit quel
hôte SolidPing contacte pour cette connexion — cela ne change rien du côté de Twilio.

- **Vide (défaut) ou `us1`** — le bord global/US1, `api.twilio.com`. C'est ce que
  toute connexion utilisait avant l'existence de ce champ, et cela reste le
  comportement si vous ne le définissez jamais.
- **`ie1`** — Irlande, pour la résidence des données dans l'UE.
- **`au1`** — Australie.
- Tout autre jeton bien formé (deux lettres minuscules + chiffres, à l'image de ce
  que Twilio lui-même utilise dans la console) est aussi accepté — SolidPing ne
  code pas en dur la liste des régions que Twilio prend en charge.

Deux pièges à connaître :

- **Les identifiants sont propres à une région, non portables.** Un compte `ie1` a
  son propre Account SID et son propre Auth Token — un jeton `us1` collé dans une
  connexion `ie1` (ou inversement) ne fonctionnera pas, et la vérification en direct
  des identifiants décrite plus haut refusera de l'enregistrer.
- **La région est choisie à la création du compte Twilio, pas changée ensuite.** Si
  vous avez choisi la mauvaise région dans la console Twilio, la correction est un
  nouveau compte Twilio (ou sous-compte) dans la bonne région, pas la modification
  de `region` sur la connexion SolidPing existante — le SID/jeton que vous avez déjà
  sont cantonnés à l'ancienne région quoi que dise `region` ici.

Utilisez **Test** pour envoyer vers `to_numbers` et confirmer les identifiants de
bout en bout.

### Étape 4 — Aucune configuration de webhook nécessaire {#step-4--no-webhook-configuration-needed}

**Ne configurez pas de webhooks sur le numéro dans la console Twilio.** SolidPing
transmet chaque URL de callback par requête, signée et cantonnée à un seul incident :

| Endpoint | Rôle |
|---|---|
| `POST /api/v1/integrations/twilio/voice` | Renvoie le TwiML énoncé pendant un appel d'alerte. |
| `POST /api/v1/integrations/twilio/voice/gather` | Reçoit le chiffre DTMF qui acquitte l'incident. |
| `POST /api/v1/integrations/twilio/status` | État de livraison des messages et des appels. |

Chaque requête est authentifiée en validant `X-Twilio-Signature` contre le jeton
d'authentification de la connexion ; tout ce qui échoue renvoie `403` sans détail.

Deux conséquences à connaître :

- **`SP_BASE_URL` doit être joignable publiquement.** Sur son défaut
  `http://localhost:4000`, Twilio ne peut pas récupérer le TwiML, donc les appels
  d'alerte se connectent puis échouent, et les états de livraison n'arrivent jamais.
- **La rotation du jeton d'authentification Twilio casse les callbacks** jusqu'à la
  mise à jour de la connexion — Twilio signe avec le nouveau jeton pendant que
  SolidPing valide encore avec l'ancien. Mettez d'abord à jour la connexion, puis
  effectuez la rotation.

Les webhooks « A call comes in » / « A message comes in » propres au numéro sont
sans objet : SolidPing ne gère jamais d'appels ni de SMS entrants sur celui-ci.

## Vérifier un numéro de téléphone {#verify-a-phone-number}

Chaque utilisateur ajoute son propre numéro sous **Account → Notifications → add
contact → Phone (SMS)**, puis demande un code :

- Un code à 6 chiffres arrive par SMS : *« [SolidPing] Your verification code is
  123456 (valid 10 minutes). Msg&data rates may apply. Reply STOP to unsubscribe,
  HELP for help. »*
- Le code est valide **10 minutes**, autorise **5 tentatives**, et peut être renvoyé
  au plus **3 fois par heure** par contact.
- **Un contact téléphonique non vérifié n'est jamais notifié.** C'est ce qui empêche
  une faute de frappe d'envoyer des alertes à un inconnu.

Le code emprunte le fournisseur vers lequel l'organisation se résout. Si aucun mode
n'est disponible — ni intégration d'organisation *ni* SMS au niveau de l'instance —
la demande de code renvoie une erreur de validation nommant le fournisseur manquant.

## Acheminer les sévérités vers le téléphone {#route-severities-to-phone}

Ajoutez les jetons de canal aux sévérités qui doivent notifier l'astreinte :

| Jeton | Effet |
|---|---|
| `sms` | Envoie un SMS à chaque contact téléphonique vérifié de la cible. |
| `voice` | Passe en outre un appel vocal — nécessite un identifiant d'appelant (`SP_VOICE_FROM_NUMBER`, ou `voice_from_number` sur l'intégration propre à l'organisation). |

Une sévérité **sans** filtre de canal continue de signifier « tous les canaux »,
comme avant. Une sévérité ne listant que `email`/`slack` n'est pas affectée par cette
fonctionnalité.

### À quoi ressemble une alerte {#what-an-alert-looks-like}

Un SMS d'escalade est délibérément court :

```text
[SolidPing] acme: Payments API needs attention (escalated). Ack: https://…/ack?token=… Reply STOP to unsubscribe.
```

Le lien `Ack:` est un acquittement signé en un clic — aucune connexion requise.

Chaque corps d'alerte porte le pied de page `Reply STOP to unsubscribe.`. L'inscription
A2P 10DLC américaine déclare que le trafic récurrent comporte un langage de
désinscription, donc le pied de page n'est pas une décoration facultative — voir
[Gestion du désabonnement](#opt-out-handling).

Un appel vocal lit à voix haute l'organisation et le nom du contrôle, puis :

> *Press 4 to acknowledge.*

Appuyer sur **4** acquitte l'incident depuis le téléphone. Toute autre touche
redemande une fois, puis raccroche. Acquitter — au clavier, par lien ou dans le
tableau de bord — annule chaque étape d'escalade en attente, donc plus aucun SMS ni
appel ne part.

## Gestion du désabonnement {#opt-out-handling}

Chaque corps d'alerte porte le pied de page laconique `Reply STOP to unsubscribe.`,
et le premier message qu'un numéro reçoit jamais — le code de vérification — porte la
divulguation plus complète `Msg&data rates may apply. Reply STOP to unsubscribe,
HELP for help.` L'inscription A2P 10DLC américaine déclare que le trafic récurrent
comporte un langage de désinscription, donc ce sont des textes de conformité, pas de
la décoration.

`STOP` lui-même est géré au niveau de la plateforme :

- **Twilio** maintient la liste de désabonnement via sa fonctionnalité Advanced
  Opt-Out. Un envoi vers un numéro désabonné échoue avec l'erreur **21610** ; le
  destinataire doit envoyer `START` pour se réabonner. SolidPing n'a pas de webhook
  SMS entrant qui lui soit propre.
- **OVH** ajouterait normalement sa propre clause STOP, c'est pourquoi SolidPing
  envoie toujours `noStopClause: true` : cette clause est légalement réservée au
  marketing, et elle coûte des caractères (possiblement tout un segment facturé en
  plus) à chaque alerte. Notre propre pied de page porte le langage de désinscription
  à la place.

Le canal SMS Factor (partagé via `to_numbers`) n'envoie pas de pied de page : ses
corps sont les mêmes alertes sans la ligne de désabonnement Twilio. La notification
par utilisateur conserve le pied de page quel que soit le fournisseur.

Acquitter un incident **par réponse SMS** est une capacité réservée à Twilio et
n'est pas offerte sur les chemins OVH ou SMS Factor.

## Protection des dépenses {#spend-protection}

Quatre limites indépendantes protègent contre une boucle d'escalade folle qui vous
facturerait des milliers de messages. Les deux premières s'appliquent à **chaque**
envoi, quel que soit le payeur :

| Garde-fou | Défaut | Surcharge |
|---|---|---|
| SMS par heure, par organisation | 30 | `SP_ENTITLEMENTS_SMS_RUNAWAY_PER_HOUR` |
| Appels vocaux par heure, par organisation | 10 | `SP_ENTITLEMENTS_CALL_RUNAWAY_PER_HOUR` |

Les deux autres protègent les **dépenses de l'instance**, donc ils s'appliquent
**uniquement** aux envois fournis par le serveur. Un envoi « apportez votre propre »
facture le compte Twilio de l'organisation elle-même, donc il ne consomme pas le
plafond à l'échelle de l'instance et n'est pas non plus soumis à la liste
d'autorisation :

| Garde-fou | Défaut | Surcharge |
|---|---|---|
| SMS par heure, à l'échelle de l'instance | 500 | `SP_SMS_GLOBAL_RUNAWAY_PER_HOUR` (négatif désactive) |
| Liste d'autorisation des pays de destination | tous les pays | `SP_SMS_ALLOWED_COUNTRIES` |

Le plafond à l'échelle de l'instance bouche un vrai trou : 200 organisations
respectant chacune un garde-fou de 30/heure par organisation totalisent quand même
6 000 SMS/heure avec *votre* argent. La liste d'autorisation en bouche un autre : un
quota de comptage sous-évalue les destinations chères — la France est autour de
0,05 € tandis que certaines destinations dépassent 0,30 €, un écart d'un facteur six
à quota identique.

Les deux garde-fous d'instance **journalisent** et apparaissent sur la page
**Usage** de l'organisation quand ils refusent un envoi. Ils n'échouent jamais
silencieusement : ce qu'ils abandonnent, ce sont des alertes. Un refus de liste
d'autorisation est une ligne `WARN` portant les premiers chiffres de la destination
(`destinationPrefix`), jamais le numéro complet.

Par-dessus ces quatre garde-fous, les quotas mensuels proviennent des droits de
l'organisation. Un déploiement auto-hébergé est **illimité** par défaut — les
identifiants de l'opérateur paient, donc SolidPing ne les comptabilise pas. Les
offres gérées fixent des plafonds mensuels explicites, visibles sur la page
**Usage** de l'organisation.

Les plafonds mensuels ne comptent que les envois effectués sur les identifiants
**fournis par le serveur**. Un envoi « apportez votre propre » est facturé au compte
Twilio de l'organisation elle-même, donc il ne consomme pas et n'est pas non plus
refusé par le plafond mensuel de SMS ou d'appels : seul le garde-fou horaire par
organisation s'applique à lui. Les modes sont décidés par canal : une intégration
sans numéro vocal passe les appels sur les identifiants du serveur, et ces appels
comptent bien. WhatsApp compte toujours (il n'a pas de mode « apportez votre
propre »).

La première fois qu'un plafond mensuel d'un canal refuse un envoi dans un mois, les
propriétaires et admins de l'organisation reçoivent un e-mail à ce sujet. Les refus
du garde-fou horaire ne l'envoient pas.

### Sondage des codes de vérification {#verification-code-probing}

Les codes de vérification téléphone et WhatsApp sont le moyen le moins cher de
faire envoyer un SMS par une instance, donc ils ont leurs propres limites, par-dessus
celle par contact (3 codes par contact par heure) :

| Limite | Valeur |
|---|---|
| Destinations distinctes recevant un code, par organisation par heure | 5 |
| Idem, quand le compte demandeur a moins de 24 heures | 2 |
| Refus de liste d'autorisation qui signalent une organisation | 3 en 10 minutes |
| Blocage de vérification d'une organisation signalée | 1 heure |

Renvoyer un code vers une destination déjà comptée ne consomme pas de créneau.
Quand les envois d'une organisation heurtent `SP_SMS_ALLOWED_COUNTRIES` 3 fois en
10 minutes — signature habituelle du SMS pumping —, SolidPing journalise un `ERROR`
(« SMS destination probing »), envoie la notification opérateur **SMS destination
probing** (abonnez-vous sous **Server → Notifications**) au maximum une fois par
organisation et par heure, et refuse tout code de vérification de cette organisation
pendant l'heure qui suit. Les utilisateurs voient le message habituel « requested too
recently ». Ces limites sont fixes et locales au processus : un redémarrage les
réinitialise.

## Comptes d'essai {#trial-accounts}

Un compte Twilio d'essai convient pour un premier test de bout en bout, avec trois
réserves :

- Vous ne pouvez envoyer qu'à des **identifiants d'appelant vérifiés** — ajoutez
  d'abord chaque numéro de destination sous **Phone Numbers → Verified Caller IDs**,
  sinon chaque envoi échoue avec l'erreur **21608**.
- Les messages portent un préfixe **« Sent from your Twilio trial account »**, qui
  mange sur le segment SMS.
- Le crédit d'essai est faible ; les appels vocaux le consomment le plus vite.

## Dépannage {#troubleshooting}

| Symptôme | Cause probable |
|---|---|
| `account_sid must be a Twilio Account SID (AC…)` | Un SID d'API Key (`SK…`) a été collé à la place de l'Account SID. |
| `exactly one of from_number or messaging_service_sid is required` | Les deux sont définis, ou aucun des deux. |
| `Twilio rejected these credentials for region <region>` | Le SID/jeton appartiennent à un compte d'une autre région que celle indiquée par `region` — voir [Région](#region). |
| `could not verify Twilio credentials for region <region>` | Twilio était injoignable, a expiré ou a renvoyé une erreur pendant que SolidPing tentait de confirmer les identifiants à l'enregistrement. Réessayez. |
| Erreur Twilio **21608** | Compte d'essai envoyant vers un numéro non vérifié. |
| Erreur Twilio **21606** / **21212** | Le numéro émetteur n'appartient pas à ce compte, ou n'a pas la capacité SMS. |
| Erreur Twilio **21610** | Le destinataire a répondu `STOP` et figure sur la liste de désabonnement. Il doit envoyer `START` pour se réabonner. |
| Erreur Twilio **21408** | Les permissions géographiques bloquent ce pays de destination. |
| SMS envoyé, pas d'appel vocal | `voice_from_number` est vide, `SP_BASE_URL` n'est pas défini, ou la sévérité n'a pas le jeton `voice`. |
| L'appel vocal se connecte mais ne dit rien d'utile, ou les callbacks renvoient 403 | Le jeton d'authentification de la connexion ne correspond plus à celui de Twilio — la validation de signature échoue. |
| Rien d'envoyé, le log dit paging skipped | Le contact n'est pas vérifié, ou aucun mode n'est disponible : ni intégration d'organisation **ni** SMS au niveau de l'instance (`SP_SMS_ENABLED` plus identifiants). |
| SMS d'instance refusé, « country not in allow-list » dans les logs | La destination (ses premiers chiffres sont dans `destinationPrefix`) est hors de `SP_SMS_ALLOWED_COUNTRIES`. Les envois « apportez votre propre » ne sont jamais soumis à cette liste. |
| « verification code was requested too recently » sur un nouveau contact | L'organisation a atteint sa limite de destinations distinctes pour l'heure, ou elle est bloquée après une alerte de sondage de destination SMS. Voir [Sondage des codes de vérification](#verification-code-probing). |
| SMS d'instance refusé, « instance-wide hourly cap exhausted » | `SP_SMS_GLOBAL_RUNAWAY_PER_HOUR` déclenché — des alertes sont abandonnées à l'échelle de l'instance. Consultez la page Usage. |
| `smsfactor rejected the request: status -1` | Le jeton d'API SMS Factor est faux ou révoqué. |
| `smsfactor rejected the request: status -3` | Le compte SMS Factor est à court de crédits. |
| `smsfactor: no recipient reached` | SMS Factor a filtré tous les numéros (invalide, liste noire, doublon dans l'heure, flood ou limite pays) ; l'erreur liste les compteurs. |
| OVH renvoie `403` avec des identifiants dont vous êtes sûr | Décalage d'horloge, ou `/auth/time` injoignable — OVH signe sur sa propre horloge. |
| Les accusés de livraison OVH n'arrivent jamais | Le `callBack` au niveau du service du compte SMS n'est pas défini. SolidPing l'enregistre au démarrage ; définissez-le à la main dans le panneau OVH si cela a échoué. |
| Historique des notifications bloqué à `queued` | Twilio ne peut pas joindre `SP_BASE_URL` pour poster l'état de livraison. |
| Les envois s'arrêtent en plein incident | Un garde-fou horaire a déclenché — voir [Protection des dépenses](#spend-protection). |
