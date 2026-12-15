---
sidebar_position: 20
title: Boîte de réception support
---

# Boîte de réception support

Chaque canal entrant détenu par SolidPing abandonnait tout ce qui n'était pas
une commande reconnue. Une personne qui répondait à une alerte — pour poser une
question, signaler un problème, dire que la page était une fausse alerte —
parlait à un trou noir : personne n'était notifié, rien n'était stocké, et il
n'existait aucune surface dans le produit où ce message pouvait être lu.

La boîte de réception support est là où ce trafic atterrit désormais.

**La capture est l'invariant.** Si un humain l'a envoyé et que le système n'a
pas pu agir dessus, c'est enregistré. Un échec de capture ne peut jamais casser
le canal d'où il provient : le webhook renvoie toujours son `2xx` normal et le
parcours d'alerte est intact. Les échecs sont journalisés en `WARN` et
comptés, jamais avalés en silence.

## Où elle se trouve {#where-it-lives}

`/d/support` — une route **sans lien**. Il n'y a aucune entrée de navigation
nulle part ; vous y accédez en saisissant l'URL. Cela garde un outil réservé
aux opérateurs hors de la barre latérale de chaque client, sans application
admin séparée.

Une route cachée n'est pas un contrôle d'accès. Chaque endpoint sous
`/api/v1/support` exige le rôle de **super admin**, et la page affiche
« Permission Denied » pour quiconque d'autre. Considérez l'URL comme
publiquement connue.

## Ce qui est capturé {#what-gets-captured}

