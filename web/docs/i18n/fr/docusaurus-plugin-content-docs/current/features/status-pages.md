---
sidebar_position: 3
title: Pages de statut
---

# Pages de statut publiques

SolidPing inclut des pages de statut publiques intégrées qui vous permettent de
partager la disponibilité de vos services avec vos utilisateurs, vos clients ou
les membres de votre équipe — sans authentification.

## Vue d'ensemble {#overview}

Les pages de statut fournissent une vue en temps réel de vos services
supervisés. Chaque organisation peut publier plusieurs pages, et chaque page
affiche :

- L'état actuel de chaque service (up / down / degraded)
- Le pourcentage de disponibilité sur une fenêtre d'historique configurable
- L'historique du temps de réponse par contrôle
- Des groupes de contrôles entiers publiés comme un composant agrégé unique,
  masquant votre topologie interne de sondes
- Des composants agrégés construits à partir de libellés ou de contrôles que
  vous choisissez, si bien qu'un contrôle peut alimenter plusieurs composants
  publics
- L'historique récent des incidents
- Le formatage de la date et de l'heure selon la locale

## Un nouveau contrôle n'apparaît pas {#a-new-check-isnt-showing-up}

Vous avez créé un contrôle et la page de statut ne le liste toujours pas. Rien
n'est cassé : une section décide de ce qu'elle contient, et il y a quatre
manières de décider.

| Mode d'appartenance de la section | Ce qui arrive à un contrôle créé plus tard |
|---|---|
| **Manuel** (le défaut) | Rien. Vous ajoutez chaque composant vous-même. |
| **Tous les contrôles** | Il apparaît de lui-même, dès qu'il existe. |
| **Par libellé** | Il apparaît de lui-même, s'il porte tous les libellés de la règle. |
| **Par groupe** | Il apparaît de lui-même, s'il est membre du groupe de contrôles de la règle. |

Chaque section qui existe déjà est **manuelle**, car l'inclusion automatique
n'est jamais appliquée à une page sur laquelle vous ne l'avez pas demandée —
sur une page publique, c'est une décision de divulgation, pas une commodité.

Deux façons de corriger :

- **Ajouter ce seul contrôle.** Sur la page du contrôle, cliquez sur **Publier
  sur une page de statut** et choisissez la section. Si le contrôle est déjà
  publié — directement, via son groupe de contrôles ou via une règle
  d'appartenance — la boîte de dialogue le dit au lieu de l'ajouter deux fois.
- **Cesser de le faire à la main.** Ouvrez la page de statut, modifiez la
  section et réglez **Appartenance** sur *Tous les contrôles*, *Par libellé* ou
  *Par groupe*. À partir de là, les contrôles correspondants apparaissent
  d'eux-mêmes. Voir [Sections dynamiques](#dynamic-sections).

Sur une page publique, préférez **Par libellé** avec un libellé d'inscription
tel que `public=true` : *Tous les contrôles* publie chaque contrôle futur dès
sa création, y compris les contrôles jetables nommés d'après des noms d'hôtes
internes.

## Structure {#structure}

Une page de statut est organisée en **sections** et **ressources** :

- **Les sections** regroupent des services apparentés (par exemple « API »,
  « Base de données », « Frontend »). Les sections sont ordonnées et peuvent
  être réordonnées.
- **Les ressources** sont les composants à l'intérieur d'une section. Une
  ressource cible **un contrôle, un groupe de contrôles ou un agrégat de
  contrôles** (voir [Composants agrégés](#aggregated-components)) — exactement
  l'un d'entre eux. Chaque ressource peut avoir un nom d'affichage public et une
  explication qui remplacent le nom interne, si bien que vous contrôlez
  exactement ce que voient les visiteurs.

### Sections repliables {#collapsible-sections}

Sur une longue page, activez **Repliée par défaut** dans la boîte de dialogue
d'une section. Sur la page publique, la section commence alors fermée et son
en-tête affiche toujours un point coloré et un résumé tel que « 8/10
opérationnel ». Une section qui n'est pas entièrement opérationnelle (degraded,
down, en maintenance ou inconnue) s'ouvre toujours d'elle-même, si bien qu'une
section repliée ne peut jamais masquer une panne. Les visiteurs peuvent ouvrir
et fermer librement les sections ; leur choix n'est pas mémorisé. L'API
l'expose comme `settings.collapsedByDefault` sur les sections (le
`collapsedByDefault` de niveau supérieur de la v0.63.0 a disparu), et la charge
utile publique porte le `status` et les `statusCounts` en direct de chaque
section.

### Colonnes de section {#section-columns}

