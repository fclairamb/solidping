---
sidebar_position: 29
title: Arbre de dépendances
---

# Arbre de dépendances

La page **Arbre de dépendances** (`/orgs/{org}/dependency-tree`, sous
**Surveillance** dans la barre latérale) dessine les contrôles de
l'organisation et les arêtes de dépendance entre eux, avec l'état de santé
actuel de chaque contrôle sur son nœud. Elle répond à la question qu'un mur de
rouge ne peut pas trancher : *quelle est la forme de ce système, et où la
panne a-t-elle commencé ?*

La page est en lecture seule. Elle charge le graphe depuis
`GET /api/v1/orgs/{org}/dependencies` et n'y écrit jamais. Les dépendances sont
créées sur le contrôle lui-même — voir
[Dépendances des contrôles](./check-dependencies.md).

## Cette page vs. la carte Dépendances d'un contrôle {#this-page-vs-a-checks-dependencies-card}

|                         | Carte Dépendances | Arbre de dépendances |
|---|---|---|
| Où                      | la page d'un contrôle | page à l'échelle de l'organisation |
| Répond à                | de quoi *ce* contrôle dépend, et qu'est-ce qui en dépend ? | quelle est la forme du système, et quel nœud est la racine de la cascade ? |
| Santé                   | aucune : les lignes listent l'arête et son type | remplissage de statut, glyphe et anneau d'incident sur chaque nœud |
| Portée                  | un seul saut | chaque contrôle relié par une arête dans l'organisation, avec repli de profondeur, focus et filtres |
| Édition                 | ajouter et retirer des parents | aucune — renvoie à la page d'édition du contrôle |

