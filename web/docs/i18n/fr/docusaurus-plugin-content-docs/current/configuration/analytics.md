---
sidebar_position: 6
title: Analytique produit
---

# Analytique produit (PostHog)

:::tip L'analytique est **désactivée** tant que vous ne la configurez pas

Une installation SolidPing d'origine n'envoie **aucune analytique produit**. Sans clé d'API
de projet PostHog configurée :

- le serveur ne construit aucun client d'analytique — un véritable no-op est installé à la
  place, de sorte qu'aucun tampon, aucune goroutine et aucune connexion n'existent ;
- le tableau de bord ne télécharge **aucun JavaScript d'analytique** (`posthog-js` est
  derrière un import dynamique qui ne s'exécute qu'après que le serveur a déclaré la
  fonctionnalité activée — il n'y a pas de balise `<script>` dans `index.html`) ;
- le navigateur n'effectue **aucune requête vers un hôte PostHog** ;
- `GET /api/v1/config` renvoie exactement `{"posthog": {"enabled": false}}` — les champs
  clé et hôte sont *absents*, non vides.

Rien concernant votre déploiement, vos utilisateurs ou vos contrôles ne quitte votre
infrastructure tant que vous n'activez pas délibérément cette fonctionnalité.
:::

## Activation {#enabling-it}

L'analytique est active si et seulement si :

```
posthog.enabled == true  AND  posthog.project_api_key != ""
```

`posthog.enabled` vaut `true` par défaut, mais il ne s'agit que d'un **interrupteur d'urgence** —
il n'active jamais rien seul. Fournir une clé d'API de projet est ce qui active la
fonctionnalité ; désactiver `posthog.enabled` est le moyen de la désactiver à nouveau sans
supprimer la clé.

La règle exacte est appliquée à trois endroits, qui ne peuvent donc jamais se contredire : le
client de capture du backend, l'endpoint public `GET /api/v1/config`, et le tableau de bord.

## Configuration {#configuration}

### Variables d'environnement {#environment-variables}

| Variable | Défaut | Secret | Description |
|----------|---------|--------|-------------|
| `SP_POSTHOG_PROJECT_API_KEY` | – | non | La clé navigateur publique `phc_…`. **Vide signifie que l'analytique est entièrement désactivée.** Publique par conception : elle est livrée au tableau de bord, exactement comme un DSN Sentry. |
| `SP_POSTHOG_HOST` | – (proxy first-party) | non | Endpoint d'ingestion. Laissez-le vide pour capturer via le proxy first-party intégré (voir ci-dessous). Définissez-le pour pointer le tableau de bord directement vers un PostHog auto-hébergé ou votre propre reverse proxy. |
| `SP_POSTHOG_PERSONAL_API_KEY` | – | **oui** | Clé facultative côté serveur. Stockée comme un secret, jamais renvoyée par aucune API et jamais envoyée au navigateur. Non définie, le backend capture avec la clé de projet. |
| `SP_POSTHOG_ENABLED` | `true` | non | Interrupteur d'urgence. Défini à `false` pour désactiver l'analytique même avec une clé configurée. |
| `SP_POSTHOG_REQUIRE_CONSENT` | `true` | non | Si le tableau de bord demande son accord à chaque visiteur avant de charger PostHog. Défini à `false` pour sauter la bannière de consentement (voir ci-dessous). |

### Tableau de bord {#dashboard}

Les super-administrateurs peuvent configurer les mêmes quatre réglages sous
**Server Settings → Analytics** (`/orgs/<org>/server/analytics`). La page affiche
l'état effectif résolu (« Analytics is active » / « Analytics is off ») et signale tout champ dont
la valeur provient d'une variable d'environnement — les variables d'environnement ont priorité sur
la base de données, de sorte que sans ce signalement une édition pourrait sembler être
enregistrée puis être ignorée.

Les valeurs enregistrées depuis le tableau de bord vivent dans la table système `parameters` sous
les clés `posthog.enabled`, `posthog.project_api_key`, `posthog.host` et
`posthog.personal_api_key`. L'ordre de résolution est le standard
**variable d'environnement → base de données → défaut**.

