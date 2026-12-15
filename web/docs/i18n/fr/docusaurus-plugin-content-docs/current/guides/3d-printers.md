---
sidebar_position: 1
title: Superviser des imprimantes 3D
---

# Superviser des imprimantes 3D

SolidPing peut vous prévenir lorsqu'une impression échoue, en utilisant des types de contrôles
qu'il possède déjà. Une imprimante se trouve sur votre réseau local, exécutez donc ces contrôles
depuis une [localisation privée](../features/private-locations.md) : l'agent tourne chez vous,
à côté de l'imprimante, et n'envoie que les résultats vers l'extérieur.

| Imprimante | Type de contrôle | Ce qu'il lit |
|---|---|---|
| Bambu Lab (X1, P1, A1, H2) | [MQTT](../features/check-types.md#mqtt), mode subscribe | l'état que l'imprimante publie via MQTT |
| Klipper (Moonraker) | [HTTP](../features/check-types.md#httphttps) avec assertions JSONPath | `/printer/objects/query` |
| OctoPrint | [HTTP](../features/check-types.md#httphttps) avec assertions JSONPath | `/api/job` |

Chacun se trouve dans le sélecteur d'exemples de la page de création de contrôle : choisissez-le,
puis remplacez l'adresse et les variables fictives.

## Bambu Lab {#bambu-lab}

En mode LAN, une imprimante Bambu Lab exécute un broker MQTT. Elle publie son état sur
`device/<serial>/report`, et envoie son état complet lorsqu'elle reçoit une requête `pushall` sur
`device/<serial>/request`. La lecture de cet état n'est pas restreinte par le contrôle
d'autorisation de Bambu, et le mode développeur n'est pas nécessaire.

Il vous faut :

- l'adresse IP de l'imprimante,
- son **code d'accès**, sur l'écran de l'imprimante (Settings, puis Network ou WLAN),
- son **numéro de série**, sur l'écran de l'imprimante ou dans Bambu Studio.

```yaml
type: mqtt
name: Bambu Lab printer
period: 5m
config:
  host: 192.168.1.50
  port: 8883
  tls: true
  verifySsl: false          # the printer's certificate is issued to its serial number
  username: bblp
  password: ${param:bambu_access_code}
  mode: subscribe
  topic: device/01S00A000000000/report
  requestTopic: device/01S00A000000000/request
  requestPayload: '{"pushing":{"sequence_id":"0","command":"pushall"}}'
  waitForPath: $.print.gcode_state
  jsonPathAssertions:
    type: and
    children:
      - { type: assertion, path: $.print.gcode_state, operator: neq, value: FAILED }
      - { type: assertion, path: $.print.print_error, operator: eq, value: "0" }
  outputPaths:              # keep these values, not the whole 5 KB report
    - $.print.gcode_state
    - $.print.print_error
    - $.print.mc_percent
    - $.print.mc_remaining_time
    - $.print.layer_num
    - $.print.total_layer_num
    - $.print.subtask_name
    - $.print.hms
```

Le contrôle passe en `down` lorsque l'impression a échoué, ou lorsque l'imprimante signale une
erreur. Cela couvre la pause déclenchée par l'imprimante elle-même en cas de fin de filament,
d'obstruction ou de détection de spaghetti. `waitForPath` ignore les mises à jour partielles que
les imprimantes P1 et A1 envoient entre deux états complets. `outputPaths` ne conserve que les
valeurs listées dans chaque résultat. Sans lui, chaque résultat stocke le rapport entier
(environ 5 Ko sur une A1, dont la moitié concerne les détails de bobine AMS).

Gardez une période de 5 minutes ou plus : un `pushall` fait envoyer à une imprimante P1 son état
complet, ce que Bambu déconseille de faire souvent.

Pour aussi passer en `down` sur tout avis de santé (HMS) actif, ajoutez
`{ type: assertion, path: "$.print.hms[0]", operator: not_exists }`. Il n'est pas dans l'exemple
parce que la liste contient aussi des avis qui n'interrompent pas une impression.

## Klipper (Moonraker) {#klipper-moonraker}

```yaml
type: http
name: Klipper printer
config:
  url: http://192.168.1.51:7125/printer/objects/query?print_stats&webhooks
  jsonPathAssertions:
    type: and
    children:
      - { type: assertion, path: $.result.status.webhooks.state, operator: eq, value: ready }
      - { type: assertion, path: $.result.status.print_stats.state, operator: neq, value: error }
```

`webhooks.state` vaut `ready` lorsque Klipper fonctionne normalement, et `shutdown` ou `error`
après une panne. `print_stats.state` vaut `standby`, `printing`, `paused`, `complete`,
`cancelled` ou `error`.

## OctoPrint {#octoprint}

```yaml
type: http
name: OctoPrint printer
config:
  url: http://192.168.1.52/api/job
  secretHeaders:
    X-Api-Key: ${param:octoprint_api_key}
  jsonPathAssertions:
    type: and
    children:
      - { type: assertion, path: $.state, operator: not_contains, value: error, ignoreCase: true }
      - { type: assertion, path: $.state, operator: not_contains, value: offline, ignoreCase: true }
```

Créez la clé d'API dans OctoPrint sous Settings, puis Application Keys.

## Ce que ces contrôles ne couvrent pas {#what-these-checks-do-not-cover}

- **Une imprimante éteinte.** Une imprimante injoignable est `down`, comme tout autre contrôle.
  Si vous éteignez l'imprimante lorsque vous ne l'utilisez pas, placez le contrôle dans une
  [fenêtre de maintenance](../features/maintenance-windows.md) pour ces heures, ou mettez-le en pause.
- **Une impression bloquée au même pourcentage.** Cela nécessiterait la valeur de l'exécution
  précédente, que les contrôles ne conservent pas. La détection de l'imprimante elle-même, qui
  met en pause avec une erreur, couvre la plupart de ces cas.
