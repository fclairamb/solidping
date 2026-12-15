---
sidebar_position: 8
title: WhatsApp
---

# Alertes WhatsApp

SolidPing peut notifier les ingénieurs d'astreinte via **WhatsApp**, en utilisant directement
l'API WhatsApp Business Cloud de Meta — sans Business Solution Provider (BSP) intermédiaire,
ni marge de revente par message.

WhatsApp est généralement moins cher que le SMS, est bien plus fiable à l'international, et est
l'application de messagerie principale pour une grande part du monde. Il s'ajoute au SMS et à la
voix comme un **canal direct** : un utilisateur vérifie son propre numéro, et les sévérités
peuvent y être routées avec le jeton de canal `whatsapp`.

## Fonctionnement {#how-it-works}

- **Un WhatsApp Business Account (WABA) par installation.** Les identifiants sont au niveau de
  l'instance, exactement comme SMTP — et non par organisation. Un déploiement SaaS fournit un
  jeu ; un auto-hébergeur fournit le sien. Aucun chemin de code ne diffère.
- **Les utilisateurs s'abonnent par numéro.** Un utilisateur ajoute un contact WhatsApp sous
  **Account → Notifications** et effectue un aller-retour de code. Cette vérification est à la
  fois la preuve d'accessibilité et l'enregistrement du consentement exigé par Meta pour
  recevoir des messages initiés par une entreprise. Un contact WhatsApp est délibérément
  **séparé** d'un contact téléphone SMS, même lorsque les chiffres sont identiques : consentir au
  SMS n'est pas consentir à WhatsApp.
- **Modèles uniquement.** Les alertes sont initiées par l'entreprise, et WhatsApp ne distribue
  pas de texte libre en dehors d'une fenêtre de service client de 24 heures. SolidPing n'envoie
  donc que des modèles de messages pré-approuvés.
- **Les statuts de livraison reviennent via un webhook**, de sorte que l'historique des
  notifications montre `sent` → `delivered` → `read`, ou un échec avec la raison de Meta.

## Prérequis {#prerequisites}

Il vous faut, côté Meta :

1. Une **application Meta** de type *Business*, avec le produit **WhatsApp** ajouté.
2. Un **WhatsApp Business Account (WABA)** et un **numéro de téléphone émetteur**. Meta fournit
   un numéro de test gratuit pour le développement ; la production nécessite un vrai numéro que
   vous contrôlez et qui n'est pas actuellement enregistré sur un compte WhatsApp personnel.
3. Un **jeton d'accès permanent d'utilisateur système** avec la permission
   `whatsapp_business_messaging`. Le jeton de 24 heures affiché dans le tableau de bord
   développeur ne sert qu'aux tests manuels — un serveur en fonctionnement a besoin d'un jeton
   permanent, créé sous **Business Settings → Users → System users**.
4. Deux **modèles de messages approuvés** (voir ci-dessous). L'approbation est asynchrone et
   prend généralement de quelques minutes à quelques heures.

:::note
L'approbation des modèles est un **prérequis hors ligne**. SolidPing ne crée jamais
de modèles pour vous : la revue de Meta est asynchrone, de sorte qu'une création au démarrage
ajouterait une exigence de jeton à portée d'écriture sans aucun bénéfice de latence. Si un modèle
est manquant, en pause ou désactivé, l'envoi est enregistré comme un échec de livraison traité
(« WhatsApp message template unavailable ») et l'escalade passe à l'étape suivante — cela ne fait
jamais planter le serveur.
:::

## Étape 1 — Créer les modèles {#step-1--create-the-templates}

Créez les deux modèles dans **WhatsApp Manager → Message templates**, dans la langue que vous
configurez comme `template_language` (défaut `en`).

### Modèle d'alerte {#alert-template}

- **Nom** : `solidping_alert`
- **Catégorie** : **Utility**
- **Corps** (quatre variables) :

  ```text
  Alert: {{1}} is now {{2}}. Please check your SolidPing dashboard for more information.
  Detail: {{3}}
  Organization: {{4}}. Sent automatically by the SolidPing monitoring platform.
  ```

| Variable | Signification | Exemple |
|---|---|---|
| `{{1}}` | Nom du contrôle ou de l'incident | `Payments API` |
| `{{2}}` | Nouvel état | `DOWN` / `ESCALATED` / `RESOLVED` |
| `{{3}}` | Ligne de détail | `connection refused` |
| `{{4}}` | Slug de l'organisation | `acme` |

