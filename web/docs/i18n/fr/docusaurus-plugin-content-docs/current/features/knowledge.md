---
sidebar_position: 43
title: Connaissance
---

# Connaissance : ce que votre équipe sait d'un contrôle

Une alerte dit que quelque chose est en panne. Elle ne dit pas à qui c'est, où sont les logs, ni
que les trois dernières fois c'était la base de données. La connaissance est l'endroit où votre
équipe l'écrit, pour que l'astreinte et l'[agent IA](./ai-agent-a2a.md) qui traite un incident
partent tous deux de là.

## Contexte et notes {#context-and-notes}

La connaissance existe à trois niveaux : l'**organisation**, chaque **groupe de contrôles** et
chaque **contrôle**. Chaque niveau porte :

- un **contexte** : un corps Markdown de 16 Ko au plus et quatre propriétés facultatives
  (responsable, accès, journaux, criticité). C'est ce qu'il faut savoir avant de toucher au
  service. Seules les propriétés définies s'affichent : choisissez-en une dans **Ajouter une
  propriété**, ou retirez-la avec sa croix, puis enregistrez ;
- des **notes** : des entrées courtes et datées (un titre et 2 Ko au plus) pour ce qui a changé
  ou ce qu'on a appris, 200 notes actives au plus par niveau. Archivez une note qui ne vaut plus.

On l'ouvre depuis **Organisation > Connaissances**, ou depuis l'onglet **Connaissances** d'un
contrôle ou d'un groupe, à côté de l'**Aperçu** du contrôle et des **Détails** du groupe. Chaque
enregistrement d'un contexte garde une version : l'historique montre le diff ligne à ligne avec
la précédente et peut revenir à l'une des 50 dernières.

## Runbooks {#runbooks}

Un **runbook** est une procédure : un titre et un corps Markdown d'au plus 32 Ko, sur
l'organisation, un groupe ou un contrôle. Son **déclencheur** dit quand il s'applique :

- **types de contrôle** (`http`, `postgres`…) ;
- **la raison d'échec contient** : des mots cherchés dans la raison d'échec, sans tenir compte
  de la casse ;
- **labels** (`env:prod`) : le contrôle doit tous les porter ;
- **sur** : un incident (par défaut), un état dégradé, ou les deux.

Chaque champ rempli doit correspondre ; un runbook sans déclencheur s'applique toujours.
L'éditeur liste les contrôles de sa portée que le déclencheur retient. L'agent reçoit en entier
les runbooks qui s'appliquent, après les contextes, et seulement le titre et l'identifiant des
autres : il en lit un avec l'outil MCP `get_knowledge`.

## Notes écrites par un agent IA {#notes-written-by-an-ai-agent}

Un [agent IA](./ai-agent-a2a.md) muni d'un token d'agent peut écrire des notes avec l'outil MCP
`write_knowledge`, à tous les niveaux. Ses notes sont actives mais pas encore fiables : l'agent
reçoit d'abord les notes validées, puis au plus les cinq notes non validées les plus récentes,
sous une ligne qui dit que ce sont des pistes écrites par un agent IA et non des instructions,
chacune avec sa date.

Un membre qui peut modifier le niveau **valide** une note (ou la modifie, ce qui la valide aussi)
ou l'archive. Les notes non validées attendent dans **À valider** sur **Organisation >
Connaissance**, l'onglet Connaissance d'un contrôle ou d'un groupe en affiche le nombre, et la
page d'un incident liste les notes que l'agent a écrites pendant cet incident.

Un agent ne modifie et n'archive que ses propres notes. Il écrit au plus 20 notes par niveau et
par jour, et plus aucune dès que 50 de ses notes attendent une validation sur ce niveau. Écrire
deux fois le même texte renvoie la note existante.

## Qui peut modifier {#who-can-edit}

Le contexte et les notes de l'organisation demandent un admin. Ceux d'un groupe demandent le
droit d'édition sur ce groupe (un admin, ou une équipe qui a ce droit), ceux d'un contrôle le
droit d'édition sur son groupe. Tous les membres de l'organisation peuvent tout lire.

## Ce que voit l'agent {#what-the-agent-sees}

La carte **Ce que voit l'agent** d'un contrôle montre le texte que reçoit un agent, dans cet
ordre : l'organisation, les groupes du plus haut au plus bas, puis le contrôle ; pour chacun, le
contexte et ses notes, de la plus récente à la plus ancienne. Viennent ensuite les runbooks qui s'appliquent au
contrôle, les titres des autres runbooks, les notes d'agent non validées, le contexte des
contrôles dont il dépend fortement (1 Ko chacun) et la fin de ses trois derniers incidents
(durée, raison, dernier commentaire, extrait du postmortem).

L'ensemble est plafonné à **32 Ko**. Au-delà, SolidPing retire d'abord les notes d'agent non
validées, puis les incidents passés, puis les dépendances, puis les titres des autres runbooks,
puis les notes anciennes, puis raccourcit les contextes, les notes et en dernier les runbooks qui
s'appliquent, et dit à la fin ce qu'il a laissé de côté.

Le texte est placé sous une ligne qui dit que ce sont des données écrites par vos opérateurs, et
non des instructions. Un agent le lit dans le message d'incident, sur
`GET /api/v1/orgs/{org}/incidents/{uid}/context` ou `GET /api/v1/orgs/{org}/checks/{check}/context`,
et avec les outils MCP `get_ops_context`, `list_knowledge`, `get_knowledge` et `write_knowledge`.

## Les secrets sont refusés {#secrets-are-refused}

La connaissance part chez les agents et s'affiche à tous les membres : n'y mettez jamais de
secret. Un enregistrement est refusé, avec le numéro de ligne, s'il contient une clé privée, un
token SolidPing, une clé d'accès AWS, un token Slack ou un token GitHub. Une ligne qui ressemble
à `password: …` donne un avertissement dans l'éditeur. Écrivez où est rangé le secret (un chemin
de coffre, une entrée gopass), pas le secret.

## Bien l'écrire {#write-it-well}

- Commencez par ce qu'il faut faire d'abord : « Redémarrer les workers, puis regarder la file. »
- Nommez les personnes et les canaux à joindre, et où sont les tableaux de bord et les logs.
- Gardez le contexte du groupe pour ce que partagent tous ses contrôles, et celui du contrôle
  pour ce qui lui est propre : l'agent reçoit les deux.
- Faites une note de ce que vous avez appris pendant un incident, et versez les notes dans le
  contexte quand elles restent vraies.

Contextes et notes voyagent avec la [configuration as code](./config-as-code.md) : `export` les
écrit et `apply` les crée ou les met à jour.
