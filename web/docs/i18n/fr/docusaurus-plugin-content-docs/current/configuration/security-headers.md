---
sidebar_position: 5.2
title: En-têtes de sécurité
---

# En-têtes de sécurité

SolidPing envoie une `Content-Security-Policy`, un `X-Frame-Options` et, sur les
pages de statut, un `Referrer-Policy` avec chaque page qu'il sert. Ils sont activés par
défaut et ne demandent aucune configuration de reverse proxy. Les réponses JSON de l'API ne
portent aucun d'entre eux.

## Ce que chaque page reçoit {#what-each-page-gets}

| Surface | Politique |
|---------|--------|
| Pages de statut publiques (`/s/…` et domaines personnalisés) | Politique complète, requêtes first-party uniquement (voir ci-dessous) |
| Tableau de bord (`/d/…`) | Politique complète, ajustée à ce que le tableau de bord charge |
| Docs (`/docs`), explorateur d'API (`/openapi`), pages acknowledge / unsubscribe / subscription, page not-found | Protection contre le framing uniquement |

### Pages de statut {#status-pages}

```text
default-src 'self'; script-src 'self' 'sha256-…'; style-src 'self' 'unsafe-inline';
img-src 'self' data:; font-src 'self' data:; connect-src 'self'; object-src 'none';
base-uri 'self'; form-action 'self'; frame-ancestors 'self'
Referrer-Policy: no-referrer
X-Frame-Options: SAMEORIGIN
```