- **Boutons** : un bouton **URL**, de type **dynamique** :

  | Champ | Valeur |
  |---|---|
  | Type | Visit website → **Dynamic** |
  | Texte du bouton | `Open check` |
  | URL | `https://solidping.example.com/d/` + `{{1}}` |
  | Exemple d'URL | `orgs/acme/checks/1f0b…` |

  Remplacez `solidping.example.com` par l'URL de base de **votre** installation — le
  même hôte que celui qui sert le tableau de bord. SolidPing remplit `{{1}}` avec
  `orgs/{organization}/checks/{check uid}`, si bien que le bouton amène le destinataire
  directement sur la page du contrôle tombé en panne.

  Via l'API WABA (`POST /{waba-id}/message_templates`), il s'agit d'un composant de plus à côté
  du corps :

  ```json
  {
    "type": "BUTTONS",
    "buttons": [
      {
        "type": "URL",
        "text": "Open check",
        "url": "https://solidping.example.com/d/{{1}}",
        "example": ["https://solidping.example.com/d/orgs/acme/checks/1f0b"]
      }
    ]
  }
  ```

  À la livraison, SolidPing ajoute le composant bouton à celui du corps, avec le chemin comme
  unique paramètre :

  ```json
  {
    "type": "button",
    "sub_type": "url",
    "index": "0",
    "parameters": [{ "type": "text", "text": "orgs/acme/checks/1f0b…" }]
  }
  ```

:::caution Le modèle d'alerte n'est pas portable entre installations
Un bouton URL WhatsApp n'est **pas** un lien libre. Meta fige le préfixe lorsqu'il
approuve le modèle et autorise exactement **une** variable après celui-ci. L'URL de base
réside donc dans *votre modèle approuvé*, pas dans la configuration de SolidPing —
il n'existe aucun réglage `whatsapp.alert_button_base`, et il n'y en aura délibérément jamais.
Chaque installation crée son propre `solidping_alert` avec son propre hôte,
exactement comme elle crée déjà ses propres modèles sur son propre WABA.
:::

:::tip Le bouton est facultatif — l'ajouter nécessite une nouvelle approbation
Si `solidping_alert` est déjà approuvé **sans** bouton, le modifier démarre
une nouvelle revue Meta qui peut prendre des heures et peut être rejetée. Rien ne casse entre-temps
: le modèle limité au corps continue de distribuer les alertes exactement comme avant.
Ajoutez le bouton quand vous êtes prêt, et les alertes porteront le lien dès que
la modification sera approuvée.

Pour la même raison, le lien est du meilleur effort : si SolidPing ne peut pas résoudre
l'organisation d'un incident, il envoie l'alerte **sans** le bouton plutôt qu'avec un lien pointant
au mauvais endroit.
:::

:::caution Trois règles que le corps doit satisfaire
WhatsApp Manager rejette un corps qui :

1. **commence ou finit par un placeholder** ;
2. contient **deux placeholders adjacents** (`{{1}} {{2}}` sans rien entre eux) ;
3. possède **trop de variables pour sa longueur** — l'erreur indique *"This template
   has too many variables for its length. Reduce the number of variables or
   increase the message length."*

La règle 3 est celle qui surprend : quatre variables nécessitent une quantité non négligeable de
prose autour. Un corps laconique tel que
`Alert: {{1}} is now {{2}}.` / `Detail: {{3}}` /
`Organization: {{4}}. Sent by SolidPing.` est **rejeté** bien qu'il
satisfasse les règles 1 et 2. Le corps ci-dessus est suffisamment rembourré pour passer ; si vous
le raccourcissez, gardez un rapport entre texte statique et placeholders à peu près comparable.

SolidPing ne se soucie que de l'**ordre et du nombre** des variables, jamais des mots autour, de
sorte que vous êtes libre de reformuler le texte statique (ou de le traduire) tant que les quatre
placeholders restent dans l'ordre indiqué, qu'aucun n'est le premier ou le dernier élément du
corps, et que le corps reste assez long pour la règle 3.
:::

Un seul modèle couvre **down, escalated et resolved** parce que l'état est une
variable. Ne créez pas trois modèles séparés — chacun est une approbation distincte à maintenir.

### Modèle de vérification {#verification-template}

- **Nom** : `solidping_verify`
- **Catégorie** : **Authentication**