| Canal | Capturé | Notes |
|---|---|---|
| WhatsApp | Chaque message entrant | Les messages non textuels enregistrent un corps de substitution et le vrai type. |
| Telegram | `/support` et ce qui suit | L'expéditeur s'inscrit avec `/support [message]` ; chaque message après cela rejoint le fil jusqu'à ce qu'il envoie `/done` ou que le fil soit fermé. En dehors de cela, la prose reçoit un renvoi vers `/support` et n'est **pas** capturée, et les commandes (connues ou non) ne sont jamais capturées. Voir [Mode support](../configuration/telegram.md#support-mode). |
| SMS | Réponses entrantes | `STOP`, `START`, `HELP` et les autres mots-clés des opérateurs ne sont **jamais** capturés : ils portent une signification légale, l'Advanced Opt-Out de Twilio les gère, et les classer comme tickets enterrerait une vraie désinscription. |
| Slack | Messages directs au bot | Nécessite le scope `im:history` — voir la [note de réinstallation](../configuration/notifications.md#direct-messages-and-the-support-inbox). Les messages de salon et les mentions `@SolidPing` restent inchangés. |
| Discord | Messages directs au bot | Requiert l'intention de gateway `DIRECT_MESSAGES`, qui n'exige pas de réautorisation. Discord ne délivre un DM que si l'utilisateur peut en ouvrir un avec le bot (serveur partagé ou interaction antérieure), donc c'est du best-effort. |
| E-mail | **Non capturé** | Voir ci-dessous. |

Le bot ne capture jamais ses propres messages. Sans cela, une réponse sortante
reviendrait aussitôt comme nouveau message entrant et le fil se parlerait à
lui-même.

### L'e-mail est une boîte mail, pas un fil — délibérément {#email-is-a-mailbox-not-a-thread--deliberately}

Le support par e-mail dans cette version est une **boîte mail humaine, pas un
fil dans la boîte de réception**. C'est une décision, pas un manque.

Ce qui existe est la moitié qui rend le support e-mail réel aujourd'hui : les
e-mails d'alerte et de notification portent un `Reply-To` pointant vers votre
boîte mail support plus un court « vous pouvez répondre à cet e-mail », si bien
qu'une réponse atteint une personne. Ce qui n'existe *pas* est la
consommation de cette boîte mail en fils ; c'est un changement séparé,
délibérément placé après le travail de déduplication des e-mails entrants dont
il hériterait sinon des bogues.

Chaque notification miroir porte déjà un en-tête `Auto-Submitted:
auto-generated` et un en-tête privé `X-SolidPing-Support-Mirror: 1`, si bien
que lorsque la capture d'e-mails entrants arrivera, elle pourra sauter notre
propre courrier au lieu de le recapturer dans une boucle infinie.

## Configuration {#configuration}

Un réglage active tout :

| Réglage | Variable d'environnement | Paramètre |
|---|---|---|
| Boîte mail support | `SP_EMAIL_REPLY_TO` | `email.reply_to` |

Non défini (le défaut) signifie : pas d'en-tête `Reply-To`, pas d'avis de
réponse, et **aucune notification miroir**. La capture a toujours lieu — la boîte
de réception fonctionne — mais rien n'est envoyé par e-mail nulle part. Rien ne
change pour une installation qui ne veut pas de cela.

### Le `Reply-To` ne figure jamais sur les e-mails de sécurité {#the-reply-to-never-goes-on-security-mail}

Réinitialisation et changement de mot de passe, inscription, invitation et
confirmations d'abonnement aux pages de statut ne portent **aucun** `Reply-To`
ni aucun avis, même lorsque la boîte mail support est configurée.

Un `Reply-To` pointant vers une boîte mail humaine invite le destinataire à
répondre à un e-mail de réinitialisation de mot de passe — vraisemblablement en
collant un identifiant, un lien de réinitialisation ou un code dans un e-mail à
une personne — et sape le cadrage « ceci est automatisé, n'y répondez pas » sur
lequel les recommandations anti-phishing s'appuient précisément pour ces
messages.

La classification est une inscription explicite par modèle, si bien qu'un
modèle que personne n'a classé est silencieusement *sûr* plutôt que de fuiter
silencieusement un chemin de réponse, et la construction échoue si un nouveau
modèle est ajouté sans décision.

## Notifications {#notifications}

Chaque message capturé est renvoyé en miroir par e-mail vers la même boîte mail
support, si bien que quel que soit le canal choisi par une personne, tout
atterrit dans une boîte déjà lue quotidiennement.

Le miroir dit clairement qu'il s'agit d'une notification, pas d'une
conversation, et commence par un lien vers le fil : **répondre à un miroir
n'atteint pas le client**, cela va là où le propre `Reply-To` du miroir
l'indique.

Les miroirs sont limités en débit — un par fil par dix minutes, le reste étant
regroupé dans le suivant, plus un plafond horaire à l'échelle de l'instance. Ce
sont des nombres publiquement atteignables ; quelqu'un qui enverrait cent SMS
ne doit pas produire cent e-mails. Un miroir qui échoue à l'envoi ne fait jamais
échouer la capture : le message est déjà stocké, et une notification rebondie
est un moindre mal qu'une notification perdue.

## Répondre {#replying}

Les réponses repartent par le canal par lequel le message est arrivé. Les
canaux n'ont pas tous les mêmes capacités, et la boîte de réception vous dit la
vérité là-dessus plutôt que d'échouer au moment de l'envoi.

Deux choses doivent être vraies avant de pouvoir répondre à un fil, et l'une
comme l'autre peut désactiver la zone de réponse :

1. **La fenêtre de réponse du canal est ouverte** — une question de temps.
2. **Il existe une route vers cette conversation** — une question de
   configuration.

Lorsque la zone est désactivée, la boîte de réception indique laquelle des deux
manque et pourquoi, si bien que vous savez s'il faut attendre ou aller corriger
quelque chose.

### La fenêtre de réponse {#the-reply-window}

| Canal | Fenêtre de réponse |
|---|---|
| WhatsApp | **24 heures** à partir du dernier message entrant. En dehors, une réponse libre est impossible — seul un modèle approuvé peut être envoyé — donc la zone de réponse est désactivée avec la raison affichée. |
| Telegram, Slack, Discord | N'expire jamais. |
| SMS | N'expire jamais, mais **chaque réponse coûte de l'argent**. Les réponses passent les mêmes gardes de dépense de l'instance que l'alerte (liste blanche de pays, emballement global par heure), si bien que la boîte de réception ne peut pas devenir un chemin de dépense sans compteur. |
| E-mail | Répondez depuis votre client de messagerie — il n'y a pas de zone de réponse pour les fils e-mail. |

La fenêtre est **dérivée** du dernier message entrant et de la règle du canal,
jamais stockée, si bien qu'elle ne peut pas devenir obsolète.

### La route de retour {#the-route-back}

Capturer un message et y répondre nécessitent des choses différentes. Un
workspace Slack peut nous envoyer des messages directs que nous enregistrons
parfaitement alors que SolidPing ne détient aucun identifiant pour y répondre —
cela arrive lorsque l'application a été ajoutée depuis le répertoire
d'applications de Slack au lieu de passer par **Intégrations → Slack**, ou
lorsque la connexion du workspace a été retirée par la suite.

La zone de réponse est désactivée, avec la raison, lorsque :

- **Slack** — le workspace du fil n'a aucune connexion dans SolidPing.
  Installez l'application via Intégrations et les fils existants deviennent
  répondables.
- **Discord** — le fil n'a aucun canal de message direct enregistré, ou aucun
  bot Discord n'est configuré sur cette instance.
- **SMS** — aucun expéditeur SMS n'est disponible, sur cette instance ou sur
  l'organisation du fil.

Cela est vérifié **par fil**, pas par canal : un workspace Slack connecté ne
rend pas chaque fil Slack répondable, et la boîte de réception ne prétend plus
le contraire.

### « Actif » et « non répondable » ne sont pas le statut {#active-and-unanswerable-are-not-the-same-as-the-status}

Deux axes indépendants, et les confondre crée de la confusion :

| | Signification | Défini par |
|---|---|---|
| Statut (ouvert / en attente / fermé) | Où l'opérateur l'a placé | Vous, délibérément |
| Répondable | Peut-on envoyer une réponse *maintenant* | L'horloge du canal, et l'existence d'une route |

Un fil peut être **ouvert et non répondable** — la question du client reste sans
réponse et nous ne pouvons répondre, soit parce qu'une fenêtre a expiré, soit
parce qu'il n'y a pas de route vers lui. C'est l'état que vous avez le plus
besoin de voir, si bien que la boîte de réception lui donne sa propre section
**Non répondable** plutôt que de le mêler aux fils actifs.

### Renvoyer une réponse échouée {#resending-a-failed-reply}

Une réponse parvenue au fournisseur et rejetée est conservée, marquée
**Échec de livraison**, si bien que vous ne perdez jamais ce que vous avez
écrit ni ne répondez deux fois à la même personne par erreur. Ces messages
portent un bouton **Renvoyer**.

Renvoyer n'est pas une nouvelle tentative aveugle : elle rejoue les deux mêmes
vérifications avant l'envoi. Ainsi, une réponse qui a échoué pendant qu'un
workspace Slack était déconnecté part réellement une fois que vous le
connectez — et si le fil est toujours non répondable, le renvoi est refusé et
vous dit pourquoi au lieu d'échouer une seconde fois chez le fournisseur.

Une réponse jamais envoyée du tout, parce qu'il n'y avait pas de route au
moment où vous l'avez écrite, n'est pas stockée — la boîte de réception la
refuse d'emblée plutôt que de conserver des mots qu'elle n'a jamais délivrés.

## Attribution {#attribution}

Lorsque l'expéditeur correspond à un contact **vérifié**, le fil enregistre
quel utilisateur et quelle organisation c'est.

L'attribution est un indice pour l'opérateur, jamais une frontière de contrôle
d'accès. Elle ne donne pas à cette organisation de visibilité sur le fil, et il
n'existe pas de vue côté organisation : la boîte de réception est au niveau de
l'instance uniquement. La plupart des expéditeurs sont un simple numéro de
téléphone sans aucune organisation à attribuer, et un message d'un inconnu ne
doit jamais être abandonné faute d'attribution.

Supprimer une organisation retire l'attribution de ses fils et laisse les
conversations en place.

## Confidentialité et conservation {#privacy-and-retention}

Les corps de messages sont des **données personnelles**.

- **Conservation.** Les fils fermés et leurs messages sont purgés après
  12 mois (`SP_SUPPORT_RETENTION_DAYS` / `support.retention_days`). Définissez
  `0` pour tout conserver — un choix pris en charge pour un opérateur sous
  obligation légale de conservation.
- **Effacement.** Supprimer une organisation détache l'attribution
  immédiatement ; fermer un fil planifie la purge de son contenu à l'horizon de
  conservation.
- **Limites d'abus.** Les corps sont plafonnés et tronqués plutôt que rejetés,
  avec des plafonds sur les messages par fil par heure et les nouveaux fils par
  identité par jour. Les corps sont toujours rendus en texte, jamais en HTML.

Si vous auto-hébergez et publiez une politique de confidentialité, ajoutez ce
stockage à sa table de conservation : une capture sans le texte de politique
correspondant met ce que vous publiez en conflit avec ce que votre service
fait.

## Métriques {#metrics}

| Métrique | Signification |
|---|---|
| `solidping_support_capture_total{channel,outcome}` | Tentatives de capture par résultat (`captured`, `deduplicated`, `throttled`, `failed`). Une panne de capture silencieuse est visible ici. |
| `solidping_support_mirror_total{outcome}` | Notifications miroir (`sent`, `folded`, `throttled`, `failed`, `disabled`). |
| `solidping_support_dm_unavailable{channel}` | Intégrations connectées dont la capture de DM nécessite une réinstallation pour fonctionner. |