Le [CSS personnalisé](/features/status-pages#custom-css) de la page s'applique
toujours (`style-src 'unsafe-inline'`). Ce qui change, c'est d'où ce CSS peut faire ses
requêtes : les images et les polices ne se chargent que depuis l'origine propre de la page de statut ou
depuis des URI `data:`. Un admin d'organisation ne peut donc pas utiliser la feuille de style pour
baliser les visiteurs vers un serveur tiers, par exemple avec un sélecteur d'attribut qui
charge un `url()` différent pour chaque caractère saisi dans le formulaire d'abonnement.

En pratique :

- Un **logo et un favicon téléversés** continuent de fonctionner. Ils sont servis depuis la
  même origine (`/pub/status-page-assets/…`). C'est la manière prise en charge de marquer
  une page.
- Une petite image ou une police peut être inlinée en URI `data:`.
- `url("https://cdn.acme.com/logo.svg")` dans le CSS personnalisé, et les images externes dans
  le Markdown des mises à jour d'incident, **ne se chargent plus**. Le navigateur les bloque et
  journalise une violation CSP dans sa console. Si vous êtes auto-hébergé et en avez besoin, voir
  [Élargir la politique](#widening-the-policy).

`Referrer-Policy: no-referrer` empêche l'URL d'une page de statut, qui peut porter un
jeton kiosque du mode TV, d'être envoyée à tout site vers lequel un visiteur clique.

### Tableau de bord {#dashboard}

Le tableau de bord autorise sa propre origine pour les scripts, styles, polices et requêtes,
plus :

- `img-src data: blob: https: http:` : les logos d'organisation peuvent être des URL externes,
  et les fournisseurs de connexion renvoient des avatars sur leurs propres domaines.
- l'origine `https://` / `wss://` de la requête elle-même, pour le socket de mise à jour en direct.
- l'hôte PostHog, lorsque l'[analytique produit](/configuration/analytics) est
  activée avec un `SP_POSTHOG_HOST` explicite. Pour un hôte PostHog Cloud
  (`https://eu.i.posthog.com`, `https://us.i.posthog.com`), l'hôte régional
  des assets (`https://eu-assets.i.posthog.com`, …) est autorisé aussi, car
  posthog-js y charge son recorder et ses enquêtes. Avec le proxy first-party `/ingest`
  par défaut, l'analytique n'a besoin de rien de plus.

### Framing {#framing}

Chaque page est `frame-ancestors 'self'` : seul SolidPing lui-même peut la mettre dans un
iframe (l'éditeur d'apparence prévisualise la page de statut ainsi).
`X-Frame-Options: SAMEORIGIN` dit la même chose aux navigateurs plus anciens. C'est
`SAMEORIGIN` et non `DENY` parce que le framing same-origin est autorisé.

## Intégrer une page de statut {#embedding-a-status-page}

Pour afficher une page de statut dans un iframe sur un autre site (un intranet, un écran
mural), listez ce site sous **Organization → Settings → Status page
embedding**, une origine par ligne :

```text
https://intranet.acme.com
https://*.acme.com
```

Ou via l'API :

```bash
curl -X PATCH -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"statusPageAllowedEmbedOrigins":["https://intranet.acme.com"]}' \
  https://solidping.acme.com/api/v1/orgs/acme/settings
```

Les origines sont ajoutées à `frame-ancestors` sur chaque page de statut de cette
organisation, sur `/s/…` et sur ses domaines personnalisés. Les autres organisations ne sont pas
affectées. Le changement prend effet en moins d'une minute.

- Chaque entrée est un schéma et un hôte, éventuellement avec un port ou un label initial `*.`
  (`https://*.acme.com`). Les chemins, les requêtes, un `*` seul, les mots-clés CSP,
  les espaces et `;` sont refusés.
- Au plus 20 entrées. Une liste vide revient à `'self'` seul.
- Tant que la liste n'est pas vide, `X-Frame-Options` n'est pas envoyé. Il ne peut pas exprimer
  une allowlist, et `SAMEORIGIN` contredirait la CSP dans les navigateurs qui
  lisent les deux.

La valeur est stockée comme paramètre d'organisation
`statuspage.allowed_embed_origins` (séparé par des virgules).

Le [widget intégrable](/features/status-pages#embeddable-live-widget) est un script,
pas un iframe, et n'en a pas besoin.

## Élargir la politique {#widening-the-policy}

Un opérateur peut ajouter des sources aux politiques livrées sans toucher à un reverse
proxy :

| Variable | Paramètre système | Défaut |
|----------|------------------|---------|
| `SP_HEADERS_CSP_EXTRA_SOURCES` | `headers.csp_extra_sources` | - |

La valeur est constituée de groupes séparés par `;`, chacun une directive suivie d'une ou
plusieurs sources :

```bash
SP_HEADERS_CSP_EXTRA_SOURCES="img-src https://cdn.acme.com; font-src https://fonts.acme.com"
```

- Une source est ajoutée à cette directive sur chaque page dont la politique la définit. La
  doc et l'explorateur d'API ne définissent aucun `img-src`, donc l'exemple ci-dessus ne les
  touche pas (en ajouter un les restreindrait, pas les élargirait).
- Directives que vous pouvez élargir : `default-src`, `script-src`, `style-src`,
  `img-src`, `font-src`, `connect-src`, `worker-src`, `media-src`,
  `frame-src`, `manifest-src` et `frame-ancestors`.
- `frame-ancestors https://intranet.acme.com` permet à ce site d'encadrer chaque
  page, tableau de bord inclus, et supprime `X-Frame-Options` partout. Préférez la
  liste par organisation ci-dessus pour les pages de statut.
- Un groupe invalide est journalisé au démarrage et ignoré. Le reste s'applique quand même.
- Lu au démarrage : redémarrez après l'avoir modifié.

Élargir `img-src` sur les pages de statut rend le canal que cette politique ferme,
pour les hôtes que vous listez. Ne listez que des hôtes que vous contrôlez.

## Développement {#development}

`make dev` proxifie `/d` et `/s` vers les serveurs de dev Vite. Les réponses proxifiées ne
portent aucune politique, parce que la page de dev de Vite a besoin de scripts inline et d'un
socket de hot-reload sur un autre port. La politique s'applique au build embarqué (`make
build`, et chaque version).
