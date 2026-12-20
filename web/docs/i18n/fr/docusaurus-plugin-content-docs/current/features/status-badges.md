---
sidebar_position: 14
title: Badges de statut
---

# Badges de statut

Un badge de statut est une petite image SVG montrant le statut en direct d'un contrôle —
intégrable dans un README GitHub, une page wiki, ou votre propre site, de la même
façon que [le badge de page de statut](status-pages.md#badge) reflète une page entière. Un badge
appartient à un contrôle, si bien que le constructeur vit sous le contrôle : ouvrez un contrôle, puis
**Badges** (`/orgs/:org/checks/:check/badges`). Basculez les éléments souhaités, et
copiez le snippet URL, Markdown, ou HTML — ou téléchargez le SVG/PNG directement.

## Composants {#components}

Un badge est construit à partir d'un ou plusieurs **composants**, joints par des virgules dans
l'URL. Deux d'entre eux se rendent comme une rangée sous les autres (une barre/un graphique) ; les autres
se rendent comme des segments de texte sur la première rangée, toujours dans cet ordre :

| Composant | Affiche |
|---|---|
| `status` | Statut up/down actuel, ou un gris `no data` lorsque le plus récent résultat réel date de plus de `max(3 × period, 5 min)` |
| `availability` | Pourcentage de disponibilité sur la période sélectionnée |
| `duration` | Temps depuis le dernier changement de statut |
| `response-time` | Temps de réponse moyen sur la période sélectionnée |
| `uptime-bar` | Une bande horizontale montrant la disponibilité par bucket de temps |
| `response-time-graph` | Une courbe de tendance du temps de réponse |

`status` seul est le défaut. Combinez-en plusieurs, par ex. `status,availability` pour
un badge à deux segments, ou ajoutez `uptime-bar` pour une seconde rangée en dessous.

### Détails au survol {#hover-details}

Les rangées `uptime-bar` et `response-time-graph` sont interactives, mais **ce
que vous obtenez dépend de la façon dont le badge est intégré** :

- **`<object>`, `<iframe>`, ou SVG inline** — interactivité complète dans tous les
  navigateurs : survoler un segment de barre le surligne et montre une infobulle avec la
  plage de temps du bucket et son pourcentage de disponibilité (par ex. `Wed Jan 7: 99.8%` —
  y compris les buckets trop étroits pour imprimer le pourcentage dans la barre), et
  survoler le graphique montre un surlignage vertical avec le temps de réponse moyen du
  bucket (par ex. `Wed Jan 7 → 304ms`). Utilisez :

  ```html
  <object type="image/svg+xml" data="https://status.acme.com/api/v1/orgs/acme/checks/my-api/badges/status,uptime-bar">
    <img src="https://status.acme.com/api/v1/orgs/acme/checks/my-api/badges/status,uptime-bar" alt="My API badge" />
  </object>
  ```

- **`<img>`** (y compris les README GitHub) — Chrome et Safari rendent le SVG
  en mode « image statique » non interactif où le survol ne se déclenche jamais ; Firefox
  montre les infobulles. Le badge se rend toujours parfaitement — il ne réagit simplement pas au survol
  là. Cela ne nécessite aucun JavaScript dans tous les cas, si bien que les
  intégrations interactives ci-dessus sont aussi sûres à utiliser que l'image simple.

## URL et paramètres {#url-and-parameters}

```
GET /api/v1/orgs/{org}/checks/{checkIdentifier}/badges/{components}
```

`checkIdentifier` est l'UID ou le slug du contrôle — une valeur qui se parse comme un UUID
est recherchée par UID, tout le reste par slug ; `components` est la
liste de jetons séparés par des virgules ci-dessus. Paramètres de requête :

| Paramètre | Valeurs | Défaut |
|---|---|---|
| `period` | `24h`, `7d`, `30d`, `90d` | `30d` |
| `style` | `flat`, `flat-square` | `flat` |
| `label` | Texte personnalisé | Le nom du contrôle |
| `minWidth` | `0`–`800` (badges à rangée de texte seulement) | `0` (auto) |
| `width` | `60`–`800` (badges barre/graphique seulement) | `300` |

Les badges sont servis avec `Cache-Control: public, max-age=60`.

## Intégration {#embedding}

Le constructeur génère des snippets prêts à coller :

```md
![My API badge](https://status.acme.com/api/v1/orgs/acme/checks/my-api/badges/status)
```

```html
<img src="https://status.acme.com/api/v1/orgs/acme/checks/my-api/badges/status" alt="My API badge" />
```

## Visibilité {#visibility}

L'URL de badge d'un contrôle est **publique et non authentifiée** — quiconque possède
l'URL peut la voir, que le contrôle apparaisse ou non sur une page de statut
et que cette page de statut soit publique ou non. Traitez l'URL elle-même comme le seul contrôle
d'accès : une fois que vous l'avez publiée (dans un README, un wiki public), le
nom du contrôle et son historique de statut deviennent visibles par quiconque la trouve.

C'est différent du [badge de page de statut](status-pages.md#badge), qui
reflète une page de statut entière et suit le réglage de visibilité de cette page.