:::danger Les modèles Authentication nécessitent une entreprise vérifiée
Meta refuse de créer **tout** modèle de catégorie Authentication tant que votre
portefeuille d'entreprise n'a pas terminé la **vérification d'entreprise**, avec l'erreur trompeuse
*"This WhatsApp business account does not have permission to create
message template"* — alors que les modèles Utility se créent sans problème sur le même WABA
quelques minutes plus tôt. Rien n'est faux dans le modèle ; le compte n'est simplement pas encore
vérifié.

Terminez d'abord la vérification (Business settings → Security Center → Business
Verification). Une fois passée, le même modèle est créé **et approuvé en quelques secondes**.
D'ici là, la vérification d'un contact WhatsApp ne peut pas fonctionner du tout, planifiez donc la
vérification bien avant votre déploiement.
:::

Les modèles Authentication ne sont pas libres : Meta fournit le texte du corps et
**exige un bouton copy-code**. SolidPing envoie le code à 6 chiffres deux fois — une fois comme
variable du corps et une fois comme paramètre du bouton — ce qui est la seule forme que Meta
accepte pour cette catégorie. Se tromper sur la forme du modèle est la cause la plus fréquente
d'envois de vérification échouant avec l'erreur **132000**
(incompatibilité composant/paramètre), créez-le donc exactement comme ci-dessous.

**Dans WhatsApp Manager (chemin UI) :**

1. **New template → Category: Authentication → One-time Passcode**.
2. Sous **Code delivery setup**, sélectionnez **Copy code**. C'est important : le formulaire
   propose par défaut **Zero-tap autofill**, qui (a) vous oblige à accepter les conditions
   d'utilisation de WhatsApp Business et (b) exige un **nom de package** Android et un
   **haché de signature d'application** — dont aucun n'existe pour une application web.
   *One-tap autofill* a la même exigence d'application Android. Seul **Copy code** correspond à ce
   que SolidPing envoie.
3. Laissez le corps tel que fourni par Meta (la case *Add security
   recommendation* est cochée par défaut et il est bon de la garder).
4. Facultativement, cochez **Add expiration time for the code** et réglez `10` minutes,
   conformément au TTL du code de SolidPing.

:::note Zero-tap n'est pas une option pour SolidPing
Zero-tap et one-tap autofill livrent le code directement dans *votre application Android*
via un intent de broadcast, de sorte qu'ils sont réservés à Android et exigent un APK que vous
contrôlez. Ils sont sans objet pour un tableau de bord web, et les destinataires non Android
retombent de toute façon sur un bouton copy-code.
:::

**Via l'API WABA (`POST /{waba-id}/message_templates`) :**

```json
{
  "name": "solidping_verify",
  "category": "AUTHENTICATION",
  "language": "en",
  "components": [
    { "type": "BODY", "add_security_recommendation": true },
    { "type": "FOOTER", "code_expiration_minutes": 10 },
    {
      "type": "BUTTONS",
      "buttons": [
        { "type": "OTP", "otp_type": "COPY_CODE", "text": "Copy code" }
      ]
    }
  ]
}
```

Le bouton `"type": "OTP"` avec `"otp_type": "COPY_CODE"` est obligatoire. Un
modèle d'authentification limité au corps — créé sans ce composant de boutons —
sera approuvé mais rejetera chaque envoi que SolidPing effectue.

**Ce que SolidPing envoie à la livraison** (pour que vous puissiez faire correspondre le modèle à
cela) :

```json
{
  "messaging_product": "whatsapp",
  "recipient_type": "individual",
  "to": "15551234567",
  "type": "template",
  "template": {
    "name": "solidping_verify",
    "language": { "code": "en" },
    "components": [
      { "type": "body", "parameters": [{ "type": "text", "text": "123456" }] },
      {
        "type": "button",
        "sub_type": "url",
        "index": "0",
        "parameters": [{ "type": "text", "text": "123456" }]
      }
    ]
  }
}
```

Le composant bouton utilise `sub_type: "url"` à l'envoi même si le
modèle déclare un bouton `OTP` / `COPY_CODE` — c'est la représentation côté envoi
documentée par Meta pour les boutons copy-code, pas une incompatibilité.

Les deux noms sont configurables si votre WABA utilise déjà une convention de nommage.

## Étape 2 — Configurer SolidPing {#step-2--configure-solidping}

Tous les réglages sont des variables d'environnement (ou le bloc `whatsapp:` équivalent dans
le fichier de configuration). **`SP_WHATSAPP_ACCESS_TOKEN` et `SP_WHATSAPP_APP_SECRET` sont
des secrets** : gardez-les dans votre magasin de secrets (SSM, Docker secrets, Kubernetes
secrets), jamais dans un fichier de configuration versionné. SolidPing ne les journalise jamais,
ne les renvoie jamais depuis une API et ne les envoie jamais à un navigateur.