## Capture first-party {#first-party-capture}

Par défaut, le tableau de bord envoie l'analytique vers un chemin first-party sur l'origine
SolidPing, `/ingest`, au lieu d'envoyer directement vers `*.posthog.com`. Le binaire Go
sert de reverse proxy pour ce chemin vers PostHog. De nombreux bloqueurs de publicité suppriment
les requêtes tierces vers les hôtes d'analytique connus, si bien que la capture first-party empêche
ces bloqueurs d'éliminer silencieusement les événements et garde les chiffres d'analytique web
complets. Cela ne nécessite aucune infrastructure supplémentaire : le même hôte qui sert `/d`
sert `/ingest`.

Le proxy transmet l'IP du visiteur à PostHog, si bien que la géolocalisation reste précise. Il
envoie les requêtes `/ingest/static/*` (la toolbar et les autres ressources posthog-js) à l'hôte
de ressources PostHog, et toutes les autres requêtes à l'hôte d'ingestion.

Le tableau de bord reçoit aussi un `ui_host` (`https://eu.posthog.com`), de sorte que la toolbar
PostHog et les liens « view in PostHog » continuent de résoudre vers l'application PostHog bien
que `api_host` soit un chemin local.

Définissez `SP_POSTHOG_HOST` pour vous en retirer : le tableau de bord capture alors directement
vers cet hôte et le proxy intégré n'est plus utilisé.

## Consentement dans le tableau de bord {#consent-in-the-dashboard}

Une clé configurée ne suffit pas pour que le tableau de bord charge PostHog : chaque navigateur
demande d'abord. Le tableau de bord affiche une bannière avec deux choix équivalents, **Refuse** et
**Accept**, et ne télécharge `posthog-js` qu'après **Accept**. Jusque-là, il n'envoie rien et ne
pose aucun cookie d'analytique.

- Un navigateur qui envoie **Do Not Track** ou **Global Privacy Control** compte comme un refus :
  pas de bannière, rien n'est chargé.
- La réponse est stockée dans le navigateur (`solidping_analytics_consent` dans le stockage
  local) et demandée à nouveau après six mois.
- Les utilisateurs changent leur réponse sous **Account > Profile > Product analytics**.
  Retirer son consentement arrête l'enregistrement, efface le stockage et les cookies PostHog, et
  recharge la page.
- Le replay de session masque tous les champs de saisie (`maskAllInputs`), en plus des secrets qui
  sont toujours exclus.

### Sauter la bannière de consentement {#skipping-the-consent-banner}

Sur un déploiement auto-hébergé ou interne, vous pouvez désactiver la question avec
`SP_POSTHOG_REQUIRE_CONSENT=false` (ou `posthog.require_consent` sous
**Server > Analytics**). Le tableau de bord charge alors PostHog sans afficher la bannière. Un
navigateur qui envoie Do Not Track ou Global Privacy Control ne charge toujours rien, et les
utilisateurs peuvent toujours se retirer sous **Account > Profile > Product
analytics**.

Gardez la bannière pour un service ouvert au public dans l'UE : le replay de session et les
cookies d'analytique y nécessitent le consentement préalable du visiteur.

Les événements côté serveur (le tableau ci-dessous) ne dépendent pas de ce choix du navigateur :
ils ne portent que des identifiants pseudonymes.

## Ce qui est envoyé exactement {#exactly-what-is-sent}

Quand (et seulement quand) l'analytique est activée, SolidPing capture un ensemble d'événements
produits délibérément petit et fixe :

| Événement | Déclenché quand | Propriétés supplémentaires |
|-------|-----------|------------------|
| `org_created` | Une organisation est créée | – |
| `user_signed_up` | Un compte utilisateur est créé — par n'importe quel chemin d'inscription | `signupMethod` |
| `check_created` | Un contrôle est créé | `checkType` (p. ex. `http`, `dns`) |
| `integration_connected` | Une connexion de notification/intégration est créée | `integrationType` (p. ex. `slack`) |
| `status_page_published` | Une page de statut devient en ligne et visible publiquement | `visibility` |

