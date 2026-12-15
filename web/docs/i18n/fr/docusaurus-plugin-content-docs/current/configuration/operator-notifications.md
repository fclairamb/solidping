---
sidebar_position: 12
title: Notifications opérateur
---

# Notifications opérateur

Les notifications opérateur informent les **super admins** désignés des événements
au niveau de l'instance — un client qui écrit dans la [boîte de réception support](../features/support-inbox.md),
ou un nouvel utilisateur qui s'inscrit — via les canaux de notification que ces admins
ont déjà configurés pour eux-mêmes.

Elles existent parce que ces deux événements n'atteignaient auparavant personne en
temps réel. Un message support entrant ne générait qu'un e-mail vers la boîte mail
support de l'instance (`SP_EMAIL_REPLY_TO`) ; si la personne d'astreinte vit plutôt
dans Telegram ou Slack, la question d'un client restait sans réponse jusqu'à ce que
quelqu'un ouvre la boîte par hasard. Une inscription ne produisait rien du tout,
hormis un éventuel événement d'analytique.

## Ce qui est délivré, et où {#what-gets-delivered-and-where}

| Événement | Se déclenche quand | Contient |
|---|---|---|
| `support.message` | Un message support **entrant** est capturé, sur n'importe quel canal (WhatsApp, Telegram, SMS, Slack, Discord) | Canal, expéditeur, si le fil est nouveau, un aperçu d'environ 200 caractères, et un lien profond vers le fil |
| `user.registered` | Un nouveau compte est créé, par n'importe quelle méthode — mot de passe, Google, GitHub, GitLab, Microsoft, Discord, Slack, OIDC, SAML, LDAP, ou acceptation d'une invitation | E-mail, nom affiché, méthode d'inscription, et l'organisation où la personne a atterri (ou « aucune organisation ») |
| `sms.destination_probing` | Les envois SMS d'une organisation ont été refusés 3 fois par `SP_SMS_ALLOWED_COUNTRIES` en 10 minutes (probablement du SMS pumping) ; au maximum une fois par organisation et par heure. Voir [SMS](./sms.md#verification-code-probing) | Slug et UID de l'organisation, nombre de refus, préfixes de destination refusés (jamais un numéro complet), et durée du blocage de vérification |

Les réponses sortantes ne déclenchent **pas** `support.message` : la réponse d'un
collègue n'est pas quelque chose pour lequel il faut être notifié.

La livraison part via les **canaux de notification activés** propres à chaque
destinataire (Compte → Notifications), à travers toutes les organisations auxquelles
il appartient, dans l'ordre des positions :

- **e-mail** — envoyé comme une tâche e-mail normale, il hérite donc de la
  configuration SMTP et de la chaîne de réessais de tout autre courrier ;
- **Telegram** — un DM du bot de l'instance ;
- **Slack** — un DM via la connexion Slack de cette organisation ;
- **web push** — le sujet comme titre, la première ligne de contenu comme corps ;
- **SMS** — une forme compacte tronquée à environ 300 caractères, numéros vérifiés
  uniquement.

Les canaux WhatsApp sont **ignorés** : Meta ne transporte pas de texte libre
d'entreprise en dehors d'une session active. L'ignorance est journalisée,
jamais silencieuse.

Un destinataire qui appartient à deux organisations avec la même adresse e-mail
reçoit **une** notification, pas deux — les destinations sont dédupliquées par type
et valeur de contact.

## Mise en place {#setting-it-up}

Les super admins la configurent dans **Server → Notifications**
(`/d/orgs/<org>/server/notifications`) :

1. Activez l'interrupteur **Enable operator notifications**.
2. Cochez les événements dont chaque super admin doit être informé.
3. Appuyez sur **Send me a test**. Cela délivre une vraie notification `test` à
   *vous*, via le vrai transport, et indique combien de canaux l'ont acheminée.

Le tableau affiche aussi les canaux de chaque candidat. Un destinataire **sans canal
de notification activé** est signalé en ambre — s'y abonner donnerait l'impression
que cela fonctionne sans rien délivrer, ce qui est la façon la plus probable dont
cette fonctionnalité échoue silencieusement.

### Seuls les super admins peuvent être destinataires {#only-super-admins-can-be-recipients}

Une notification support peut citer le message d'un client, et les fils de support
sont réservés aux super admins. Un destinataire doit donc être super admin **au
moment de la livraison**, et pas seulement lors de l'enregistrement de la
configuration : une personne qui a depuis perdu ce statut est ignorée avec un
avertissement la nommant, et le tableau de bord continue d'afficher sa ligne pour
que l'abonnement obsolète soit visible plutôt que mystérieux.

## Stockage de la configuration {#configuration-storage}

La configuration est le **paramètre système** `operator_notifications`, modifiable
à chaud — ajouter un opérateur ne nécessite jamais de redéploiement. Sa forme :

```json
{
  "enabled": true,
  "recipients": [
    { "userUid": "…", "events": ["support.message", "user.registered"] }
  ]
}
```

Les noms d'événements inconnus, les identifiants utilisateur vides ou dupliqués, les
destinataires abonnés à rien, et les destinataires qui ne sont pas super admins sont
tous rejetés à l'écriture avec `VALIDATION_ERROR` — via les endpoints dédiés *et*
via le CRUD brut `/system/parameters`.

## Comportement anti-rafale {#anti-burst-behavior}

Cent messages en une minute ne doivent pas devenir cent notifications. Les
notifications support reprennent la posture du miroir mail :

- **une notification par fil par fenêtre pliée de 10 minutes** — la suivante indique
  « …and N more message(s) in this thread » ;
- **un plafond horaire à l'échelle de l'instance**, pour qu'une centaine de numéros
  différents envoyant chacun un SMS ne puissent pas inonder le système non plus.

## Observabilité {#observability}

Chaque tentative de livraison est comptée dans
`solidping_operator_notice_total{event, contact_type, outcome}`, avec `outcome`
parmi `sent`, `failed`, `skipped` ou `enqueued`. Un destinataire que personne n'a pu
joindre est journalisé en WARN **par son nom**. Rien sur ce chemin ne tombe dans le
silence.

Désactiver la fonctionnalité arrête uniquement la livraison — les événements
continuent de se produire et restent dans les logs et dans leurs métriques propres.

## Relation avec le watchdog de la plateforme {#relationship-to-the-platform-watchdog}

Le [watchdog de la plateforme](../features/observability.md) utilise le même transport de
livraison mais garde sa propre liste de destinataires dans le paramètre
`platform_watchdog`. Il rapporte les signes vitaux de la plateforme elle-même plutôt
que le contenu des clients, donc ses destinataires ne sont pas filtrés sur le statut
de super admin.