```bash
SP_WHATSAPP_ENABLED=true
# permanent system-user token (SECRET)
SP_WHATSAPP_ACCESS_TOKEN=EAAG...
# numeric id, not the phone number
SP_WHATSAPP_PHONE_NUMBER_ID=123456789012345
# optional, diagnostics only
SP_WHATSAPP_WABA_ID=987654321098765
# signs inbound webhooks (SECRET)
SP_WHATSAPP_APP_SECRET=abcdef0123456789
SP_WHATSAPP_WEBHOOK_VERIFY_TOKEN=a-long-random-string
```

Surcharges facultatives :

```bash
# pinned Graph API version
SP_WHATSAPP_API_VERSION=v23.0
SP_WHATSAPP_ALERT_TEMPLATE=solidping_alert
SP_WHATSAPP_VERIFY_TEMPLATE=solidping_verify
SP_WHATSAPP_TEMPLATE_LANGUAGE=en
# override the Graph API base
SP_WHATSAPP_BASE_URL=
```

```yaml
whatsapp:
  enabled: true
  access_token: EAAG...
  phone_number_id: "123456789012345"
  waba_id: "987654321098765"
  app_secret: abcdef0123456789
  webhook_verify_token: a-long-random-string
  api_version: v23.0
  alert_template: solidping_alert
  verify_template: solidping_verify
  template_language: en
```

La fonctionnalité est **désactivée tant que les trois** : `enabled`, `access_token` et
`phone_number_id` ne sont pas définis. À moins que cela, le tableau de bord masque entièrement le
type de contact WhatsApp — il ne propose pas un canal qui ne peut pas distribuer.

:::tip Pourquoi la version de l'API est épinglée
`api_version` a pour défaut une version spécifique de la Graph API plutôt que de suivre la
plus récente. Un déploiement de version Meta peut changer la sémantique des payloads ; l'épinglage
signifie que vous l'incrémentez délibérément, après re-test, au lieu de découvrir le changement
pendant une panne.
:::

`SP_WHATSAPP_BASE_URL` existe pour deux cas légitimes : placer Meta derrière un proxy d'egress, et
pointer une installation de staging vers une fausse Graph API pour des tests de bout en bout.
Laissez-le vide en production.

## Étape 3 — Souscrire le webhook {#step-3--subscribe-the-webhook}

Les statuts de livraison et les réponses entrantes arrivent sur :

```text
https://<your-solidping-host>/api/v1/integrations/whatsapp/webhook
```

Dans le tableau de bord de l'application Meta, sous **WhatsApp → Configuration → Webhook** :

1. **Callback URL** : l'URL ci-dessus.
2. **Verify token** : la même chaîne que `SP_WHATSAPP_WEBHOOK_VERIFY_TOKEN`.
3. Cliquez sur **Verify and save**. Meta effectue un handshake `GET` ; SolidPing renvoie
   le challenge uniquement lorsque le jeton correspond.
4. Souscrivez au champ **`messages`**.

La route n'existe que lorsque WhatsApp est configuré — une installation sans
identifiants n'expose aucun endpoint WhatsApp.

### Sécurité du webhook {#webhook-security}

Chaque `POST` doit porter un en-tête `X-Hub-Signature-256` valide : un HMAC-SHA256 du
corps de requête brut exact, keyé par le secret de votre application. SolidPing le valide
**avant d'analyser le corps**, et répond `403` sans détail en cas de signature manquante,
malformée ou non correspondante. C'est la seule chose qui sépare un endpoint public d'un appelant
anonyme écrivant dans vos enregistrements de livraison — si `app_secret` est faux, chaque webhook
échoue silencieusement à la validation de signature, et les statuts de livraison cessent simplement
de se mettre à jour.

## Étape 4 — Les utilisateurs ajoutent leur numéro {#step-4--users-add-their-numbers}

Chaque utilisateur se rend sous **Account → Notifications → + Add method → WhatsApp**, saisit
son numéro au format international **E.164** (`+15551234567`), et clique sur
**Verify**. Il reçoit un code à 6 chiffres via WhatsApp et le saisit en retour.

Tant qu'un contact n'est pas vérifié, il n'est **jamais** sollicité. Les codes expirent après 10
minutes, autorisent 5 tentatives, et sont limités à 3 envois par heure et par contact.