**`user_signed_up`** couvre toutes les manières dont un compte peut naître :
`password` (inscription par e-mail, capturée à la confirmation — lorsque le compte existe
réellement — et non à la requête initiale), `invite`, et chaque fournisseur SSO :
`google`, `github`, `gitlab`, `microsoft`, `discord`, `slack`, `oidc`, `saml`,
`ldap`. Cette famille de fournisseurs constitue l'intégralité de la valeur `signupMethod` — jamais
un nom de tenant, une URL d'émetteur, un DN d'annuaire ni un domaine d'e-mail. Le compte
administrateur d'amorçage semé sur une base de données neuve est délibérément **non** compté :
c'est un artefact d'installation, pas une personne qui s'inscrit.

**`status_page_published`** — SolidPing n'a pas de bouton « publier » séparé, donc publier est
l'état d'être à la fois activé et visible publiquement. L'événement se déclenche quand une page
est créée déjà dans cet état (le défaut), et quand une page privée ou désactivée existante
*transitionne* vers cet état. Il ne se déclenche jamais lors d'une édition sans rapport d'une page
déjà publique, de sorte qu'il n'est ni compté deux fois ni émis à chaque enregistrement. Les deux
captures vivent dans le service des pages de statut plutôt que dans la couche REST, de sorte que
les pages créées ou publiées via les outils MCP comptent identiquement.

Chaque événement porte un **distinct id pseudonyme** construit uniquement à partir d'UUID :

```
org:<organization-uuid>/user:<user-uuid>
```

plus une propriété `orgUid` portant le même UUID d'organisation. Le tableau de bord utilise le
schéma d'identifiant identique, de sorte que les événements navigateur et serveur d'une même
session se cousent ensemble sans jamais échanger une identité.

Côté navigateur, le tableau de bord active aussi l'autocapture PostHog, le replay de session et le
suivi des erreurs :