Les deux surfaces lisent les mêmes arêtes. Ce que signifient les dépendances
dures et souples, comment les cycles sont empêchés et comment le regroupement
en cascade supprime le paging est documenté une seule fois dans
[Dépendances des contrôles](./check-dependencies.md#hard-and-soft-dependencies) ;
cette page ne le répète pas.

## Lire un nœud {#reading-a-node}

Les nœuds sont des contrôles, disposés **de haut en bas** : les contrôles sans
parent occupent la rangée du haut, et tout ce qui en dépend est dessiné
dessous. La couleur n'est jamais le seul signal — chaque statut porte aussi un
glyphe :

| Statut | Sur le graphe | Signification |
|---|---|---|
| `up` | remplissage vert, `✓` | le dernier résultat a réussi |
| `down` | remplissage rouge, `!` | le contrôle échoue |
| `warning` | remplissage ambre, `!` | la cible est fonctionnelle mais il y a quelque chose à signaler ; informatif uniquement et ne notifie jamais de lui-même |
| `degraded` | remplissage ambre, `!` | statut agrégé : une fenêtre regroupée contenait des avertissements mais aucune défaillance dominante |
| `stale` | creux, contour gris, `–` | aucune donnée : aucun résultat plus récent que le seuil d'obsolescence. Silence, pas défaillance — voir [Aucune donnée](./incidents.md#no-data-stale-checks) |
| `created` | creux, contour gris en pointillés, `…` | créé, jamais exécuté |
| `validating` | creux, contour gris en pointillés, `…` | une défaillance a été constatée, la période de confirmation n'est pas écoulée |
| `unknown` | creux, contour gris, `?` | aucun statut dans la charge utile |

Deux autres décorations de nœud :

- Un contrôle **désactivé** (`enabled: false`) est dessiné avec une opacité
  réduite.
- Un nœud dont les enfants sont repliés par la profondeur actuelle (ou par la
  limite de niveaux du mode focus) affiche `+N hidden` : le nombre de ses
  enfants *directs* qui ne sont pas dessinés. Cliquez dessus (ou appuyez sur
  `+` sur le nœud) pour dessiner ces enfants ; **Replier** les masque à
  nouveau.

### Les deux anneaux d'incident {#the-two-incident-rings}

Un incident ouvert est dessiné comme un anneau autour du nœud. Le style de
l'anneau est la distinction pour laquelle toute la page existe — il vous dit
quel nœud rouge a déclenché la cascade et lesquels ne sont rouges qu'à cause
d'elle :

| Anneau | Dessiné quand | Signification |
|---|---|---|
| Rouge plein épais | le contrôle a un incident actif qui lui est propre | ce nœud est la **racine** de la cascade ; son incident est celui qui page |
| Rouge fin en pointillés | le contrôle a un incident actif regroupé sous un autre nœud | ce nœud est **en panne mais le paging est supprimé** : son incident existe et est rattaché à l'incident d'un parent |

Ainsi, un groupe d'anneaux en pointillés autour d'un anneau plein se lit comme
« une panne, plusieurs symptômes », et l'anneau plein en est le point de
départ. Un anneau pulse tant que son contrôle est `down`, sauf si le système
d'exploitation demande une réduction des animations.

## Lire les arêtes {#reading-the-edges}

| Arête | Apparence | Signification |
|---|---|---|
| Dur  | trait plein | une défaillance du parent cause la défaillance de l'enfant dépendant ; l'incident de l'enfant est regroupé au lieu de pager |
| Souple | trait pointillé | les contrôles sont liés, mais ni l'un ni l'autre ne cause l'autre ; le paging n'est pas affecté |

Chaque arête va du **parent au-dessus vers l'enfant dépendant en dessous** :
lisez-la comme « l'enfant dépend du parent ». Il n'y a pas de pointe de flèche —
la disposition de haut en bas porte la direction. Les arêtes sont dessinées
comme des lignes à angle droit qui contournent les cartes, si bien qu'une ligne
ne traverse jamais une boîte de contrôle. Les arêtes partant d'un même parent
partagent un tronc unique qui se divise en bus au-dessus de ses dépendants,
comme un organigramme, si bien qu'un contrôle avec des dizaines de dépendants
se lit comme une seule ligne plutôt que des dizaines (le moteur de disposition
est l'algorithme en couches d'ELK, chargé uniquement par cette page). La
disposition est déterministe : le même graphe se rend dans le même ordre à
chaque fois.

La seconde ligne de chaque nœud montre son type de contrôle et l'UID de son
groupe (`http · <group uid>`), ou son slug s'il n'a pas de type.

## Le panneau de détails {#the-detail-panel}

Cliquez sur un nœud (ou appuyez sur `Entrée` dessus) pour ouvrir un panneau de
détails : un volet latéral sur ordinateur, un volet inférieur sur téléphone. Il
est en lecture seule — chaque action est un lien ou un changement de vue :

| Dans le panneau | Ce que cela vous donne |
|---|---|
| Nom du contrôle | lien vers la page du contrôle |
| Pastille de statut, pastille de type de contrôle | le même vocabulaire que la liste des contrôles |
| Pastille `Disabled` | affichée uniquement lorsque le contrôle est désactivé |
| Ligne d'incident | « Incident ouvert — racine de la cascade » ou « Incident regroupé sous un autre nœud », en correspondance avec l'anneau |
| Type de contrôle, Groupe de contrôles | le groupe est affiché par UID et renvoie à sa page d'édition |
| Dernier changement de statut | temps relatif de la dernière transition de statut |
| **Ouvrir le contrôle** | `/orgs/{org}/checks/{uid}` |
| **Modifier les dépendances** | la page d'édition du contrôle, avec la section Dépendances dépliée (`?section=dependencies`) |
| **Ouvrir les incidents** | la liste des incidents filtrée sur ce contrôle, y compris les résolus |
| **Focaliser ce nœud** / **Effacer le focus** | active ou désactive le mode focus pour ce nœud |
| Fermer (`×`) ou `Échap` | efface la sélection |

## Se déplacer dans un grand graphe {#moving-around-a-large-graph}

| Contrôle | Comportement |
|---|---|
| Déplacement | faites glisser l'arrière-plan du canevas |
| Zoom | molette de la souris ou trackpad au-dessus du canevas, ou les boutons de zoom avant / arrière. Vous pouvez dézoomer jusqu'à 20 % de la vue ajustée, et zoomer jusqu'à ce qu'une carte soit dessinée à trois fois sa taille naturelle (au moins 400 % de la vue ajustée), si bien que tout nœud reste lisible quelle que soit la largeur du graphe |
| **Ajuster** | réinitialise le zoom et le déplacement pour que tout le graphe soit visible. Un changement de filtre, de focus ou de profondeur qui produit une disposition différente la réajuste |
| Profondeur par défaut | racines plus **3** niveaux de dépendants ; les enfants plus profonds se replient en `+N hidden` |
| **Tout déplier** | rend chaque nœud (en mode focus : chaque ancêtre et descendant du nœud focalisé). Il est désactivé quand rien n'est masqué. Lorsque le graphe filtré compte plus de **150** nœuds, il demande une confirmation ; au-delà de **500**, il est désactivé et vous oriente vers les filtres, la recherche ou le focus |
| **Replier** | revient à la vue limitée en profondeur, et masque les enfants révélés via `+N hidden` |
| Mode focus | conserve les ancêtres et descendants du nœud focalisé, **2 niveaux dans chaque sens**, et retire du canevas les nœuds sans rapport ; une ligne « Focalisé sur … » nomme le nœud épinglé. Sur un graphe trop large pour être lu une fois ajusté, focaliser un nœud ouvre la vue zoomée sur lui ; **Ajuster** montre tout le voisinage. Pour changer de focus, survolez un nœud (ou touchez-le sur un écran tactile) et cliquez sur le bouton en forme de réticule dans son coin supérieur droit ; sur le nœud focalisé, qui garde son bouton visible, le même clic efface le focus |
| **Afficher les contrôles déconnectés** | ajoute les contrôles qui ne participent à aucune dépendance comme nœuds sans arête (désactivé par défaut ; une récupération séparée avec `?includeIsolated=true`) |
| **Rafraîchir** | récupère à nouveau le graphe immédiatement |

Deux états vides se distinguent : une organisation sans aucune dépendance
propose un lien vers la liste des contrôles, et une combinaison de filtres sans
aucun résultat propose **Effacer les filtres**.

Si les données stockées contiennent un cycle de dépendance (possible
uniquement si des lignes ont été écrites en dehors de l'API, qui refuse les
cycles), la page ignore une arête pour dessiner le graphe et affiche une
bannière d'avertissement vous demandant de le signaler.

Mises à jour en direct : la page s'abonne aux événements de contrôles et
d'incidents, si bien qu'un contrôle qui bascule en `down` devient rouge, et que
les anneaux d'incident apparaissent et disparaissent, sans rechargement.

## Filtres, et pourquoi l'URL compte {#filters-and-why-the-url-matters}

Les filtres s'exécutent dans le navigateur sur la charge utile récupérée :

| Filtre | Valeurs |
|---|---|
| Statut | multi-sélection parmi les huit statuts ci-dessus |
| Type | un type de contrôle (`http`, `tcp`, …) |
| Groupe | un groupe de contrôles, par UID |
| Type d'arête | toutes les arêtes, dures uniquement, ou souples uniquement |
| Recherche | sous-chaîne insensible à la casse du nom ou du slug du contrôle |

Une arête n'est dessinée que si ses deux extrémités survivent aux filtres de
nœuds, si bien qu'un filtre de statut ou de recherche ne laisse jamais une
ligne pointer vers le vide.

Tout l'état des filtres, de la sélection et du focus vit dans l'URL. Une vue que
vous avez resserrée est donc un lien que vous pouvez coller dans un canal
d'incident :

```text
/orgs/acme/dependency-tree?status=down,degraded&kind=hard&depth=2&q=api
```

| Paramètre de recherche | Signification |
|---|---|
| `status` | statuts séparés par des virgules, p. ex. `down,degraded` ; les valeurs inconnues sont ignorées |
| `type` | un type de contrôle |
| `group` | l'UID d'un groupe de contrôles |
| `kind` | `hard` ou `soft` ; omis signifie toutes les arêtes |
| `q` | texte de recherche de nom/slug |
| `depth` | profondeur repliée, bornée à 1–10 ; défaut 3 |
| `disconnected` | `1` inclut les contrôles sans arête |
| `focus` | UID du nœud en mode focus |
| `sel` | UID du nœud dont le panneau est ouvert |

Le déplacement et le zoom ne sont délibérément *pas* dans l'URL : ils décrivent
votre fenêtre de visualisation, pas le contenu. `sel` et `focus` y sont, si
bien qu'un lien peut ouvrir le panneau sur le nœud dont vous discutez. Un
`?sel=` dont le nœud est masqué par les filtres actuels ouvre quand même le
panneau ; un `?focus=` dont le nœud est filtré est abandonné, car une épingle
sans nœud épinglé serait un mensonge.

## Mobile {#mobile}

Sous le point de rupture `md` (768 px), le canevas SVG est masqué et les mêmes
données sont rendues sous forme de liste groupée et indentée :

- une ligne par contrôle, imbriquée sous son parent, les frères triés par nom ;
- un contrôle avec plusieurs parents apparaît sous chacun d'eux — la topologie
  est un DAG, pas un arbre, donc une ligne répétée est honnête, pas un bogue ;
- un nœud dont les parents ont été filtrés reçoit quand même une ligne au
  premier niveau ;
- chaque ligne est un glyphe de statut plus le nom, et le type de contrôle
  apparaît comme une colonne supplémentaire à partir de 640 px ; les lignes
  mesurent au moins 40 px de haut ;
- toucher une ligne ouvre le panneau de détails comme un volet inférieur.

Il n'y a pas de pincement ni de déplacement sur téléphone : à 375×667, la liste
est la réponse la plus rapide.

## Clavier et accessibilité {#keyboard-and-accessibility}

| Touche | Action |
|---|---|
| `Tab` / `Maj+Tab` | parcourir les nœuds dans l'ordre de disposition ; tant que le panneau est ouvert, le focus reste à l'intérieur |
| `↑` / `↓` | couche précédente / suivante, en conservant l'emplacement horizontal |
| `←` / `→` | nœud précédent / suivant au sein de la même couche |
| `Entrée` ou `Espace` | ouvrir le panneau du nœud focalisé ; appuyer à nouveau pour le fermer |
| `F` | activer ou désactiver le mode focus pour le nœud focalisé |
| `+` | montrer les enfants derrière le `+N hidden` du nœud focalisé |
| `Échap` | fermer le panneau ; sur le canevas, efface aussi le mode focus |

L'anneau de focus est toujours visible, et il est dessiné séparément du trait
de statut afin que les deux ne se masquent jamais. La liste en couches décrite
sous [Mobile](#mobile) est aussi le repli pour les lecteurs d'écran sur
ordinateur : elle reste dans l'arbre d'accessibilité, cachée visuellement, et
chaque ligne annonce son statut sous forme de texte, si bien que rien sur la
page ne dépend de la couleur.

Avec `prefers-reduced-motion: reduce`, la transition de déplacement/zoom et la
pulsation des nœuds en panne sont désactivées. Le déplacement, le zoom et la
navigation au clavier continuent de fonctionner.

## Placer un contrôle sur le graphe {#getting-a-check-onto-the-graph}

Seuls les contrôles reliés à au moins une dépendance apparaissent. Un contrôle
sans parents ni enfants n'est pas sur le graphe — c'est voulu, pas un bogue :

1. Ouvrez le contrôle et choisissez **Modifier**.
2. Dépliez **Dépendances** et ajoutez les contrôles parents.
3. Revenez ici : le contrôle et ses arêtes sont dessinés.

Activez **Afficher les contrôles déconnectés** pour inclure chaque contrôle de
l'organisation, y compris ceux qui n'ont pas encore d'arêtes. Cette vue sert à
trouver les contrôles que vous n'avez pas câblés, pas à les éditer : l'édition
reste sur la page du contrôle.

Les règles complètes d'ajout de dépendances — via la carte, le config-as-code
ou l'API — se trouvent dans
[Dépendances des contrôles](./check-dependencies.md#depends-on-depended-on-by).

## Export vers Mermaid {#export-to-mermaid}

**Copier en Mermaid** copie le graphe de dépendances sous forme de code de
flowchart [Mermaid](https://mermaid.js.org/). Collez-le dans un README, un wiki
ou une pull request (GitHub, GitLab et Notion le rendent), ou donnez-le à un
agent IA, qui lit bien mieux le texte qu'une image du graphe.

```mermaid
flowchart TD
  c_api["API"]
  c_cache["Cache"]
  c_db["Postgres"]
  c_web["Web"]
  c_api --> c_web
  c_cache -.-> c_api
  c_db --> c_api
```

- Chaque contrôle se trouve sous les contrôles dont il dépend, comme sur cette
  page. Les dépendances dures sont des flèches pleines (`-->`), les souples des
  pointillés (`-.->`).
- C'est le graphe de toute l'organisation, pas la vue filtrée. Avec
  **Afficher les contrôles déconnectés** activé, les contrôles sans dépendances
  sont inclus.
- Le statut est omis, car un texte collé est un instantané et un « down » qu'il
  contient serait faux le lendemain. Demandez-le via l'API ou la CLI quand vous
  le voulez (`status=true`, `--status`) : les contrôles en panne, dégradés,
  avec incident ouvert ou désactivés reçoivent alors une classe Mermaid.

Le même texte provient de l'API et de la CLI :

```bash
curl -H "Authorization: Bearer $TOKEN" \
  "https://solidping.acme.com/api/v1/orgs/acme/dependencies?format=mermaid"

sp checks deps graph --format mermaid            # add --status, --include-isolated
```

## Absent de cette version {#not-in-this-version}

- **Pas d'édition dans le graphe.** Les dépendances sont ajoutées et retirées
  sur la page d'édition du contrôle, pas en faisant glisser ni en cliquant sur
  des arêtes ici.
- **Contrôles uniquement.** Il n'y a pas de nœuds agrégés de services
  métier ou de groupes de contrôles, pas de sections par libellé, ni de
  regroupement par région.
- **Pas d'export d'image ni de minimap.** Le graphe s'exporte en texte Mermaid
  (ci-dessus), pas en PNG/SVG/Graphviz, et il n'y a pas de minimap ; utilisez
  le focus, les filtres et le zoom du navigateur à la place.
- **Pas intégré aux incidents.** C'est une page au niveau de l'organisation,
  pas un onglet d'un incident.
- **Pas d'attribution d'astreinte.** Le panneau ne dit pas qui est d'astreinte
  pour un nœud ; il renvoie aux incidents du contrôle à la place.
