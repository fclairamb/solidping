---
sidebar_position: 2
title: Alerte quand un topic MQTT devient silencieux
description: Recevez un incident quand un capteur cesse de publier sur son topic MQTT, avec les contrôles d'écoute MQTT de SolidPing.
---

# Alerte quand un topic MQTT devient silencieux

Un capteur qui casse n'envoie pas d'erreur : il cesse de publier. Un
[contrôle d'écoute MQTT](../features/check-types.md#mqtt-listening) alerte exactement là-dessus : « aucun
message sur `coldroom/door/state` depuis 15 minutes », et peut aussi vérifier ce que disent les
messages.

Ce guide en met un en place, puis montre à quoi ressemble chaque situation dans le tableau de bord. Les
captures d'écran proviennent d'un petit site avec quatre capteurs : un thermomètre de serre qui
remonte à l'heure, un capteur de porte devenu silencieux, une chaudière qui remonte une température
trop élevée, et un capteur d'humidité derrière un broker en panne.

Il vous faut un broker MQTT que les workers de SolidPing lui-même peuvent atteindre. Un broker
qu'une seule [localisation privée](../features/private-locations.md) peut atteindre n'est pas encore pris en charge.

## 1. Rendre un contrôle MQTT utilisable par d'autres contrôles {#1-make-an-mqtt-check-usable-by-other-checks}

Un contrôle d'écoute n'a pas de réglages de broker propres. Il écoute sur la connexion d'un contrôle
[MQTT](../features/check-types.md#mqtt) ordinaire, son **contrôle de broker**, de sorte qu'une seule
connexion dessert jusqu'à 200 contrôles d'écoute et que l'adresse et les identifiants du broker ne
soient saisis qu'une fois.

Créez un contrôle MQTT pour le broker, ou modifiez celui que vous avez, et activez **Usable by other
checks**. Le contrôle continue d'effectuer son aller-retour à chaque exécution. Il garde désormais
aussi sa connexion ouverte entre les exécutions. Il peut avoir ses propres réglages de broker, comme
ici, ou les prendre d'une [intégration MQTT](../features/check-types.md#mqtt).

![Le formulaire du contrôle MQTT « Site broker », avec l'option « Usable by other checks » activée](/showcase/mqtt-listening/01-usable-by-other-checks.png)

La période de ce contrôle compte pour les contrôles d'écoute : un message est enregistré lors de la
prochaine exécution du contrôle de broker. Toutes les 30 secondes ou toutes les minutes est un bon
choix.

## 2. Créer le contrôle d'écoute {#2-create-the-listening-check}

Créez un contrôle et choisissez le type **MQTT listening**.

![La liste des types de contrôles filtrée sur « mqtt » : MQTT et MQTT listening](/showcase/mqtt-listening/02-check-type.png)

**Broker check** liste les contrôles MQTT utilisables par d'autres contrôles.

![La liste des contrôles de broker du formulaire, proposant « Site broker (mqtt.northwind.example) »](/showcase/mqtt-listening/03-broker-check.png)

Dites ensuite quoi écouter :

- **Topic** : un filtre de topic. `+` correspond à un niveau et `#` à tous les niveaux inférieurs, si
  bien que `greenhouse/+/temperature` couvre tous les thermomètres de la serre avec un seul contrôle.
- **Wait for JSON path** (facultatif) : les messages qui ne sont pas du JSON, ou qui manquent de ce
  chemin, ne comptent pas comme un message.
- **JSON assertions** (facultatif) : ce qu'un message doit dire. Ici, le contrôle échoue quand la
  température atteint 35 °C.
- **Values to keep** (facultatif) : les valeurs que chaque résultat garde, à la place du message
  entier.

![Le formulaire du contrôle d'écoute « Greenhouse temperature » : contrôle de broker, topic greenhouse/+/temperature, attente de $.celsius, assertion $.celsius inférieur à 35, valeurs à garder $.celsius](/showcase/mqtt-listening/04-listening-form.png)

**Expected interval** est le plus long silence que vous acceptez. Gardez-le à trois périodes du
contrôle de broker ou plus : le formulaire avertit quand il est plus serré, car un message qui est
seulement en retard d'enregistrement ressemblerait alors à un silence.

![La section de planification avec un intervalle attendu de 1 minute et l'avertissement que les messages sont enregistrés toutes les 30 secondes](/showcase/mqtt-listening/05-period-warning.png)

## 3. Ce que vous voyez quand les messages arrivent {#3-what-you-see-when-messages-arrive}

La liste des contrôles montre chaque contrôle d'écoute avec son topic.

![La liste des contrôles : Greenhouse temperature up, Boiler temperature, Cold room door sensor et Warehouse humidity down, Warehouse broker down, Site broker up](/showcase/mqtt-listening/06-checks-list.png)

Un contrôle dont le topic remonte à l'heure est up.

![La page du contrôle « Greenhouse temperature » : up, avec son topic sous son nom](/showcase/mqtt-listening/07-message-on-time.png)

Son dernier résultat contient le dernier message : le topic sur lequel il est arrivé, quand, combien
de messages sont arrivés depuis le résultat précédent, et les valeurs que vous avez choisi de garder.
La carte **Listening** renvoie au contrôle de broker.

![La configuration, le dernier résultat (messageTopic, messagesSinceLastSignal, receivedAt, values) et la carte Listening du contrôle](/showcase/mqtt-listening/08-listening-card.png)

L'historique comporte deux sortes de lignes. Une ligne avec une région est un **message** : elle est
écrite quand le contrôle de broker s'exécute et qu'un message est arrivé depuis son exécution
précédente. Une ligne marquée **Evaluation** est le **verdict** que SolidPing écrit une fois par
période.

![Les résultats récents du contrôle : des lignes de la région Default toutes les 30 secondes et une ligne Evaluation toutes les 2 minutes, toutes up](/showcase/mqtt-listening/09-signals-and-verdicts.png)

La page du contrôle de broker indique depuis quand il est connecté et quels contrôles écoutent par
son intermédiaire.

![La carte Shared connection de « Site broker » : connecté depuis, et utilisé par 3 contrôles d'écoute, chacun avec son topic](/showcase/mqtt-listening/10-shared-connection.png)

## 4. Ce que vous voyez quand quelque chose ne va pas {#4-what-you-see-when-something-is-wrong}

### Le topic est devenu silencieux {#the-topic-went-silent}

Le capteur de porte de la chambre froide a publié une fois puis s'est arrêté. Le contrôle est passé
down, et son incident s'est ouvert après les deux minutes pendant lesquelles tout contrôle attend
avant un incident.

![La page du contrôle « Cold room door sensor » : down, avec son incident](/showcase/mqtt-listening/11-silent-topic.png)

Le dernier résultat indique depuis combien de temps, et quand le dernier message a été entendu.

![Le dernier résultat du contrôle : lastSignalAt, listeningSince et le message « No message on coldroom/door/state for » suivi de la durée](/showcase/mqtt-listening/12-silent-topic-verdict.png)

Le contrôle revient up de lui-même quand un message arrive.

### Les messages arrivent, mais ils sont erronés {#messages-arrive-but-they-are-wrong}

La chaudière publie toutes les quelques secondes, au-dessus des 90 °C que son contrôle tolère. Le
contrôle est down bien que le topic ne soit pas silencieux : son verdict est `Last message failed
its assertions`. Les messages eux-mêmes sont les lignes de son historique.

![Le dernier résultat du contrôle « Boiler temperature » : « Last message failed its assertions », à côté de son assertion $.celsius inférieur à 90](/showcase/mqtt-listening/13-failed-assertions.png)

### Le broker est en panne {#the-broker-is-down}

SolidPing ne peut pas dire si un périphérique est silencieux quand il n'écoute pas. Un contrôle
d'écoute dont le contrôle de broker est down, en pause ou supprimé ne dit donc jamais « No
message » : il dit **Not listening**, avec la raison.

![La page du contrôle « Warehouse humidity » : down](/showcase/mqtt-listening/14-not-listening.png)

![Le dernier résultat du contrôle : « Not listening: broker check Warehouse broker is down »](/showcase/mqtt-listening/15-not-listening-verdict.png)

Chaque contrôle ouvre son propre incident, contrôle de broker compris.

![La liste des incidents : cold-room-door-sensor, warehouse-humidity, boiler-temperature et warehouse-broker sont down](/showcase/mqtt-listening/16-incidents.png)

Pour être notifié une seule fois, pour le broker, quand il tombe, faites dépendre chaque contrôle
d'écoute de son contrôle de broker via [les dépendances](../features/check-dependencies.md).

## Bon à savoir {#good-to-know}

- **L'alerte n'est pas instantanée.** Un topic est réputé silencieux après l'intervalle attendu plus
  une période du contrôle de broker, et le verdict est écrit une fois par intervalle. Avec un
  intervalle de 15 minutes et un contrôle de broker toutes les minutes, le contrôle passe down entre
  16 et 31 minutes après le dernier message. Ajoutez les deux minutes avant l'incident.
- **Un nouveau contrôle démarre en pending.** Il reste en pending jusqu'à son premier message, pour
  deux intervalles au plus, si bien qu'un contrôle créé avant l'installation de son capteur n'alerte
  pas aussitôt.
- **Les messages retained ne comptent pas** sauf si vous activez **Count retained messages** : un
  broker rejoue un message retained à chaque nouvel abonnement, aussi vieux soit-il.
- **Un contrôle de broker utilisé par d'autres ne peut pas être supprimé**, et ne peut pas cesser
  d'être utilisable par d'autres contrôles. Déplacez ou supprimez d'abord les contrôles d'écoute.

  ![La page de « Site broker » après une suppression refusée : « Failed to delete check », avec les contrôles qui l'utilisent](/showcase/mqtt-listening/17-delete-refused.png)

Chaque page fonctionne sur un téléphone.

![La page du contrôle « Greenhouse temperature » sur un téléphone](/showcase/mqtt-listening/18-mobile-check.png)
![La carte Listening sur un téléphone](/showcase/mqtt-listening/19-mobile-listening-card.png)
![Le formulaire du contrôle d'écoute sur un téléphone](/showcase/mqtt-listening/20-mobile-form.png)

Toutes les options, les champs de résultat et les métriques Prometheus se trouvent dans la
[référence des types de contrôles](../features/check-types.md#mqtt-listening).