- autocapture, replay et URLs sont envoyés sans masquage : les valeurs saisies, le texte cliqué
  et les URLs des pages (slugs d'organisation et UIDs de ressources inclus) sont enregistrés tels
  quels, car un replay masqué ne peut pas répondre à la question de l'endroit où un utilisateur
  s'est bloqué ;
- les profils de personnes ne sont créés que pour les utilisateurs identifiés ;
- les valeurs de `access_token`, `refresh_token`, `token`, `code`, `state`,
  `tempToken` et `id_token` sont remplacées par `REDACTED` dans les URLs que le tableau de bord
  envoie : URLs de page et referrers des événements, et URLs enregistrées par le replay (la page
  elle-même et chaque requête réseau), dans la chaîne de requête et dans un fragment en forme de
  paramètre. Le jeton à usage unique dans les URLs `/reset-password/…`, `/invite/…` et
  `/confirm-registration/…` est rédigé de la même manière ;
- les en-têtes et corps de requêtes et réponses réseau ne sont jamais enregistrés par le replay,
  quels que soient les réglages du projet PostHog ;
- **les événements d'erreur sont envoyés** comme événements `$exception` PostHog : exceptions non
  capturées, rejets de promesses non gérés, appels `console.error` (c'est ainsi qu'un error
  boundary React ou une requête d'arrière-plan échouée fait typiquement remonter un bug ici), et
  erreurs signalées explicitement par l'application (une page ou une route plantée porte la pile
  de composants / l'identifiant de route). Les messages d'exception et les piles d'appels ne sont
  pas masqués, comme le reste de l'autocapture — à l'exception de la rédaction des URLs décrite
  ci-dessus, appliquée au message d'exception et aux noms de fichiers des trames de pile, de sorte
  qu'un message qui se trouve embarquer une URL d'identifiants (un fetch échoué vers un endpoint
  porteur de jeton, par exemple) est filtré de la même manière. Un petit ensemble explicitement
  listé de bruit tiers connu (une signature de crash d'analyseur d'e-mail vue une nuit) est
  abandonné purement et simplement plutôt qu'envoyé.

Ce que cela ne couvre **pas** : le replay enregistre la page telle qu'elle est affichée, de sorte
qu'un identifiant affiché en texte à l'écran (un jeton d'API fraîchement créé, une URL de
heartbeat avec son `?token=`, un lien d'invitation, un secret de configuration de la
double authentification) se trouve dans l'enregistrement. Les autres données contenant des URLs
que PostHog collecte en dehors des événements et des URLs de replay (par exemple les données de
heatmap, le `href` des liens cliqués dans l'autocapture, ou l'URL imbriquée dans les web vitals)
ne sont pas filtrées non plus. Traitez l'accès au projet PostHog en conséquence.

## Erreurs serveur (suivi des erreurs) {#server-errors-error-tracking}

Lorsque PostHog est actif, le serveur signale aussi ses propres défaillances au suivi d'erreurs
PostHog, sous forme d'événements `$exception` (`$lib` = `posthog-go`, de sorte qu'on les distingue
des erreurs `web` du tableau de bord) : réponses avec un statut 5xx, et panics récupérés dans les
chemins HTTP, worker de contrôles et worker de tâches. Un événement porte le type d'erreur, le
message rédigé, une pile rédigée pour les panics, la méthode HTTP et le motif de route (ou le type
et l'uid du contrôle/de la tâche pour les workers), et le distinct id pseudonyme. Lorsque le
tableau de bord a envoyé les en-têtes `X-POSTHOG-SESSION-ID` /
`X-POSTHOG-DISTINCT-ID`, l'événement porte aussi l'identifiant de session, de sorte qu'il apparaît
à côté du replay de session.

Le serveur n'attache jamais le corps de la requête, les en-têtes `Authorization` / `Cookie`, le
chemin brut ni la chaîne de requête ; les paramètres de requête porteurs d'identifiants (`token`,
`code`, `state`, …) embarqués dans un message sont rédigés, avec les mêmes règles que Sentry. Le
suivi d'erreurs Sentry et PostHog sont indépendants : utilisez l'un, les deux, ou aucun.

## Ce qui n'est jamais envoyé {#what-is-never-sent}

Les événements produit listés ci-dessus (capturés par le serveur) ne portent jamais :

- d'adresses e-mail, de noms d'utilisateur ni d'avatars ;
- de noms ou slugs d'organisation ;
- de noms, slugs, descriptions, noms d'hôte cibles, URLs, ports de contrôles ni aucune partie de la
  configuration d'un contrôle ;
- d'identifiants, de jetons, d'URLs de webhook ni aucune valeur stockée comme un secret — la clé
  d'API personnelle elle-même n'est jamais exposée par aucune API ;
- de résultats de contrôles, de temps de réponse, de contenus d'incidents ni de payloads de
  notification ;
- aucun texte libre que vous ou vos utilisateurs avez saisi.

L'autocapture navigateur et le replay de session décrits ci-dessus sont différents : ils
enregistrent ce qui est sur la page, sans masquage, de sorte que les noms, slugs et textes saisis
y apparaissent, ainsi que tout identifiant affiché à l'écran. Seul le filtrage des URLs décrit
ci-dessus s'applique à eux.

L'endpoint `GET /api/v1/config` que le tableau de bord lit au démarrage est
non authentifié et ne renvoie que des valeurs non secrètes, sans danger pour le navigateur.

## Notes d'exploitation {#operational-notes}

- La capture est **asynchrone et avec tampon** : aucune requête HTTP n'est jamais bloquée par
  l'analytique, et un échec d'accès à PostHog est journalisé au niveau debug et ignoré sinon.
- Les événements en attente sont vidés lors de l'arrêt gracieux.
- Une configuration malformée dégrade le client en no-op avec un avertissement ; elle ne peut
  jamais empêcher le serveur de démarrer ni de servir le trafic.