Une section comptant de nombreux composants peut les lister en 2 ou 3 colonnes
au lieu d'une : choisissez **Colonnes** dans la boîte de dialogue de la section.
Sur la page publique, les lignes se placent côte à côte à partir d'une largeur
de tablette (3 colonnes exigent une largeur d'ordinateur de bureau), et un
téléphone affiche toujours une seule colonne. Une section multi-colonnes
abandonne le graphique de temps de réponse par ligne pour rester compacte, et
la page s'élargit dès qu'au moins une section utilise des colonnes. L'API
l'expose comme `settings.columns` (1 à 3, 1 si non défini) sur les sections. Le
manifeste porte aussi `settings.columns` et `settings.collapsedByDefault`.

Le contenu d'une section est organisé à la main par défaut. Elle peut au lieu
de cela porter une règle d'appartenance — « tous les contrôles », ou « chaque
contrôle portant le libellé `public=true` » — si bien que les services créés
plus tard apparaissent d'eux-mêmes ; voir [Sections dynamiques](#dynamic-sections).

Dans le tableau de bord, la boîte de dialogue **+** d'une section permet de
cocher plusieurs contrôles et de les ajouter d'un coup, ou d'appuyer sur
**Ajouter tous les contrôles** pour ajouter chaque contrôle pas encore dans la
section (décochez ceux à laisser de côté). Via l'API,
`POST .../sections/{section}/resources/bulk` accepte `checkUids` (jusqu'à
200) ; les contrôles déjà dans la section sont ignorés, et toute la requête est
appliquée dans une seule transaction.

## Composants de groupe {#group-components}

Un seul hôte est souvent sondé plusieurs fois — TCP, HTTP, TLS, RDP. Publier
les quatre contrôles en dit à vos visiteurs bien plus sur votre topologie de
supervision interne qu'ils n'ont besoin de savoir, et cela quadruple la
longueur de votre page.

Pointez une ressource vers un **groupe de contrôles** à la place et elle se
rend comme **un** composant. Rien sur les membres du groupe n'atteint la page
publique : aucun nom de membre, aucun type de membre, pas même combien ils
sont.

### Statut {#status}

Le statut du composant est regroupé à partir des contrôles membres
**activés** du groupe :

| Membres | Le composant affiche |
|---|---|
| Tous up | **Up** |
| Tous down | **Down** |
| Certains — mais pas tous — down | **Degraded** |
| Aucun down, au moins un warning | **Warning** |
| Aucun down ni warning, au moins un membre a cessé de rapporter | **No data** |
| Aucun membre, ou aucun ne rapporte encore | **No data** |

Un seul contrôle qui a cessé de rapporter (aucun vrai résultat pendant
`max(3 × period, 5 min)`) affiche **No data, last checked 13:41**, jamais
« opérationnel ». Une page dont tous les composants affichent no data montre
**Status unknown**.

Un membre dans l'état transitoire « validating » s'affiche toujours up
publiquement, exactement comme un contrôle autonome — le composant ne devient
rouge qu'une fois la défaillance confirmée. Les membres désactivés sont
entièrement ignorés.

### Disponibilité {#availability}

Par panier de temps (un jour, ou une heure dans la vue 24h), la disponibilité
est la **moyenne pondérée** entre les membres :

```
availability = sum(successful checks across members) / sum(total checks across members) × 100
```

C'est la même formule qu'un contrôle unique utilise déjà, étendue au groupe —
pas une moyenne des pourcentages par membre. Ainsi, un membre sondé toutes les
10 secondes pèse proportionnellement plus dans un panier qu'un sondé toutes les
5 minutes, ce qui est ce que vous voulez : le nombre reflète combien de sondes
ont réellement réussi.

Un membre **sans aucune donnée** dans un panier n'y contribue pas — il n'est
pas compté comme un zéro. Un panier dans lequel aucun membre n'a rapporté se
rend en « no data », exactement comme un contrôle unique silencieux.

Les composants de groupe ne publient pas de graphique de temps de réponse.
Entrelacer les latences de plusieurs membres dans un seul tracé n'aurait aucun
sens, et cela exposerait le minutage par membre — précisément ce que le
composant de groupe existe pour masquer. La barre de disponibilité est la
surface de performance publique du groupe.

### Maintenance {#maintenance}

Un composant de groupe affiche le badge « Scheduled Maintenance » lorsqu'une
fenêtre de maintenance active cible **le groupe** *ou* **l'un de ses contrôles
membres**. Vous pouvez donc planifier la maintenance à la granularité qui vous
semble naturelle et la page publique reste correcte.

### Mise en place {#setting-one-up}

Dans le tableau de bord, ouvrez la page de statut, cliquez sur **+** sur une
section, basculez la boîte de dialogue sur l'onglet **Groupe** et choisissez le
groupe. La cible d'un composant existant peut être changée plus tard — y compris
basculer entre un contrôle et un groupe — avec l'icône crayon sur sa ligne.

Via l'API, `POST .../sections/{section}/resources` accepte `checkUid` **ou**
`checkGroupUid` (un UID ou un slug pour l'un comme l'autre). Envoyer les deux —
ou ni l'un ni l'autre — est une `VALIDATION_ERROR` nommant les deux champs. Un
`PATCH` sur une ressource existante accepte la même paire pour la déplacer vers
une autre cible.

Depuis la CLI :

```bash
sp status-pages resources create public core --check-group web-frontend
```

## Composants agrégés {#aggregated-components}

Un composant de groupe lie la page publique à votre manière d'organiser les
contrôles : un contrôle appartient à un groupe au plus, si bien qu'une
dépendance partagée (une base de données, une API centrale) ne pouvait
alimenter qu'un seul composant public. Un **composant agrégé** lève cette
limite. Il se rend exactement comme un composant de groupe — un nom, un statut
regroupé, une barre de disponibilité, pas de graphique de temps de réponse,
membres jamais listés — mais vous choisissez ses membres sur la page de statut
elle-même, de l'une des trois manières suivantes :

| Source | Membres |
|---|---|
| **Groupe de contrôles** | Les contrôles du groupe (le composant de groupe ci-dessus) |
| **Libellés** | Chaque contrôle portant **tous** les libellés `key=value` donnés, maintenant et à l'avenir. Les contrôles internes ne correspondent jamais. |
| **Contrôles** | Les contrôles que vous choisissez à la main (contrôles internes inclus). |

Un contrôle peut être membre d'autant de composants agrégés que vous voulez, sur
autant de pages que vous voulez, et peut aussi être montré seul sur la même
page — tout en restant dans son unique groupe. Les règles de statut,
disponibilité et maintenance sont celles du groupe : tous les membres activés
down se lit down, certains down se lit degraded, les membres désactivés sont
ignorés, et une fenêtre de maintenance sur un membre (ou sur le groupe d'un
membre) met le composant en maintenance. Un composant agrégé exige un **nom
public** : il n'y a pas de nom de groupe sur lequel retomber.

L'appartenance suit les libellés d'elle-même. Ajoutez le libellé à un contrôle
et il rejoint le composant ; retirez-le, ou supprimez le contrôle, et il le
quitte — sans aucune action sur la page de statut. Un contrôle choisi à la main
qui est supprimé quitte le composant aussi ; le tableau de bord le liste comme
supprimé et le retire de la liste lors de votre prochain enregistrement.
Au-delà de 200 contrôles correspondants, les 200 premiers par nom sont membres
et le tableau de bord dit combien ont été laissés de côté.

Les incidents sur les membres sont auto-publiés comme ceux d'un groupe : une
entrée publique par panne du composant sur chaque page, nommée par son nom
public, rejointe par les autres membres qui échouent tant qu'elle est ouverte,
et fermée quand le dernier d'entre eux se rétablit. Un contrôle dans plusieurs
composants agrégés d'une même page (ou montré aussi seul dessus) reçoit
malgré tout une seule entrée sur cette page, avec un niveau sur chaque
composant. Un contrôle qui quitte le composant pendant qu'une entrée est
ouverte ne touche pas l'entrée.

Dans le tableau de bord, cliquez sur **+** sur une section, basculez sur
l'onglet **Agrégé** et choisissez la source. La ligne montre alors combien de
contrôles le composant regroupe, et avertit quand la règle ne correspond à
rien.

Via l'API, `POST .../sections/{section}/resources` prend un `selector` au lieu
de `checkUid` ou `checkGroupUid`, avec un `publicName` :

```json
{ "selector": { "labels": { "tier": "core" } }, "publicName": "Core API" }
{ "selector": { "checkUids": ["api-health", "db-primary"] }, "publicName": "Checkout" }
```

`checkUids` accepte des UID ou des slugs et stocke des UID. Le sélecteur et le
nombre de membres ne figurent que sur les réponses authentifiées : la page
publique ne montre jamais la règle, les membres ni combien ils sont.

## Sections dynamiques {#dynamic-sections}

Par défaut, une section est **organisée à la main** : vous ajoutez chaque
composant vous-même, et c'est exactement ce qui se passe pour chaque section qui
existe déjà. Le problème d'une page organisée à la main est silencieux : un
nouveau service sort, son contrôle est créé, le contrôle tombe en panne — et la
page (ou le wallboard du bureau qui la lit) reste **verte**, parce que personne
n'a pensé à l'y attacher. Un tableau qui ment en vert est pire que pas de
tableau.

Une section peut au lieu de cela porter une **règle d'appartenance**, et
SolidPing garde ses composants synchronisés pour vous. Trois règles sont
disponibles :

| Règle | Signification |
|---|---|
| **Tous les contrôles** | Chaque contrôle de l'organisation, maintenant et à l'avenir |
| **Par libellé** | Chaque contrôle portant **tous** les libellés `key=value` donnés |
| **Par groupe** | Chaque contrôle d'un [groupe de contrôles](./check-groups.md), maintenant et à l'avenir |

La correspondance par libellé est un ET, et les valeurs sont exactes — un
contrôle portant `env=staging` ne correspond pas à `env=prod`. Il n'y a pas de
wildcard.

Les contrôles internes ne sont jamais correspondus par aucune règle.

Si le groupe d'une règle **Par groupe** est supprimé, la règle ne correspond à
rien : les composants qu'elle possédait sont retirés et le tableau de bord
affiche un avertissement ambre sur la section, si bien qu'une section vide ne
ressemble jamais à un choix délibéré. La règle elle-même est conservée —
choisissez un autre groupe ou un autre mode pour remplir de nouveau la section.

### Recommandé : inscription par libellé {#recommended-label-opt-in}

Préférez **Par libellé** avec un libellé que vous contrôlez, tel que
`public=true` (voir [Libellés](./labels.md)) :

```bash
curl -X PATCH http://localhost:4000/api/v1/orgs/default/checks/payments-api \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"labels": {"public": "true"}}'
```

Vous pouvez aussi le définir dans le champ **Labels** du formulaire du contrôle,
ou dans un document [config-as-code](./config-as-code.md).

Cela inverse le risque. Avec **Tous les contrôles**, chaque contrôle que vous
créez est publié sauf si vous pensez à l'en empêcher. Avec un libellé, un
contrôle est privé jusqu'à ce que quelqu'un ajoute délibérément le libellé — la
décision de publication vit sur le contrôle, à côté de la personne qui sait si
le service peut être nommé sans risque.

### Sur une page publique, lisez ceci deux fois {#on-a-public-page-read-this-twice}

Une règle d'appartenance sur une page **publique** signifie que chaque contrôle
correspondant **actuel et futur** apparaît sur l'internet public, y compris les
contrôles créés plus tard. Un contrôle jetable nommé
`pg-primary-eu-west-1.internal` devient visible dès que vous le créez. Le
tableau de bord affiche un avertissement chaque fois que vous activez une règle
sur une page publique, avec une formulation plus forte pour **Tous les
contrôles** — il est là parce que c'est réellement facile de se tromper.

Les pages privées et protégées par mot de passe ne portent aucun tel risque, ni
aucun avertissement.

### Comportement {#how-it-behaves}

- **Le placement manuel gagne.** Un contrôle que vous avez ajouté à la main,
  n'importe où sur la page, n'est jamais dupliqué par une règle. En ajouter un
  à la main pour un contrôle que la règle a déjà placé dans cette section
  reprend le composant, en conservant votre nom public. Retirez le composant
  manuel et la règle adopte à nouveau le contrôle à son prochain passage.
- **Les composants automatiques appartiennent à la règle.** Ils portent un
  badge `auto` et ne peuvent pas être supprimés, réordonnés ou replacés
  individuellement — le tableau de bord masque ces contrôles et l'API répond
  `409 CONFLICT`, car une telle édition serait annulée au prochain passage et
  un changement qui rapporte le succès puis se révertit en silence est pire
  qu'un refus. Changez la règle à la place. Leur nom public et leur explication
  *restent* modifiables. Ce sont sinon des composants ordinaires : même statut,
  même historique de disponibilité, même comportement sur la page publique.
- **L'ordre est stable.** Les composants manuels conservent leurs positions et
  viennent en premier ; les automatiques suivent par ordre alphabétique. Deux
  chargements de page ne mélangent jamais rien.
- **La suppression est immédiate.** Retirez le libellé, ou supprimez le
  contrôle, et le composant disparaît.
- **Les sections se mélangent librement.** Une page peut accueillir une section
  organisée à la main « Cœur » et une section dynamique « Tout le reste ».
- **Les groupes de contrôles ne sont pas touchés.** Une règle n'ajoute jamais
  que des contrôles individuels ; un composant de groupe reste exactement
  comme vous l'avez configuré.
- **Les grandes règles sont plafonnées** à 200 composants automatiques par
  section. Au-delà, la section montre un préfixe alphabétique stable et le
  tableau de bord vous dit combien sont masqués — resserrez la règle avec des
  libellés pour voir le reste.

Deux choses gardent la page honnête : une règle est réappliquée immédiatement
après chaque création, mise à jour ou suppression de contrôle, et réappliquée
encore quand la page est vue, si bien qu'un composant ne peut jamais disparaître
en silence.

### Publier « tout un groupe » : deux mécanismes, pas un {#publishing-a-whole-group-two-mechanisms-not-one}

« Montrer tout ce groupe » a deux réponses dans SolidPing, et elles ne sont pas
interchangeables — elles diffèrent en ce qu'un visiteur voit. Une règle
d'appartenance n'ajoute que des **contrôles individuels** ; elle n'adopte jamais
un groupe.

|                                | **Composant de groupe** | **Règle de groupe** |
|---|---|---|
| Ce que vous configurez         | Une ressource ciblant un **groupe** de contrôles | Une section dont l'appartenance est **Par groupe** (ou **Par libellé**) |
| Ce que la page montre          | **Un** composant pour tout le groupe | **Un composant par contrôle membre** |
| Noms, types, nombre des membres | Jamais publiés | Publiés, une ligne chacun |
| Statut                         | Regroupé : degraded quand certains membres sont down | Le statut propre de chaque contrôle, côte à côte |
| Disponibilité                  | Moyenne pondérée entre les membres | Par contrôle |
| Graphique de temps de réponse  | Aucun | Un par contrôle |
| Un nouveau contrôle rejoint    | Apparaît à l'intérieur du regroupement dès qu'il rejoint le groupe | Apparaît comme une nouvelle ligne dès qu'il rejoint le groupe (ou porte les libellés) |
| En retirer un                  | Déplacez le contrôle hors du groupe | Déplacez le contrôle hors du groupe (ou retirez le libellé) |
| Le groupe est supprimé         | Le composant se rend sans aucune information vivante | La section se vide et le tableau de bord vous avertit |

Choisissez le **composant de groupe** quand le groupe est un détail
d'implémentation — quatre sondes contre un même hôte, par exemple — et que la
page publique doit montrer un seul service. Choisissez la **règle de groupe**
quand chaque contrôle membre est un service que vos visiteurs reconnaissent par
son nom et veulent voir individuellement — y compris les contrôles ajoutés au
groupe le mois prochain, sans libellé à penser à définir.

Ils se composent — une page peut accueillir une section organisée à la main de
composants de groupe et une section dynamique de contrôles par libellé — mais
ils ne se connaissent pas. Une règle déduplique contre les composants de
**contrôles individuels** n'importe où sur la page, et contre les autres
règles ; elle ne regarde **pas** à l'intérieur d'un composant de groupe. Ainsi,
un contrôle qui est à la fois membre d'un groupe publié et correspondu par une
règle de libellé est publié deux fois : une fois fondu dans le regroupement du
groupe, une fois comme sa propre ligne. Si ce n'est pas ce que vous voulez,
retirez le libellé des contrôles membres que vous publiez via le groupe.

### Via l'API {#via-the-api}

`selector` est un champ d'une section :

```bash
# Every check labelled public=true
curl -X POST -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"name":"Services","slug":"services","selector":{"labels":{"public":"true"}}}' \
  'https://solidping.io/api/v1/orgs/acme/status-pages/public/sections'

# Every check in the organization
curl -X PATCH -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"selector":{"all":true}}' \
  'https://solidping.io/api/v1/orgs/acme/status-pages/public/sections/services'

# Every check in one check group (the group's UID; its slug is accepted too
# and canonicalised to the UID on save)
curl -X PATCH -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"selector":{"checkGroupUid":"b6c1…"}}' \
  'https://solidping.io/api/v1/orgs/acme/status-pages/public/sections/services'

# Back to hand-curated (removes the components the rule owned)
curl -X PATCH -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"selector":null}' \
  'https://solidping.io/api/v1/orgs/acme/status-pages/public/sections/services'
```

Omettre `selector` sur un `PATCH` laisse la règle tranquille ; envoyer `null`
l'efface. Les clés inconnues sont rejetées, ainsi que `{}`, un objet `labels`
vide, et le réglage de plus d'un des champs `all`, `labels` et `checkGroupUid` —
une règle qui ne correspond silencieusement à rien pour toujours est la
défaillance que cette fonctionnalité existe pour éliminer, si bien qu'une
coquille est une `VALIDATION_ERROR` plutôt qu'une section vide. Un
`checkGroupUid` qui n'existe pas dans l'organisation de la page (inconnu,
supprimé, ou appartenant à une autre organisation) est rejeté de la même
manière.

Les composants automatiques sont marqués `managedBySelector: true` dans la
réponse de l'API.

## Configuration {#configuration}

Les pages de statut se gèrent par organisation depuis le tableau de bord
(**Paramètres → Pages de statut**) ou via l'API. Options principales par page :

| Option | Description |
|--------|-------------|
| Nom / Slug | Identité de la page et chemin d'URL public |
| Description | Texte d'introduction optionnel |
| Activée | Bascule la visibilité publique |
| Par défaut | Marque une page comme celle par défaut de l'organisation |
| Afficher la disponibilité | Affiche les pourcentages de disponibilité globaux et par jour |
| Afficher le temps de réponse | Affiche l'historique du temps de réponse par contrôle |
| Afficher les mises à jour récentes | Affiche la chronologie des mises à jour récentes (et son contrôle Afficher les mises à jour plus anciennes) sur la page publique |
| Afficher les incidents passés | Permet aux visiteurs de déplier l'historique des incidents passés sur la page publique |
| Jours d'historique | Taille de la fenêtre de recul (défaut 90 jours) |
| Exclure la maintenance planifiée | Laisse hors des barres et des pourcentages de disponibilité les sondes exécutées pendant une fenêtre de maintenance active (activé par défaut, voir plus bas) |
| Langue | Locale utilisée pour le formatage des dates sur la page publique |
| Visibilité | `Public`, `Private` (membres connectés uniquement) ou `Password protected` (voir plus bas) |
| Logo / Favicon | Vos propres ressources de marque, remplaçant le symbole SolidPing (voir plus bas) |
| Masquer « Powered by SolidPing » | Marque blanche du pied de page, lorsque votre offre l'inclut (voir plus bas) |
| CSS personnalisé | Votre propre feuille de style, appliquée à la page publique (voir plus bas) |
| Publier automatiquement les incidents | Transforme automatiquement les incidents de supervision en incidents publics (voir plus bas) |
| Délai de publication | Rebond avant qu'un incident ne devienne public (défaut 60 s) |
| Quand l'incident se résout | `always` / `if_untouched` / `never` |

### Maintenance planifiée et disponibilité {#planned-maintenance-and-availability}

Par défaut, la maintenance planifiée ne compte pas comme indisponibilité sur une
page de statut. Les sondes enregistrées pendant qu'une
[fenêtre de maintenance](./maintenance-windows.md) active couvrait le contrôle
sont laissées hors de chaque barre de disponibilité et de chaque pourcentage de
disponibilité, y compris celui au niveau de la page. Une barre dont les échecs
ont tous eu lieu pendant la maintenance, ou qui n'a été mesurée que pendant la
maintenance, est dessinée dans la couleur de maintenance (bleu) et son
info-bulle dit « Scheduled Maintenance », si bien que le travail planifié reste
visible. Une vraie panne hors de la fenêtre garde son ambre ou son rouge.

Cela fonctionne aussi pour les fenêtres passées : chaque résultat enregistré
pendant une fenêtre est marqué au moment où il est écrit, si bien qu'une page
lit les bons nombres dès qu'elle est mise à niveau. Pour compter la maintenance
comme toute autre sonde, désactivez **Exclure la maintenance planifiée** dans
les options d'affichage de la page, ou envoyez
`settings.availability.excludeMaintenance: false` via l'API.

Ce réglage de page est indépendant du réglage **Exclure la maintenance
planifiée** de l'organisation, qui pilote le tableau de bord, les badges et
l'e-mail du rapport de disponibilité (voir
[Fenêtres de maintenance](./maintenance-windows.md#dashboard-availability)).
Les SLO ont leur propre option `excludeMaintenance`.

### Noms de régions sur le graphique {#region-names-on-the-chart}

Lorsqu'un contrôle s'exécute depuis plusieurs régions, l'info-bulle et la
légende du graphique étiquettent chaque région avec son nom et son emoji (par
exemple « Europe West »), pas son slug. Une région sans nom retombe sur son
slug. Une localisation privée est renommée depuis sa page d'édition dans le
tableau de bord (Organisation > Localisations privées).

### Ce qu'est un point de temps de réponse {#what-a-response-time-point-is}

Chaque point d'un graphique de temps de réponse d'un composant est un **p95 sur
une période**, pas une seule sonde, et la période dépend de l'âge du point :

| Position sur le graphique | Un point couvre | Calculé à partir de |
|---|---|---|
| L'extrémité récente (les dernières ~26 h) | 15 minutes sur une page 24 h, 1 heure sur toute page plus longue | chaque sonde de ce panier |
| Le milieu | 1 heure | le regroupement horaire |
| L'extrémité ancienne | 1 jour | le regroupement quotidien |

Ainsi, tout le graphique est du même type de nombre d'un bout à l'autre, et le
nombre de sondes de l'info-bulle (« 58/60 ») vous dit de combien de sondes le
point a été calculé. Le point le plus récent est le panier encore ouvert, et il
bouge à mesure que les sondes arrivent.

Avant SolidPing 0.30, l'extrémité récente fonctionnait différemment : elle
traçait des sondes individuelles, amincies pour tenir dans le graphique, si bien
qu'un point pouvait être une sonde arbitraire représentant quatre-vingt-dix
minutes de supervision. Ces graphiques étaient plus bruités, et leurs pics ne
représentaient pas nécessairement quoi que ce soit.

## Image de marque {#branding}

Une page de statut peut porter votre marque plutôt que la nôtre.

### Logo et favicon {#logo-and-favicon}

Téléversez-les depuis **Page de statut → Modifier → Branding** :

- **Logo** — PNG, JPEG, WebP, GIF ou SVG, jusqu'à 1 Mo. Une fois défini, il
  *remplace* le symbole SolidPing dans l'en-tête de la page plutôt que de
  s'installer à côté.
- **Favicon** — ICO, PNG, WebP, GIF ou SVG, jusqu'à 256 Ko. Il s'applique aussi
  sur votre domaine personnalisé, pas seulement sur l'URL hébergée par
  SolidPing.

Les deux sont servis depuis une URL publique stable que vous pouvez coller
n'importe où. Cette URL cesse de fonctionner dès que la ressource est
**remplacée**, **retirée**, ou que la page est **supprimée**.

:::caution Désactiver une page ne masque pas son logo

Éteindre une page — ou la passer en **private** ou **password** — met la *page*
hors ligne, mais les URL du logo et du favicon continuent de se résoudre. Ce
sont des liens stables et indevinables vers une image, pas vers quoi que ce soit
de votre supervision, et sur une page protégée par mot de passe le logo est de
toute façon ce que les visiteurs voient au-dessus de l'invite.

Pour mettre une image téléversée hors ligne, **effacez-la** (ou remplacez-la).
Désactiver la page ne suffit pas.

:::

Le crochet CSS `sp-logo` s'applique toujours à un logo téléversé, si bien que
votre CSS personnalisé existant continue de fonctionner.

### Nom et logo de l'organisation {#organization-name-and-logo}

L'en-tête montre aussi le nom de votre organisation à côté du logo, sur la page
et sur sa [vue TV](#tv-mode). Lorsque la page n'a pas de logo propre, le logo de
l'organisation (défini dans le profil de l'organisation) est montré à la place
du symbole SolidPing ; un logo de page gagne toujours. Seul un logo téléversé
vers SolidPing est montré : un logo d'organisation donné comme URL externe est
ignoré, car les pages de statut ne chargent des images que depuis leur propre
origine. La marque blanche ne masque ni le nom ni le logo de l'organisation.

### Marque blanche {#white-label}

Activer **Masquer « Powered by SolidPing »** retire le lien du pied de page de
la page publique. Il prend effet lorsque votre offre inclut la marque blanche —
sur une instance auto-hébergée c'est toujours le cas, et sur SolidPing Cloud
cela vient avec une offre payante. Le réglage est stocké dans les deux cas, si
bien qu'une mise à niveau l'applique immédiatement, sans rien à recocher. La
ligne de version reste : c'est une information sur l'instance, pas une
publicité, et les réponses du support en dépendent.

## Pages privées et protégées par mot de passe {#private-and-password-protected-pages}

La visibilité a trois réglages :

| Réglage | Ce que voient les visiteurs |
|---|---|
| **Public** | N'importe qui avec le lien voit la page. |
| **Private** | Seuls les membres connectés de votre organisation voient la page. Pour tous les autres, ses URL publiques répondent exactement comme si la page n'existait pas. |
| **Password protected** | La page demande un mot de passe, puis s'affiche normalement. |

**Private** est celui à utiliser pour une page interne. Un membre de
l'organisation connecté au tableau de bord l'ouvre avec **Voir** et la voit
comme tout visiteur, avec un avis « Private » en haut. N'importe qui d'autre,
y compris un membre d'une autre organisation, reçoit « Status Page Not Found ».
Une page privée n'est jamais servie aux membres sur un domaine personnalisé : la
session du tableau de bord vit uniquement sur l'hôte SolidPing, utilisez donc
l'URL SolidPing pour une page interne. Les membres connectés sautent aussi le
mot de passe d'une page protégée par mot de passe de leur propre organisation.

**Password protected** est celui à utiliser pour une page de statut que vous
partagez avec vos clients mais pas avec l'internet. Définissez un mot de passe
(au moins 6 caractères) et envoyez-le aux personnes qui doivent voir la page.

Un visiteur qui ouvre la page reçoit un unique champ de mot de passe. Une fois
qu'il le saisit, son navigateur détient un déverrouillage pendant 12 heures —
sur ce nom d'hôte uniquement, si bien qu'un déverrouillage obtenu sur votre
domaine personnalisé ne voyage jamais ailleurs. Tout ce que la page expose est
fermé derrière lui : la page elle-même, l'historique des incidents, le flux
Atom, l'endpoint de résumé, le badge et le formulaire d'abonnement.

Deux choses à savoir :

- **Changer le mot de passe déconnecte tout le monde immédiatement.** Il n'y a
  pas d'étape de révocation séparée ; les déverrouillages de l'ancien mot de
  passe cessent simplement de fonctionner.
- **Les personnes déjà abonnées continuent de recevoir des notifications.**
  Verrouiller une page conditionne qui peut la *regarder*, jamais qui s'est déjà
  inscrit aux mises à jour.

Les tentatives avec un mauvais mot de passe sont limitées en débit, si bien que
le mot de passe n'a pas à être assez long pour survivre seul à un script de
force brute.

## Mode TV {#tv-mode}

N'importe quelle page de statut peut être mise sur un téléviseur de bureau en
ajoutant `/tv` à son URL : une seule vue sans défilement avec de gros caractères,
un signal d'état dominant, un nombre de disponibilité en direct et des durées
d'incident qui défilent. Rien à configurer — elle réutilise la curation, la
marque et les seuils de cette page.

Une page non publique a besoin d'un **token kiosque** pour qu'un écran sans
surveillance puisse la rendre (le déverrouillage par mot de passe de 12 heures
ne peut pas survivre à une nuit ; une page privée renvoie un 404). Voir
[Mode TV](status-page-tv-mode.md).

Combinez-la avec une [section dynamique](#dynamic-sections) pour un wallboard
que personne n'a besoin d'entretenir : une page **privée**, une section réglée
sur **Tous les contrôles**, et un token kiosque sur le téléviseur. Chaque
contrôle que l'équipe crée est sur l'écran dès qu'il existe, et parce que la
page est privée il n'y a rien à divulguer — ce qui fait de **Tous les contrôles**
la bonne règle ici et la mauvaise sur une page publique.

## Sans JavaScript {#without-javascript}

Un visiteur avec JavaScript désactivé reçoit un instantané simple d'une page
publique au lieu d'un écran vide : le statut global, chaque composant avec son
statut actuel, son pourcentage de disponibilité et sa barre de disponibilité,
les incidents et maintenances actifs, et le lien du flux. Il se recharge chaque
minute. Les graphiques de temps de réponse et l'historique des incidents ont
besoin de JavaScript.

Les pages protégées par mot de passe et privées ne montrent rien sans
JavaScript.

## Mise en cache {#caching}

Une page **publique** est servie avec `Cache-Control: public, max-age=60` (le
flux Atom reçoit 300 s), si bien que les navigateurs, les CDN et les proxies
d'entreprise peuvent absorber le pic de trafic qui arrive exactement quand votre
infrastructure passe déjà une mauvaise journée. Un changement de statut
apparaît malgré tout en moins d'une minute.

Une page **privée** ou **protégée par mot de passe** est servie avec
`Cache-Control: private, no-store` à la place, sur chacune de ses URL publiques —
la page, le résumé, le badge, l'historique des incidents, le flux — si bien
qu'aucun cache partagé nulle part ne retient son corps.
Cela reste vrai après qu'un visiteur l'a déverrouillée : le déverrouillage
appartient à ce visiteur, pas au proxy devant lui. Les réponses « not found »
sont aussi `no-store`, si bien qu'on ne peut pas sonder un cache pour savoir
quelles pages existent.

## Incidents {#incidents}

Une page de statut montre deux choses différentes, et il vaut la peine de les
distinguer :

- la **grille de composants** — un point par contrôle ou groupe, basculant
  vert/ambre/rouge de lui-même ;
- **les incidents** — le récit. Un titre, un état, et une liste additive
  d'explications sur ce qui se passe.

### Page, publication, mise à jour {#page-publication-update}

Trois choses de cette famille ont des noms similaires et signifient des choses
différentes. Toute la section ci-dessous se lit plus facilement une fois qu'on
les a séparées :

| Terme | Ce que c'est | Où l'éditer |
|---|---|---|
| **Page de statut** | le site public lui-même — ses composants, sa marque, son domaine et ses réglages | **Pages de statut** |
| **Publication d'incident** | un incident public sur cette page : un titre lisible par les clients, un état public, et le fil de mises à jour dessous | **Pages de statut → la page → l'incident** |
| **Mise à jour de statut** | un billet sur la chronologie | **Mises à jour & avis**, ou depuis l'intérieur d'une publication |

**Une publication n'est pas l'incident.** L'incident opérationnel est
l'enregistrement interne : il porte les métadonnées d'accusé de réception et de
mise en veille, un titre interne auto-généré et des diagnostics bruts de sondes,
dont aucun ne doit jamais atteindre un client. La publication est la couche qui
dit « cet incident est visible sur cette page de statut, sous ce titre lisible
par les clients, dans cet état ». Une publication peut aussi exister sans aucun
incident derrière — c'est ce que vous obtenez quand vous en écrivez une à la
main.

**Une mise à jour est un billet.** Elle appartient toujours à une page de
statut. Quand elle est filetée sous une publication, elle est une entrée de la
chronologie de cet incident, et la liste sur **Mises à jour & avis** renvoie à
la publication à laquelle elle appartient. Une mise à jour peut tout aussi bien
se suffire à elle-même : un avis `maintenance` ou une annonce `info` n'a aucun
incident derrière et ne renvoie nulle part. Les mises à jour écrites par le
pipeline d'auto-publication n'ont pas d'auteur ; celles que vous écrivez en ont.

**Le vocabulaire d'état public est délibérément le sien.** Une publication
parcourt `investigating → identified → monitoring → resolved`, qui est le
vocabulaire que les clients lisent déjà sur la chronologie. L'incident interne
est simplement actif ou résolu. Les deux sont tenus séparés à dessein : passer
une publication à `monitoring` est une déclaration à vos clients, pas un
changement de l'enregistrement opérationnel, et un incident résolu dont la
publication est encore `investigating` est un état réel (et visible) dans
lequel vous pouvez être.

Avant cette fonctionnalité, seule la grille était automatique : un contrôle qui
tombait en panne devenait un point rouge et ne disait rien de plus. Si personne
n'était réveillé pour écrire une mise à jour, les visiteurs voyaient un point
rouge sans explication. Les incidents corrigent cela.

### Publication automatique {#automatic-publication}

Lorsque `Publier automatiquement les incidents` est activé, un incident qui
s'ouvre sur un contrôle affiché par la page devient un incident public, avec un
titre modélisé construit à partir du **nom public** du composant et une première
mise à jour « investigating ».

Quatre choses empêchent une publication :

| Situation | Comportement |
|---|---|
| L'incident se résout pendant le délai de publication | Rien n'est jamais publié — un court accroc reste privé |
| L'incident est regroupé sous un parent | L'incident parent (ou de groupe) se publie ; les membres jamais |
| Le contrôle est dans une fenêtre de maintenance | Le travail planifié n'est pas un incident |
| La page — ou ce composant seul — a l'auto-publication désactivée | Rien n'est publié |

Le remplacement par composant est à trois états : le laisser non défini signifie
« hériter de la page », ce qui n'est pas la même chose que le désactiver. Ainsi,
vous pouvez activer une page sans inscrire silencieusement un composant que vous
avez délibérément exclu — et inversement.

:::info Les pages existantes ne sont pas inscrites
Les pages qui existaient avant que cette fonctionnalité ne sorte conservent
l'auto-publication **désactivée**. Les accroc internes de personne ne deviennent
publics parce qu'elle a mis à niveau. Les pages créées depuis sont **activées**
par défaut.
:::

### Ce que les clients voient — et ce qu'ils ne voient jamais {#what-customers-see--and-what-they-never-see}

Le texte public d'un incident est construit à partir d'exactement une valeur
dérivée de l'incident : le **nom d'affichage public** du composant affecté (avec
retombée sur le nom du contrôle, la même retombée que la liste de composants
utilise déjà).

La sortie des sondes, les chaînes d'erreur, les corps de réponse et les noms
d'hôtes internes ne sont **jamais** écrits dans un champ public. C'est une
garantie structurelle, pas une convention — la table des publications n'a
aucune colonne où tout cela pourrait atterrir, et les modèles n'interpolent que
ce seul nom.

### Résolution {#resolving}

Lorsque l'incident sous-jacent se rétablit, ce qui se passe dépend du réglage
`Quand l'incident se résout` de la page et de si un humain a touché l'incident
public :

| Réglage | Personne ne l'a édité | Quelqu'un l'a édité |
|---|---|---|
| `if_untouched` (défaut) | Résolu automatiquement, avec une mise à jour « resolved » | Une note « le composant s'est rétabli » est publiée ; **vous** le fermez |
| `always` | Résolu automatiquement | Résolu automatiquement |
| `never` | Rien n'est publié, rien n'est résolu | Rien n'est publié, rien n'est résolu |

Le défaut existe parce que dès que vous éditez un incident public, son récit est
à vous. Le résoudre automatiquement sous votre nez écraserait une décision
éditoriale délibérée par l'opinion d'une machine.

**La suppression d'un contrôle** est différente : un contrôle supprimé ne se
rétablit jamais, si bien que ses incidents publics sont résolus quel que soit le
réglage et que quelqu'un les ait édités ou non, avec une mise à jour « la
ressource supervisée a été retirée ». Un incident groupé reste malgré tout
ouvert tant qu'un autre membre qu'il couvre est en panne. Les incidents publics
des contrôles supprimés avant que cette règle n'existe sont fermés de la même
manière au démarrage de SolidPing, et par un nettoyage périodique.

Si le contrôle rechute peu de temps après s'être rétabli, c'est le **même**
incident qui est rouvert plutôt qu'un second créé — un service qui clignote se
lit comme un incident avec un historique, pas cinq.

### Les écrire à la main {#writing-them-by-hand}

Vous n'avez pas du tout besoin d'un incident de supervision sous-jacent. Depuis
**Pages de statut → (page) → Incidents**, vous pouvez publier un incident écrit
à la main avec son propre titre, son badge de sévérité (`minor` / `major` /
`critical`) et ses mises à jour. Vous pouvez aussi publier un incident existant
sur une page depuis la vue de détails de l'incident lui-même, et le retirer plus
tard.

Les mises à jour sont **additives** : pas d'édition, pas de suppression. Une mise
à jour publiée est une promesse, pas un brouillon — la corriger revient à
publier la correction.

### Impact sur les composants {#component-impact}

Un incident public dit **quels composants** il affecte et **à quel point**, un
niveau par composant :

| Niveau | Affiche | Couleur |
|---|---|---|
| `operational` | Non affecté (retire le composant de l'incident) | vert |
| `degraded_performance` | Performances dégradées | ambre |
| `partial_outage` | Panne partielle | orange |
| `major_outage` | Panne majeure | rouge |

**Tant que l'incident est ouvert, le niveau déclaré l'emporte sur le statut en
direct du contrôle** sur la liste de composants, la bannière globale (« Panne
partielle du système » quand le pire niveau est une panne partielle), le tableau
TV et les comptages du résumé. Un composant affiche « Performances dégradées »
parce que vous l'avez dit, même si son contrôle est vert ; une fois l'incident
résolu, le statut en direct revient. Deux incidents ouverts sur un même
composant : le pire niveau gagne.

**La disponibilité n'est jamais affectée.** Les barres et pourcentages de
disponibilité proviennent toujours uniquement des résultats des contrôles ; un
niveau déclaré change ce que le composant *affiche*, pas son historique. Le
badge de sévérité (`minor` / `major` / `critical`) est inchangé aussi : il
décrit l'incident, les niveaux décrivent les composants.

Chaque niveau fait partie de la chronologie : une mise à jour qui change des
niveaux montre « API : Panne majeure → Panne partielle » sous son texte, sur la
page, dans les e-mails des abonnés et dans les webhooks. Une mise à jour peut
changer des niveaux sans aucun texte. La résolution de l'incident ferme chaque
niveau dans la même étape, et la mise à jour de résolution enregistre ces
changements ; définir directement l'état à `resolved` (sans mise à jour)
publie une mise à jour `resolved` les portant lorsque des niveaux étaient encore
ouverts.

**Automatisation.** Un incident auto-publié déclare des niveaux sur les
composants couvrant le contrôle : `major_outage` pour un contrôle en panne,
`degraded_performance` pour un dégradé, et pour un composant de groupe ou
agrégé `partial_outage` tant que certains membres sont en panne,
`major_outage` dès qu'ils le sont tous. Un membre qui se rétablit abaisse le
niveau du composant, un rétablissement le ferme. L'automatisation
**ne remplace jamais un niveau qu'une personne a défini** : dès que vous
choisissez un niveau pour un composant, l'automatisation laisse ce composant
tranquille jusqu'à la résolution de l'incident. Chaque appelant compte ici
comme une personne : un niveau écrit via MCP, dont le token d'API n'a aucun
utilisateur derrière, est estampillé `api_token` (`setByKind`) et est tout aussi
à l'abri de l'automatisation qu'un niveau choisi par un utilisateur.

Dans le tableau de bord, **Pages de statut → (page) → Déclarer un incident**
ouvre un incident écrit à la main avec ses composants ; la page d'un incident
liste les composants affectés (niveau déclaré, statut en direct, qui l'a défini)
et le formulaire de mise à jour accepte les changements de niveau, avec un
aperçu de la ligne qu'il ajoutera.

Via l'API, les requêtes de création, de `PATCH` et d'ajout de mise à jour
acceptent `components`, les niveaux à changer (les autres sont laissés tels
quels) :

```json
{
  "kind": "identified",
  "bodyMarkdown": "The database failover is complete.",
  "components": [
    { "resourceUid": "<page resource uid>", "impact": "partial_outage" }
  ]
}
```

`impact: "operational"` retire un composant. Une ressource qui n'est pas sur la
page, ou un niveau inconnu, répond `VALIDATION_ERROR`. Les publications
renvoient `components` (les niveaux ouverts, avec `since` et, pour les
opérateurs, `setBy`), et chaque mise à jour renvoie `componentChanges`
(`name`, `from`, `to`). La charge utile publique porte les mêmes `components` et
`componentChanges`, et chaque composant de la page reçoit un champ `impact`
tant qu'un incident en déclare un ; le statut global de la page peut désormais
être `partial`. L'outil MCP `manage_status_page_incident` accepte le même
argument `components`.

### Écrire une mise à jour en plusieurs langues {#writing-an-update-in-several-languages}

Une page de statut est écrite dans une langue (son réglage **Langue**, anglais
par défaut) : le titre et le corps que vous tapez sont dans cette langue. Le
texte que le serveur écrit lui-même (un incident auto-publié, ses mises à jour)
est déjà traduit pour chaque visiteur. Le texte que vous écrivez à la main ne
l'est pas, si bien qu'un visiteur lisant la page en français recevrait votre
anglais.

Pour y remédier, une mise à jour de statut et un titre de publication acceptent
**Autres langues** : le titre complet et, pour une mise à jour, le corps
markdown complet, une fois par langue (`en`, `fr`, `de`, `es`, `zh`). Dans le
tableau de bord, ouvrez la mise à jour ou la publication et utilisez le bloc
**Autres langues**, avec un groupe repliable par langue ; un groupe laissé vide
signifie pas de traduction. Il n'y a pas de groupe pour la langue propre de la
page : c'est le titre et le corps ci-dessus.

Un visiteur voit, dans cet ordre :

1. la traduction pour sa langue, s'il y en a une ;
2. sinon, pour le texte que le serveur a généré, la phrase générée dans sa
   langue ;
3. sinon le texte que vous avez tapé.

Une entrée est complète ou absente : une traduction exige un titre, et une
traduction de mise à jour exige aussi un corps. Éditer le texte que vous avez
tapé ne touche pas les traductions, mettez-les donc à jour vous-même lorsque
vous changez l'original. Les e-mails, webhooks et flux ne peuvent pas choisir
une langue et gardent le texte que vous avez tapé.

Via l'API, `POST` et `PATCH` des mises à jour de statut et des publications
acceptent un objet `translations`, indexé par code de langue :

```json
{
  "title": "Payments are failing",
  "bodyMarkdown": "We are investigating.",
  "translations": {
    "fr": { "title": "Les paiements échouent", "body": "Nous enquêtons." }
  }
}
```

Les entrées d'une publication n'ont qu'un `title`. Dans un `PATCH`,
`translations` remplace toute la table, `{}` ou `null` l'efface, et omettre le
champ le conserve. Un code de langue inconnu, la langue propre de la page, un
titre vide ou un texte trop long répondent `VALIDATION_ERROR`.

### API {#api}

| Endpoint | Rôle |
|---|---|
| `GET /api/v1/orgs/{org}/status-pages/{page}/incidents` | Lister les publications |
| `POST /api/v1/orgs/{org}/status-pages/{page}/incidents` | Publier un incident écrit à la main |
| `GET`/`PATCH` `…/incidents/{uid}` | Lire / éditer titre, sévérité, état |
| `POST …/incidents/{uid}/updates` | Ajouter une mise à jour |
| `GET`/`POST` `/api/v1/orgs/{org}/incidents/{uid}/publications` | Lister / publier depuis le côté incident |
| `DELETE …/publications/{uid}` | Dépublier |
| `GET /api/v1/status-pages/{org}/{slug}/incidents` | Historique d'incidents **public** (`?active=true` pour les ouverts) |

La charge utile publique de la page gagne aussi un tableau `activeIncidents[]`,
si bien qu'une seule requête rend la bannière, les composants et les incidents
ensemble.

### Maintenance {#maintenance-1}

Une page publique annonce les fenêtres de maintenance **publiées sur elle**.
Rien n'est deviné à partir des contrôles de la fenêtre : une partie de la
maintenance est interne, si bien qu'une fenêtre n'apparaît que sur les pages
qu'un opérateur a choisies (voir
[Fenêtres de maintenance](maintenance-windows.md#publishing-on-status-pages)).

La page montre jusqu'à trois blocs sous les incidents actifs, chacun masqué
lorsqu'il est vide :

- **Maintenance en cours** : occurrences en cours maintenant, avec leur heure de
  fin. Toujours montré.
- **Maintenance à venir** : l'occurrence suivante de chaque fenêtre commençant
  dans les `maintenanceUpcomingDays` prochains jours (défaut 7).
- **Maintenance passée** : la dernière occurrence de chaque fenêtre terminée
  dans les `maintenancePastDays` derniers jours (défaut 7), la plus récente
  d'abord.

Une fenêtre récurrente apparaît au plus une fois par bloc : son occurrence
suivante dans « à venir », sa dernière dans « passé ». Chaque bloc accueille
jusqu'à 10 entrées. Les entrées montrent le titre, la plage horaire dans le
fuseau du visiteur, la description de la fenêtre en texte simple et les noms
propres de la page des ressources affectées (qui peuvent être vides lorsque la
page ne montre aucun des contrôles de la fenêtre).

Les deux horizons sont des réglages de page entre 0 et 90 jours, dans le
formulaire d'édition de la page de statut ou via l'API
(`maintenanceUpcomingDays`, `maintenancePastDays`) ; `0` masque le bloc. Le
badge par contrôle « Under maintenance » est inchangé. La charge utile porte les
blocs comme `maintenance: { ongoing, upcoming, past }` ;
`upcomingMaintenance[]` (en cours + à venir) est encore émis pendant une version
mineure et est déprécié. Le tableau TV ne continue de montrer que l'état en
direct.

### Webhooks {#webhooks}

Le cycle de vie des publications déclenche ses propres événements sur vos
connexions `webhook`, séparés des événements d'incident internes :

| Événement | Quand |
|---|---|
| `statuspage.incident.published` | Un incident est devenu visible sur une page |
| `statuspage.incident.updated` | Titre, sévérité, état ou récit modifiés |
| `statuspage.incident.resolved` | L'incident public a été fermé ou dépublié |

Leur charge utile porte les niveaux `components` ouverts de l'incident et, pour
une mise à jour, ses `componentChanges`.

`incident.created` / `incident.resolved` sont inchangés et décrivent toujours
l'incident interne. Les deux sont délibérément distincts : ils arrivent à des
moments différents (le délai de publication se trouve entre eux), et la plupart
des incidents ne produisent jamais d'incident public du tout.

### Plafond anti-tempête d'abonnés {#subscriber-storm-cap}

Chaque incident public peut déclencher au plus **4 vagues d'e-mails aux abonnés
par heure** (paramètre d'organisation `status_page.publication_notify_cap`).
Au-delà, les mises à jour continuent d'être publiées sur la page et le flux —
seul le courrier s'arrête. Un incident de groupe qui clignote ne doit pas
remplir la boîte de réception de personne.

## Thèmes {#themes}

Un thème re-marque la page de statut publique depuis le tableau de bord,
**sans aucun CSS à écrire**. C'est une fonctionnalité gratuite, comme le
[CSS personnalisé](#custom-css), et fonctionne sur l'URL par défaut
`/s/{org}/{slug}` comme sur un [domaine personnalisé](./custom-domains.md).

### L'éditer {#editing-it}

Ouvrez la page dans le tableau de bord, choisissez **Apparence** et utilisez la
carte **Thème** au-dessus de l'éditeur CSS :

- Choisissez un **préréglage** (Default, Ocean, Forest, Sunset, Graphite, High
  contrast). Le choisir copie ses couleurs dans le formulaire ; aucun nom de
  préréglage n'est stocké, si bien qu'une page enregistrée ne change jamais dans
  votre dos.
- Basculez entre les onglets **Light** et **Dark** et définissez une couleur par
  token. Chaque champ a un sélecteur de couleur et une zone de texte `#rrggbb` ;
  le bouton d'effacement retire le remplacement et la couleur intégrée
  s'applique à nouveau.
- Faites glisser le curseur du **rayon des coins** (0 à 24 px).
- **Enregistrer le thème** le publie, **Réinitialiser le thème** le retire. Les
  deux sont indépendants du bouton **Enregistrer** du CSS.

L'aperçu en direct à droite suit le brouillon pendant que vous éditez (l'onglet
Dark montre la variante sombre) sans toucher votre propre préférence clair/sombre.
Rien n'est publié tant que vous n'enregistrez pas.

### Copier, exporter et importer {#copy-export-and-import}

Depuis la v0.77. Les boutons sous les préréglages déplacent un thème vers une
autre page de statut, une autre organisation ou une autre instance SolidPing :

- **Copier le thème** place le thème de l'éditeur dans le presse-papiers en
  JSON, et **Exporter** télécharge le même JSON dans un fichier. Les deux
  incluent les modifications non enregistrées.
- **Importer** prend ce JSON, collé ou depuis un fichier. Il liste chaque champ
  invalide, puis remplit l'éditeur une fois le thème valide. **Enregistrer le
  thème** le publie ensuite.

Le JSON est l'objet `settings.theme` décrit dans [API et CLI](#api-and-cli) : un
fichier exporté fonctionne donc aussi avec `--theme-file`.

### Tokens {#tokens}

Chaque couleur est une valeur hexadécimale `#rrggbb`, définie séparément pour
`light` et `dark`.

| Token | Ce qu'il contrôle |
|-------|------------------|
| `brand` | Teinte du logo et liens sortants |
| `primary` | Boutons, liens, état de maintenance, graphique de temps de réponse |
| `background` | Arrière-plan de la page |
| `foreground` | Couleur de texte par défaut |
| `card` | Arrière-plan des cartes de section |
| `cardForeground` | Texte à l'intérieur des cartes de section |
| `border` | Filets, séparateurs et contours de cartes |
| `statusOk` | Couleur « Operational » |
| `statusWarning` | Couleur « Degraded » |
| `statusPartial` | Couleur « Partial outage » (un impact de composant déclaré) |
| `statusError` | Couleur « Down » |

`radius` est un nombre de pixels entre 0 et 24.

Le texte dessiné sur `brand` et `primary` (libellés de boutons, badges) est
choisi automatiquement, noir ou blanc, selon ce qui se lit le mieux. Le texte
teinté des badges de statut est dérivé de la couleur de statut en la mélangeant
avec la couleur de texte de la page.

### Règles de retombée clair/sombre {#light-and-dark-fallback-rules}

- Un token que vous laissez vide garde la couleur **intégrée** de ce mode.
- En mode sombre, les tokens d'**accent** (`brand`, `primary`, `statusOk`,
  `statusWarning`, `statusError`) laissés vides réutilisent la valeur
  **clair**, si bien qu'une seule couleur de marque suffit à marquer les deux
  modes.
- Les tokens neutres (`background`, `foreground`, `card`, `cardForeground`,
  `border`) ne se transmettent jamais : un arrière-plan clair sur une page
  sombre serait illisible, donc le sombre retombe sur la couleur sombre
  intégrée à la place.
- Vérifiez vous-même le contraste quand vous choisissez des couleurs : le texte
  devrait garder un rapport d'au moins 4,5:1 contre son arrière-plan (WCAG AA).
  Les préréglages le font tous.

### Cascade {#cascade}

La page est stylée dans cet ordre, chaque couche remplaçant la précédente :

1. les styles **intégrés** de SolidPing ;
2. le **thème** (`settings.theme`) ;
3. votre [CSS personnalisé](#custom-css).

Ainsi, une feuille de style personnalisée qui définit `--background` gagne
malgré tout sur le `background` du thème, et vous pouvez mélanger les deux.

### API et CLI {#api-and-cli}

Le thème est le champ `settings.theme` de la page de statut. Il est remplacé en
entier à la mise à jour ; `null` le retire :

```json
{
  "settings": {
    "theme": {
      "radius": 12,
      "light": { "brand": "#0077b6", "primary": "#0369a1", "background": "#eef6fb" },
      "dark": { "background": "#08202e", "foreground": "#e6f3fa" }
    }
  }
}
```

```bash
sp status-pages update <uid> --theme-file theme.json   # "-" reads stdin
sp status-pages update <uid> --reset-theme
```

Une couleur invalide ou un rayon hors de 0 à 24 est rejeté avec un `422` nommant
le champ en cause (par exemple `settings.theme.light.brand`).

## CSS personnalisé {#custom-css}

Chaque page de statut peut porter sa propre feuille de style, si bien que la
page correspond à votre marque plutôt qu'à celle de SolidPing. C'est une
fonctionnalité **gratuite** — aucun conditionnement par offre — et elle
fonctionne aussi bien sur l'URL par défaut `/s/{org}/{slug}` que sur un
[domaine personnalisé](./custom-domains.md).

### L'éditer {#editing-it-1}

Ouvrez la page dans le tableau de bord et choisissez **Apparence** (aussi
accessible depuis l'écran d'édition). L'éditeur est une simple zone de texte CSS
à côté d'un **aperçu en direct** : l'aperçu est la vraie page de statut dans une
iframe, restylée pendant que vous tapez, si bien que ce que vous voyez est
exactement ce que les visiteurs obtiennent. Rien n'est publié tant que vous
n'appuyez pas sur **Enregistrer** ; vider la zone et enregistrer retire à
nouveau la feuille de style.

Si la page n'a pas encore de CSS, **Insérer un modèle de départ** insère un
modèle commenté listant chaque variable prise en charge.

### Variables CSS {#css-variables}

La page publique peint tout à partir de propriétés personnalisées CSS, si bien
que remplacer une poignée d'entre elles re-thème toute la page sans toucher un
seul sélecteur :

| Variable | Ce qu'elle contrôle |
|----------|------------------|
| `--brand` | Couleur de marque : teinte du logo et liens sortants |
| `--brand-foreground` | Couleur du texte/icône dessiné sur `--brand` |
| `--background` | Arrière-plan de la page |
| `--foreground` | Couleur de texte par défaut |
| `--card` | Arrière-plan des cartes de section |
| `--card-foreground` | Texte à l'intérieur des cartes de section |
| `--border` | Filets, séparateurs et contours de cartes |
| `--muted` / `--muted-foreground` | Surfaces secondaires et texte secondaire |
| `--primary` | Boutons, liens, état de maintenance (teinte aussi l'ombre du bouton et le graphique de temps de réponse) |
| `--primary-foreground` | Texte dessiné sur un remplissage `--primary` plein (badges) |
| `--primary-gradient` | Remplissage du bouton ; définissez-le à votre couleur (un `linear-gradient(<c>, <c>)` plat convient) pour supprimer le dégradé |
| `--gradient-foreground` | Libellé du bouton, dessiné sur `--primary-gradient` |
| `--status-ok` | Vert « Operational » : points, badges, barres de disponibilité |
| `--status-warning` | Ambre « Degraded » |
| `--status-partial` | Orange « Partial outage » (impact de composant déclaré) |
| `--status-error` | Rouge « Down » |
| `--radius` | Rayon des coins utilisé sur toute la page |

Les couleurs acceptent toute syntaxe de couleur CSS (`#rrggbb`, `rgb()`,
`oklch()`, …).

Les boutons d'abonnement et de déverrouillage peignent `--primary-gradient` par
-dessus `--primary`. Si votre feuille de style définit déjà `--primary`,
définissez aussi `--primary-gradient`, ou les boutons gardent le dégradé bleu de
SolidPing :

```css
:root {
  --primary: #ff5500;
  --primary-gradient: linear-gradient(#ff5500, #ff5500);
}
```

Les règles placées dans un bloc `.dark { … }` s'appliquent lorsque la page est
en mode sombre ; les règles dans `:root { … }` s'appliquent au mode clair. Un
visiteur atterrit en mode sombre soit parce qu'il l'a explicitement choisi avec
la bascule soleil/lune dans l'en-tête de la page (son choix est mémorisé sur ce
navigateur), soit, à défaut de choix stocké, parce que son OS/navigateur le
demande. Dans les deux cas SolidPing ajoute une classe `dark` à `<html>` avant
que la page ne peigne, si bien que les remplacements `.dark { … }` s'appliquent
de façon cohérente quel que soit celui des deux qui l'a déclenché. Vous n'êtes
pas limité aux variables — tout CSS que vous écrivez est appliqué à la page en
direct.

### Crochets d'éléments {#element-hooks}

Les variables re-thèment la page ; les classes `sp-*` vous permettent de
retoucher des éléments individuels — remplacer le logo, masquer la version,
marquer le pied de page en blanc. C'est une **API stable et prise en charge** :
contrairement aux classes utilitaires que vous pouvez voir dans le balisage
généré, celles-ci ne changeront pas sous vos pieds.

| Classe | Élément |
|-------|---------|
| `sp-logo` | Enveloppe du logo d'en-tête (l'`<img>` se trouve à l'intérieur) |
| `sp-page-name` | Nom de la page de statut montré à côté du logo |
| `sp-page-title` | Titre de la page (`<h1>`) en haut du corps |
| `sp-page-description` | Description de la page sous le titre |
| `sp-status-banner` | Bandeau du statut global sous le titre |
| `sp-footer` | Conteneur du pied de page |
| `sp-powered-by` | Lien sortant « Powered by SolidPing » |
| `sp-version` | Ligne de version (`v1.2.3`) |

La page porte aussi une classe `dark` sur son ancêtre `<html>` chaque fois que
le visiteur est en mode sombre (voir [Variables CSS](#css-variables) plus haut) —
vous pouvez la cibler directement, p. ex.
`.dark .sp-logo img { content: url(data:…); }` pour une variante de logo avec un
meilleur contraste sur fonds sombres. La plupart des CSS personnalisés n'en ont
jamais besoin : un remplacement écrit contre les variables `--*` (`--brand`,
`--card`, `--status-ok`, …) s'applique déjà correctement dans les deux modes,
puisque les tokens eux-mêmes échangent de valeur à l'intérieur de `.dark`.
Recourez à `.dark <sélecteur>` seulement quand un remplacement doit différer
structurellement entre les modes — pas seulement en couleur — comme le
remplacement d'une ressource image.

#### Remplacer le logo {#replacing-the-logo}

La façon la plus simple est de téléverser le logo sous
[Image de marque](#logo-and-favicon). Pour l'échanger depuis le CSS à la place,
l'image doit en être une que la
[politique de sécurité](/configuration/security-headers#status-pages) de la page
autorise : servie depuis la propre origine de la page de statut, ou inlinée en
URI `data:`. Les hôtes externes sont bloqués. Le logo est un simple `<img>`
dans `.sp-logo`, et sa taille vient du CSS (pas d'un style en ligne), si bien
que ces deux variantes fonctionnent :

```css
/* Simplest: swap the image the <img> paints (Chrome, Edge, Safari). */
.sp-logo img {
  content: url("data:image/svg+xml;base64,PHN2Zy8+");
}
```

```css
/* Widest browser support: hide the <img>, paint the wrapper instead. */
.sp-logo img {
  display: none;
}

.sp-logo {
  background: url("data:image/svg+xml;base64,PHN2Zy8+") center / contain no-repeat;
  width: 120px;
  height: 32px;
}
```

Un logo non carré n'a aussi besoin que de sa propre boîte :

```css
.sp-logo img {
  content: url("data:image/svg+xml;base64,PHN2Zy8+");
  width: 140px;
  height: 32px;
}
```

#### Masquer la version et le crédit {#hiding-the-version-and-the-credit}

```css
.sp-version {
  display: none;
}

/* Fully white-label footer */
.sp-powered-by {
  display: none;
}
```

### Exemple {#example}

```css
/* Light mode: warm brand, near-white page */
:root {
  --brand: #ff5500;
  --brand-foreground: #ffffff;
  --background: #fdfaf7;
  --card: #ffffff;
  --border: #ece4dc;
}

/* Dark mode: deep neutral background */
.dark {
  --background: #12100e;
  --foreground: #f2ede8;
  --card: #1c1917;
  --border: #2e2a26;
}
```

### Limites {#limits}

- **Taille maximale : 64 Ko.** Une feuille de style plus grande est rejetée
  avec une `VALIDATION_ERROR`.
- **`@import` n'est pas autorisé**, nulle part dans la feuille de style et
  quelle que soit la casse. Il permettrait à la page de tirer d'autres feuilles
  de style tierces jamais examinées ; inlinez plutôt les règles dont vous avez
  besoin.
- **`url()` externe est bloqué.** La page de statut est servie avec une
  `Content-Security-Policy` qui ne laisse les images et les polices se charger
  que depuis la propre origine de la page ou des URI `data:`, si bien qu'une
  feuille de style ne peut pas envoyer les données des visiteurs à un autre
  serveur. Téléversez le logo sous Image de marque, ou inlinez les petites
  ressources en URI `data:`. Un opérateur auto-hébergé peut autoriser des hôtes
  spécifiques avec
  [`SP_HEADERS_CSP_EXTRA_SOURCES`](/configuration/security-headers#widening-the-policy).

La feuille de style est stockée verbatim et rendue comme un nœud de texte à
l'intérieur d'un élément `<style>`, si bien qu'elle ne peut pas injecter de
balisage ni de scripts dans la page.

## Abonnés {#subscribers}

Une page de statut peut notifier des personnes et des systèmes sur trois
canaux : **e-mail**, **webhook** et **Slack**.

### E-mail — en libre-service {#email--self-serve}

Les visiteurs s'abonnent eux-mêmes depuis la page :

- **Double inscription** — un lien de confirmation est envoyé par e-mail avant
  l'envoi de toute mise à jour.
- Les abonnés peuvent se désinscrire à tout moment via un lien dans chaque
  message.
- La liste des abonnés est réservée aux admins ; les adresses sont rédigées
  dans les réponses de l'API.

Pour retirer le widget d'abonnement (formulaire e-mail et lien RSS/Atom) d'une
page, désactivez **Afficher les abonnements** dans ses réglages, ou envoyez
`settings.subscriptions.hidden: true` :

```bash
curl -X PATCH -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"settings":{"subscriptions":{"hidden":true}}}' \
  http://localhost:4000/api/v1/orgs/default/status-pages/public
```

Cela ne masque que le widget : les abonnés existants continuent de recevoir des
mises à jour et les flux continuent de répondre. `"subscriptions": null` le
montre à nouveau.

Les interrupteurs **Afficher les mises à jour récentes** et **Afficher les
incidents passés** masquent deux autres blocs de la page publique. Dans l'API,
ils vivent dans le même objet `settings` :

```bash
curl -X PATCH -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"settings":{"recentUpdates":{"hidden":true},"pastIncidents":{"hidden":true}}}' \
  http://localhost:4000/api/v1/orgs/default/status-pages/public
```

`recentUpdates.hidden` masque la chronologie de la page (ainsi que son contrôle
**Afficher les mises à jour plus anciennes** ; la chronologie est aussi omise du
payload public même lorsque `updates` est inclus). Les flux RSS/Atom et les
digests d'abonnés continuent de livrer les mises à jour. `pastIncidents.hidden`
ne masque que la section repliée **Afficher les incidents passés** : l'endpoint
public des incidents, les flux et les tuiles résolues du mode TV continuent de
répondre. Les incidents actifs et la maintenance planifiée ne sont pas affectés.
`null` réinitialise l'une ou l'autre section à la valeur par défaut (affichée).

### Webhook et Slack — vous les configurez {#webhook-and-slack--you-set-these-up}

Les livraisons webhook et Slack sont enregistrées par *vous*, depuis **Page de
statut → Modifier → Abonnés**, pas par les visiteurs. C'est délibéré : une URL
d'incoming webhook est un identifiant, et il n'y a aucun moyen de vérifier
qu'un visiteur qui en colle une possède réellement le salon vers lequel elle
publie. Le formulaire d'abonnement public le dit, si bien que personne ne
cherche un contrôle qui n'y est pas.

Ajoutez-en un en choisissant le canal et en collant l'URL de livraison :

- **Slack** — une URL d'[incoming webhook](https://api.slack.com/messaging/webhooks)
  (`https://hooks.slack.com/services/…`). Les mises à jour arrivent comme un
  message Slack.
- **Webhook** — n'importe quel endpoint `https` à vous. Il reçoit un POST JSON :

  ```json
  {
    "event": "status_update.published",
    "statusPageUid": "…",
    "pageName": "Acme Status",
    "incidentUid": "…",
    "kind": "info",
    "title": "Database degraded",
    "bodyMarkdown": "We are investigating.",
    "publishedAt": "2026-08-21T09:00:00Z"
  }
  ```

  La charge utile ne porte que ce que la page publique montre déjà — jamais de
  sortie de sondes, d'identifiants de contrôles ni de noms d'hôtes internes.

**Livraisons signées.** Chaque POST webhook porte une signature HMAC-SHA256 si
bien que votre récepteur peut prouver qu'il vient de SolidPing :

| En-tête | Valeur |
|---|---|
| `X-SP-Signature` | `v1,<base64 HMAC>` |
| `X-SP-Timestamp` | Secondes Unix, partie de la chaîne signée |
| `X-SP-Key-Id` | `status-page-subscriber` |

La chaîne signée est `<timestamp>.POST.<path>.<sha256 du corps brut, hex>`.

Vous pouvez coller votre propre secret de signature en ajoutant l'abonnement —
utile si votre récepteur vérifie déjà un secret que vous contrôlez. Laissez le
champ vide et SolidPing en génère un et **vous le montre une fois, juste après
l'ajout de la livraison**. Copiez-le alors : il est stocké chiffré et n'est
jamais affiché à nouveau, si bien que le perdre signifie retirer l'abonnement
et le rajouter.

**Endpoints publics uniquement, sous une politique d'egress contraignante.**
L'URL de livraison suit la
[politique d'egress](/configuration/egress-policy) de l'instance, comme toute
autre URL de notification. Là où cette politique refuse les cibles privées (le
défaut SaaS), l'endpoint doit être public : une adresse loopback, privée, CGNAT,
link-local ou de métadonnées cloud est refusée à l'ajout de l'abonnement, y
compris un nom d'hôte qui se résout vers l'une d'elles. Chaque livraison, et
chaque redirection qu'elle suit, est revérifiée. Une instance auto-hébergée
autorise les cibles privées par défaut (`SP_EGRESS_ALLOW_PRIVATE`), si bien
qu'elle accepte des récepteurs sur son propre réseau.

**Votre URL reste secrète.** Elle est stockée chiffrée, et le tableau de bord et
l'API n'en montrent qu'une forme masquée — de quoi distinguer deux webhooks,
inutile à quiconque met la main sur une réponse.

**Les endpoints cassés cessent d'être retentés.** Après cinq livraisons
échouées consécutives, l'abonnement est désactivé, et un événement d'audit
enregistre que ça l'a été et pourquoi. Une livraison réussie remet le compteur à
zéro, si bien qu'un récepteur qui accroche pendant un déploiement n'est jamais
désactivé.

## Flux {#feeds}

Chaque page publie aussi un **flux Atom** (`/feed.xml`) des mises à jour de
statut, si bien que les utilisateurs peuvent suivre dans un lecteur de flux ou
acheminer les mises à jour vers d'autres outils.

## Endpoint de résumé {#summary-endpoint}

Pour les intégrateurs qui veulent seulement « ce service est-il fonctionnel en
ce moment ? » sans toute la charge utile de la page,
`GET /api/v1/status-pages/{org}/{slug}/summary` renvoie un regroupement JSON
léger :

```json
{
  "status": "operational",
  "counts": { "operational": 12, "degraded": 1, "down": 0, "maintenance": 0, "unknown": 0 },
  "page": { "name": "SolidPing", "slug": "main", "url": "https://status.example.com/" },
  "generatedAt": "2026-08-08T12:00:00Z"
}
```

Il est public (sans authentification), se met en cache comme la page qu'il
résume (voir [Mise en cache](#caching)), et calcule `status`/`counts` à partir
du même regroupement côté serveur que la vue complète de la page — les deux ne
peuvent donc jamais se contredire.

### Charger moins {#fetch-less}

Les deux vues publiques de la page (`GET /api/v1/status-pages/{org}/{slug}` et
l'équivalent de la page par défaut) acceptent
`?include=availability,responseTime` pour omettre une ou les deux sections
optionnelles et coûteuses. Un appelant qui ne rend ni la barre de
disponibilité ni le graphique de temps de réponse peut demander `?include=` et
s'épargner à la fois la charge utile et la requête côté serveur qui la construit.
Le [wallboard TV](#tv-mode) fait exactement cela : il interroge toutes les
15-30 s et ne dessine jamais aucun des deux graphiques, si bien qu'il demande
toujours `?include=` — le prix en est le nombre de disponibilité au niveau de la
page qui part avec (il vit aussi dans la section `availability`), que le tableau
omet simplement pour l'instant, de la même manière qu'il le fait déjà pour une
page avec la disponibilité désactivée. Le paramètre est en omission seule :
l'omettre renvoie exactement ce que chaque intégration existante reçoit déjà, et
il ne peut jamais activer une section que les propres réglages de la page ont
masquée.

Un troisième token, `updates`, contrôle la chronologie `recentUpdates`. Sans
`updates` dans un `include` explicite, la chronologie (et la requête derrière
elle) est omise. Avec lui, la fenêtre est les 7 derniers jours, ou
`updatesDays=N` (borné par la fenêtre d'historique de la page) pour plus. Les
incidents actifs sont toujours renvoyés. Omettre `include` renvoie toujours la
chronologie sur toute la fenêtre d'historique, si bien que les intégrations
existantes, le widget embarqué et le flux Atom ne voient aucun changement.

La page publique elle-même se charge par étapes avec ces tokens : `?include=`
d'abord (sections et statuts actuels), puis `?include=availability,responseTime`
(barres et graphiques) et `?include=updates` (chronologie, avec une action « show
older updates » qui demande toute la fenêtre d'historique).

## Badge {#badge}

`GET /api/v1/status-pages/{org}/{slug}/badge` renvoie un badge SVG montrant le
statut global de la page — le pendant statique et sans script du widget
embarqué JS, pour les endroits où les scripts ne peuvent pas tourner (un README
GitHub, un wiki, un pied de page d'e-mail) :

```markdown
![Status](https://your-solidping-instance/api/v1/status-pages/default/main/badge)
```

Il est public, se met en cache comme la page qu'il reflète (voir
[Mise en cache](#caching)), et applique la même porte de visibilité et le même
regroupement que l'endpoint de résumé ci-dessus, si bien que le badge ne peut
jamais contredire la page de statut. Les couleurs suivent le statut regroupé :
vert (opérationnel), jaune (dégradé), rouge (en panne), bleu (maintenance),
gris (inconnu). Personnalisez avec les paramètres de requête `label`, `style`
(`flat` ou `flat-square`), `minWidth` et `width`, à l'image des badges par
contrôle.

## Widget live embarquable {#embeddable-live-widget}

`GET /embed/v1/widget.js` sert un petit script autonome qui rend une pastille de
statut en direct sur **votre propre** site — le badge « ⊙ All systems
operational » qui renvoie à votre page de statut :

```html
<script async src="https://your-solidping-instance/embed/v1/widget.js" data-page="default/main"></script>
```

La pastille se rend là où la balise se trouve, dans un shadow root, si bien que
le CSS de votre site ne peut ni la casser ni en être affecté. Elle interroge
l'[endpoint de résumé](#summary-endpoint) toutes les 60 secondes avec une
requête sans identifiants, et si cette requête échoue — ou que la page
n'existe pas, ou est privée — elle ne rend **strictement rien**, jamais un état
d'erreur sur votre site.

La personnalisation se fait entièrement par attribut data :

| Attribut | Valeurs | Défaut |
|---|---|---|
| `data-page` | `org/slug` — requis | — |
| `data-mode` | `inline`, `floating` | `inline` |
| `data-position` | `bottom-right`, `bottom-left` (floating uniquement) | `bottom-right` |
| `data-theme` | `light`, `dark`, `auto` (suit `prefers-color-scheme`) | `auto` |
| `data-size` | `sm`, `md`, `lg` | `md` |
| `data-label-operational`<br/>`data-label-degraded`<br/>`data-label-down`<br/>`data-label-maintenance`<br/>`data-label-unknown` | tout texte | libellés anglais intégrés |
| `data-force-status` | `operational`, `degraded`, `down`, `maintenance`, `unknown` | — (interrogation normale) |

`data-force-status` saute l'interrogation entièrement et rend ce statut
statiquement, sans lien — surtout utile pour prévisualiser le widget (le
générateur d'extraits du tableau de bord l'utilise) ou pour une page de
démo/staging pas encore adossée à une vraie page de statut. Une valeur non
reconnue est ignorée et l'interrogation normale reprend.

Tout ce qui se trouve sous `/embed/v1/` est un **contrat figé** : une fois
l'extrait collé, il continuera de fonctionner, et tout changement de
comportement futur sort sous `/embed/v2/` à la place. Le script est servi avec
`Cache-Control: public, max-age=3600`.

Le tableau de bord génère l'extrait pour vous sous **Pages de statut → (votre
page) → Apparence**.

## Accéder aux pages de statut {#accessing-status-pages}

Les pages de statut sont servies directement par SolidPing à un chemin d'URL
dédié, ce qui les rend faciles à embarquer ou à lier depuis votre propre site
web. La page par défaut est joignable au chemin racine de l'organisation, et les
pages nommées à leur slug.

Pour montrer une page de statut dans une `<iframe>` sur un autre site, ajoutez
l'origine de ce site sous **Organisation → Paramètres → Intégration de page de
statut**. Sans cela, les navigateurs refusent d'encadrer la page ailleurs que
sur SolidPing lui-même. Voir
[En-têtes de sécurité](/configuration/security-headers#embedding-a-status-page).

## Cas d'usage {#use-cases}

- **Statut orienté client** : montrez à vos utilisateurs la santé de vos services
- **Tableaux de bord internes** : donnez aux équipes de la visibilité sur l'état
  de l'infrastructure
- **Communication d'incident** : reflétez automatiquement les incidents sur la
  page de statut
- **Rapport SLA** : suivez et affichez les métriques de disponibilité
