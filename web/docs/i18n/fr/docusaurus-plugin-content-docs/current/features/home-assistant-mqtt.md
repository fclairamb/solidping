---
sidebar_position: 11.7
title: Home Assistant et Node-RED (MQTT)
---

# Home Assistant et Node-RED via MQTT

Le canal de notification MQTT publie l'état de vos contrôles et chaque événement
d'incident vers un broker MQTT. Home Assistant, Node-RED, n8n et tout ce qui
parle MQTT peut alors y réagir : allumer une lumière en rouge quand Internet est
coupé, redémarrer un appareil, envoyer un message via vos propres automatisations.

## Configurer le canal {#set-up-the-channel}

1. Allez dans **Intégrations**, puis **Nouvelle intégration**, et choisissez
   **MQTT**.
2. Renseignez :
   - **URL du broker** : `mqtt://broker.example.com` ou `mqtts://broker.example.com`
     (TLS). Le port est 1883 par défaut pour `mqtt://` et 8883 pour `mqtts://`.
   - **Nom d'utilisateur** et **Mot de passe**, si votre broker les demande. Le
     mot de passe est stocké chiffré et n'est plus jamais affiché.
   - **Topic d'état** et **Topic d'événements** : les templates de topics, voir
     [Topics](#topics). Laissez-les vides pour les valeurs par défaut.
   - **QoS** : 0 (au plus une fois) ou 1 (au moins une fois).
   - **Retenir les états des contrôles** : activé par défaut, pour qu'un
     abonné qui se connecte plus tard (Home Assistant après un redémarrage)
     lise immédiatement l'état courant.
   - **Ignorer la vérification du certificat TLS** : uniquement pour un broker
     `mqtts://` avec un certificat auto-signé.
3. Attachez le canal à vos contrôles, comme tout autre canal de notification.

L'hôte du broker suit la [politique d'egress](../configuration/egress-policy.md) :
quand les cibles privées sont refusées (le service hébergé), le broker doit être
joignable sur une adresse publique.

## Topics {#topics}

| Réglage | Défaut | Retenu | Contenu |
|---|---|---|---|
| Topic d'état | `solidping/$org/checks/$check_slug/state` | oui (sauf si désactivé) | L'état courant d'un contrôle |
| Topic d'événements | `solidping/$org/events` | jamais | Chaque événement d'incident, avec le même JSON que le [canal webhook](../configuration/notifications.md#webhooks) |

Les deux sont des templates. Les variables, utilisables dans l'un ou l'autre :

| Variable | Remplacée par |
|---|---|
| `$org` | le slug de l'organisation |
| `$check_slug` | le slug du contrôle (son UID quand il n'a pas de slug) |
| `$check_id` | l'UID du contrôle |

Le topic d'état doit contenir `$check_slug` ou `$check_id`, pour que chaque
contrôle ait son propre topic retenu. Préférez `$check_id` pour les
automatisations : renommer un contrôle change son slug, ce qui déplace son topic
d'état et laisse l'ancien message retenu sur le broker, tandis que l'UID ne
change jamais. Avec une seule organisation, `$org` peut disparaître :
`solidping/checks/$check_id/state`. Aucun template ne doit contenir `+`, `#` ni
un niveau vide (`a//b`, un `/` en début ou en fin).

### Topic d'état {#state-topic}

L'état est publié quand un incident le modifie :

| Événement | État |
|---|---|
| Une panne s'ouvre, se rouvre ou escalade | `down` |
| Une dégradation s'ouvre | `degraded` |
| L'incident est résolu | `up` |
| L'incident s'est clos parce que le contrôle a été supprimé ou désactivé | `unknown` |

Les accusés de réception, commentaires et rappels ne changent pas l'état. Les
alertes de consommation de SLO et les incidents déclarés ne concernent pas
l'état d'un seul contrôle, donc ils vont uniquement au topic d'événements.

```json
{
  "state": "down",
  "checkUid": "0193c1a2-...",
  "checkSlug": "api-health",
  "checkName": "API health",
  "checkType": "http",
  "incidentUid": "0193c1b7-...",
  "event": "incident.created",
  "since": "2026-12-12T10:00:00Z",
  "timestamp": "2026-12-12T10:00:03Z"
}
```

`since` est le moment où le contrôle est entré dans cet état : le début de
l'incident pour `down` et `degraded`, sa résolution pour `up`.

### Topic d'événements {#events-topic}

Chaque message est le payload webhook : `type` (`incident.created`,
`incident.resolved`, `incident.escalated`, `incident.reopened`,
`incident.acknowledged`, `incident.unacknowledged`, `incident.comment`,
`incident.reminder`), `timestamp`, et `data` avec l'incident et le contrôle.

## Home Assistant {#home-assistant}

:::tip
Sans broker, utilisez l'[intégration Home Assistant](./home-assistant.md) : elle crée les entités pour vous.
:::

Avec l'[intégration MQTT](https://www.home-assistant.io/integrations/mqtt/)
configurée sur le même broker, ajoutez un binary sensor par contrôle dans
`configuration.yaml` :

```yaml
mqtt:
  binary_sensor:
    - name: "API health"
      unique_id: solidping_api_health
      state_topic: "solidping/acme/checks/api-health/state"
      value_template: "{{ value_json.state }}"
      payload_on: "down"
      payload_off: "up"
      device_class: problem
      json_attributes_topic: "solidping/acme/checks/api-health/state"
```

Le capteur est `on` (problème) tant que le contrôle est en panne. Utilisez-le
comme déclencheur d'une automatisation, ou affichez-le sur un tableau de bord.

## Node-RED et n8n {#node-red-and-n8n}

Abonnez un nœud **mqtt in** (Node-RED) ou un nœud **MQTT Trigger** (n8n) à
`solidping/<org>/events` pour les événements d'incident, ou à
`solidping/<org>/checks/+/state` (avec les templates par défaut) pour l'état de
chaque contrôle, et analysez le payload comme JSON.