## Étape 5 — Router les sévérités vers WhatsApp {#step-5--route-severities-to-whatsapp}

Ajoutez le jeton de canal `whatsapp` aux sévérités qui doivent notifier via
WhatsApp. Comme `voice`, WhatsApp n'est utilisé que sur un jeton **explicite** — une
escalade sans sévérité attachée n'enverra pas de messages WhatsApp. C'est délibéré : un
utilisateur qui s'est abonné pour les notifications critiques ne doit pas être sollicité pour
tout.

## Quotas et protection anti-emballement {#quotas-and-runaway-protection}

Deux limites indépendantes s'appliquent :

| Limite | Défaut | Objectif |
|---|---|---|
| Droit `maxWhatsappPerMonth` | illimité (auto-hébergé), fixé par le plan sur le service hébergé | Plafond mensuel par organisation, affiché sous **Organization → Usage** |
| `SP_ENTITLEMENTS_WHATSAPP_RUNAWAY_PER_HOUR` | `30` | Garde-fou horaire par organisation contre une boucle d'escalade défectueuse |

Les installations auto-hébergées sont illimitées par défaut — vous payez Meta directement, donc
SolidPing ne vous compte pas. Sur le service hébergé, le plafond mensuel vient avec le plan : 5 messages sur Free, 50 sur Starter, 150 sur Pro et 500 sur Scale. Le garde-fou horaire anti-emballement s'applique toujours, car un
bug ne doit pas pouvoir gonfler une facture sans bornes.

Dépasser l'une ou l'autre limite saute l'envoi et l'enregistre dans l'historique des
notifications ; cela ne fait jamais échouer l'étape d'escalade.

## Dépannage {#troubleshooting}

| Symptôme dans l'historique de livraison | Signification | Correctif |
|---|---|---|
| *WhatsApp message template unavailable* | Modèle manquant, en pause, désactivé, ou les paramètres ne correspondent pas à sa définition | Vérifiez le statut du modèle dans WhatsApp Manager ; un modèle peut être mis en pause automatiquement après un retour utilisateur négatif |
| *Recipient is not on WhatsApp* | Le numéro n'est pas un utilisateur WhatsApp joignable (code Meta 131026) | Faites ré-ajouter le bon numéro par l'utilisateur |
| *WhatsApp rejected the message we built* | Code Meta 131051 — un type de message non pris en charge ou une forme de composant que le modèle approuvé ne déclare pas | Un problème côté SolidPing ou de forme du modèle, **pas** un mauvais numéro. Revérifiez le modèle par rapport à « Ce que SolidPing envoie à la livraison » ci-dessus |
| *Outside the 24-hour WhatsApp session window* | Code Meta 131047 — un message hors modèle nécessitait une fenêtre de session ouverte | Ne devrait pas se produire en v1 (modèles uniquement) ; signalez-le si vous le voyez |
| *Rate limited by WhatsApp (messaging tier cap)* | Meta a limité l'envoi — limite de requêtes de l'application, palier de messagerie WABA, ou pacing d'engagement par utilisateur (code 131049) | Transitoire. Augmentez le palier de messagerie en accroissant le volume noté pour sa qualité ; la prochaine répétition d'escalade peut réussir. **Pas** le signe d'un mauvais numéro de destinataire |
| *WhatsApp credentials expired* | Le jeton d'accès est expiré, révoqué, ou manque de `whatsapp_business_messaging` | Ré-émettez le jeton permanent d'utilisateur système |
| *WhatsApp is not configured on this instance* | L'interrupteur est désactivé, ou un identifiant manque | Vérifiez `SP_WHATSAPP_ENABLED`, `SP_WHATSAPP_ACCESS_TOKEN`, `SP_WHATSAPP_PHONE_NUMBER_ID` |
| Les statuts ne dépassent jamais `sent` | Le webhook ne distribue pas | Revérifiez l'URL de callback, le verify token, la souscription `messages`, et que `app_secret` correspond à l'application |

## Limites de la version actuelle {#limits-of-the-current-version}

- Pas de bring-your-own-WABA par organisation — les identifiants sont au niveau de l'instance.
- Les réponses entrantes sont acceptées et journalisées, mais ne portent aucune commande : vous ne
  pouvez pas reconnaître un incident en répondant (utilisez le lien d'accusé SMS ou le tableau de
  bord).
- Pas de messages riches ou interactifs, ni de relances libres dans la fenêtre de session de
  24 heures.
- Les abonnés de pages de statut ne peuvent pas s'abonner via WhatsApp.
