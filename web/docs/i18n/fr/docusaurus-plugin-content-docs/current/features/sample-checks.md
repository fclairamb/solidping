---
sidebar_position: 41
title: Contrôles d'exemple
---

# Contrôles d'exemple

Depuis la v0.70.0.

Une installation neuve n'est pas vide : à son premier démarrage, SolidPing crée
quelques contrôles d'exemple dans l'organisation par défaut, pour que le tableau
de bord, les graphiques et les pages d'incidents aient quelque chose à montrer
avant que vous ajoutiez vos propres contrôles.

## Ce que crée une installation neuve {#what-a-fresh-install-creates}

Entre 10 et 15 contrôles, tous sur des sites publics :

- `google.com`, `github.com` et `solidping.io` : un ping, le site web et le port
  443 ;
- l'enregistrement DNS de `cloudflare.com` (jamais un résolveur DNS public).

Un exemple que ce serveur ne peut pas exécuter du tout (le ping, quand le
serveur ne peut pas ouvrir de socket ICMP) n'est pas créé, et le journal indique
comment corriger le problème.

Pour démarrer avec une organisation vide, définissez `SP_SAMPLE_CHECKS=false`
avant le premier démarrage (voir la [configuration](../configuration/index.md)).
Elle n'est lue qu'au premier démarrage : la modifier ensuite ne supprime ni
n'ajoute de contrôles.

## Le badge Exemple {#the-sample-label}

Chaque exemple porte un badge **Exemple** dans la liste des contrôles, dans
l'aperçu en vue partagée et sur sa propre page, quelle que soit la largeur de
l'écran (sur un téléphone, il se place sur la ligne sous le nom). Son infobulle
explique pourquoi il est là.

Au-dessus de la liste des contrôles, un avis indique combien de contrôles sont
des exemples, avec un lien **Afficher les exemples** qui restreint la liste à
ceux-ci (`/checks?sample=true`). Le tableau de bord affiche le même nombre sur
une ligne sous ses compteurs, avec un lien vers cette liste.

![La liste des contrôles d'une installation neuve : l'avis au-dessus indique que 3 des contrôles sont des exemples et que 1 n'a pas pu s'exécuter depuis ce serveur, avec les boutons Supprimer les exemples et Les garder ; chaque ligne d'exemple porte le badge Exemple, et celle mise en pause affiche N'a pas pu s'exécuter ici](/img/sample-checks/checks-list.webp)

## Un exemple qui n'a jamais fonctionné ici {#a-sample-that-never-worked-here}

Un serveur derrière un pare-feu, ou sans accès sortant vers l'un des hôtes, ne
peut pas exécuter tous les exemples. Un exemple qui échoue n'est pas une panne du
site qu'il surveille : il bénéficie donc d'un délai de grâce au lieu d'un
incident :

1. Jusqu'à son premier succès, un exemple en échec n'ouvre aucun incident. Sa
   page indique qu'il n'a pas encore réussi depuis ce serveur.
2. S'il échoue encore **10 minutes** après son premier échec, le serveur le met
   en pause (le désactive), conserve l'erreur et enregistre un événement
   `check.sample_unavailable` (« Exemple mis en pause : n'a pas pu s'exécuter
   ici »).
3. Un seul succès en fait un exemple ordinaire : à partir de là, il ouvre des
   incidents comme n'importe quel autre contrôle.

Un exemple mis en pause affiche **N'a pas pu s'exécuter ici** dans la liste des
contrôles, dans des tons neutres (jamais en rouge), et sa page montre la dernière
erreur. Pour un exemple de ping, la page renvoie vers
[pourquoi ICMP peut ne pas fonctionner ici](./check-types.md#icmp).

### Réessayer {#try-again}

Corrigez la cause (ouvrez le pare-feu, accordez la capacité ICMP), puis cliquez
sur **Réessayer**, sur la page du contrôle ou dans le menu de la ligne de la
liste des contrôles. L'exemple est réactivé avec un nouveau délai de grâce de
10 minutes.

## Supprimer les exemples, ou les garder {#remove-the-samples-or-keep-them}

L'avis au-dessus de la liste des contrôles comporte deux boutons, affichés aux
membres autorisés à supprimer des contrôles (pas aux lecteurs) :

- **Supprimer les exemples** ouvre la suppression groupée avec tous les
  exemples. Elle liste ce qui sera supprimé et ce qui est ignoré, et demande un
  seul clic de confirmation, sans saisir le nombre. Un exemple se recrée
  facilement : le sélecteur **Charger un exemple…** du formulaire de contrôle
  propose des exemples pour chaque type de contrôle.
- **Les garder** transforme d'un coup chaque exemple en contrôle ordinaire : les
  badges et l'avis disparaissent, et rien d'autre ne change. Un exemple mis en
  pause reste désactivé ; activez-le vous-même quand il peut s'exécuter.

Modifier un exemple et changer sa cible en fait aussi le vôtre : il cesse d'être
un exemple. Le renommer, ou le désactiver, ne le fait pas.

## API {#api}

- Les contrôles portent `"sample": true` et un `sampleState` (`pending`, `ok` ou
  `unavailable`) ; les contrôles ordinaires ne portent ni l'un ni l'autre.
- `GET /api/v1/orgs/{org}/checks?sample=true` liste les exemples,
  `?sample=false` tout le reste.
- `GET /api/v1/orgs/{org}/checks/stats` les compte dans `samples`.
- `PATCH /api/v1/orgs/{org}/checks/{uid}` avec `"sample": false`, ou le
  `PATCH /api/v1/orgs/{org}/checks` groupé avec `"changes": {"sample": false}`,
  les garde comme contrôles ordinaires. `"sample": true` est refusé.
