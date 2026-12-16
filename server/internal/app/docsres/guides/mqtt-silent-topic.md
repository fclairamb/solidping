# Alert when an MQTT topic goes silent

> Get an incident when a sensor stops publishing on its MQTT topic, with SolidPing's MQTT listening checks.

A sensor that breaks does not send an error: it stops publishing. An
[MQTT listening check](https://solidping.io/docs/features/check-types.md#mqtt-listening) alerts on exactly that, "no
message on `coldroom/door/state` for 15 minutes", and can also check what the messages say.

This guide sets one up, then shows what each situation looks like in the dashboard. The
screenshots come from a small site with four sensors: a greenhouse thermometer that reports on
time, a door sensor that went silent, a boiler that reports too high a temperature, and a
humidity sensor behind a broker that is down.

You need an MQTT broker that SolidPing's own workers can reach. A broker that only a
[private location](https://solidping.io/docs/features/private-locations.md) can reach is not supported yet.

## 1. Make an MQTT check usable by other checks

A listening check has no broker settings of its own. It listens on the connection of an ordinary
[MQTT check](https://solidping.io/docs/features/check-types.md#mqtt), its **broker check**, so one connection serves up
to 200 listening checks and the broker's address and credentials are entered once.

Create an MQTT check for the broker, or edit the one you have, and turn on **Usable by other
checks**. The check keeps doing its round trip at every run. It now also keeps its connection
open between runs. It can have its own broker settings, as here, or take them from an
[MQTT integration](https://solidping.io/docs/features/check-types.md#mqtt).

![The form of the MQTT check "Site broker", with the option "Usable by other checks" turned on](/showcase/mqtt-listening/01-usable-by-other-checks.png)

The period of this check matters to the listening checks: a message is recorded when the broker
check next runs. Every 30 seconds or every minute is a good choice.

## 2. Create the listening check

Create a check and pick the **MQTT listening** type.

![The check type list filtered on "mqtt": MQTT and MQTT listening](/showcase/mqtt-listening/02-check-type.png)

**Broker check** lists the MQTT checks that are usable by other checks.

![The broker check list of the form, offering "Site broker (mqtt.northwind.example)"](/showcase/mqtt-listening/03-broker-check.png)

Then say what to listen to:

- **Topic**: a topic filter. `+` matches one level and `#` every level below, so
  `greenhouse/+/temperature` covers every thermometer of the greenhouse with one check.
- **Wait for JSON path** (optional): messages that are not JSON, or that lack this path, do not
  count as a message.
- **JSON assertions** (optional): what a message must say. Here the check fails when the
  temperature reaches 35 °C.
- **Values to keep** (optional): the values each result keeps, in place of the whole message.

![The form of the listening check "Greenhouse temperature": broker check, topic greenhouse/+/temperature, wait for $.celsius, assertion $.celsius less than 35, values to keep $.celsius](/showcase/mqtt-listening/04-listening-form.png)

**Expected interval** is the longest silence you accept. Keep it at three periods of the broker
check or more: the form warns when it is tighter, because a message that is only late to be
recorded would then look like a silence.

![The scheduling section with an expected interval of 1 minute and the warning that messages are recorded every 30 seconds](/showcase/mqtt-listening/05-period-warning.png)

## 3. What you see when messages arrive

The checks list shows each listening check with its topic.

![The checks list: Greenhouse temperature up, Boiler temperature, Cold room door sensor and Warehouse humidity down, Warehouse broker down, Site broker up](/showcase/mqtt-listening/06-checks-list.png)

A check whose topic reports on time is up.

![The page of the check "Greenhouse temperature": up, with its topic under its name](/showcase/mqtt-listening/07-message-on-time.png)

Its last result holds the latest message: the topic it arrived on, when, how many messages
arrived since the previous result, and the values you chose to keep. The **Listening** card links
to the broker check.

![The configuration, the last result (messageTopic, messagesSinceLastSignal, receivedAt, values) and the Listening card of the check](/showcase/mqtt-listening/08-listening-card.png)

The history has two kinds of rows. A row with a region is a **message**: it is written when the
broker check runs and a message arrived since its previous run. A row marked **Evaluation** is
the **verdict** SolidPing writes once per period.

![The recent results of the check: rows from the Default region every 30 seconds and an Evaluation row every 2 minutes, all up](/showcase/mqtt-listening/09-signals-and-verdicts.png)

The page of the broker check says since when it is connected and which checks listen through
it.

![The Shared connection card of "Site broker": connected since, and used by 3 listening checks, each with its topic](/showcase/mqtt-listening/10-shared-connection.png)

## 4. What you see when something is wrong

### The topic went silent

The door sensor of the cold room published once and stopped. The check went down, and its
incident opened after the two minutes every check waits before an incident.

![The page of the check "Cold room door sensor": down, with its incident](/showcase/mqtt-listening/11-silent-topic.png)

The last result says for how long, and when the last message was heard.

![The last result of the check: lastSignalAt, listeningSince and the message "No message on coldroom/door/state for" followed by the duration](/showcase/mqtt-listening/12-silent-topic-verdict.png)

The check comes back up by itself when a message arrives.

### Messages arrive, but they are wrong

The boiler publishes every few seconds, above the 90 °C its check allows. The check is down
although the topic is not silent: its verdict is `Last message failed its assertions`. The
messages themselves are the rows of its history.

![The last result of the check "Boiler temperature": "Last message failed its assertions", next to its assertion $.celsius less than 90](/showcase/mqtt-listening/13-failed-assertions.png)

### The broker is down

SolidPing cannot tell whether a device is silent when it is not listening. A listening check
whose broker check is down, paused or deleted therefore never says "No message": it says
**Not listening**, with the reason.

![The page of the check "Warehouse humidity": down](/showcase/mqtt-listening/14-not-listening.png)

![The last result of the check: "Not listening: broker check Warehouse broker is down"](/showcase/mqtt-listening/15-not-listening-verdict.png)

Each check opens its own incident, the broker check included.

![The incidents list: cold-room-door-sensor, warehouse-humidity, boiler-temperature and warehouse-broker are down](/showcase/mqtt-listening/16-incidents.png)

To be paged once, for the broker, when it goes down, make each listening check
[depend on](https://solidping.io/docs/features/check-dependencies.md) its broker check.

## Good to know

- **The alert is not instant.** A topic counts as silent after the expected interval plus one
  period of the broker check, and the verdict is written once per interval. With an interval of
  15 minutes and a broker check every minute, the check goes down between 16 and 31 minutes after
  the last message. Add the two minutes before the incident.
- **A new check starts pending.** It stays pending until its first message, for two intervals at
  most, so a check created before its sensor is installed does not alert at once.
- **Retained messages do not count** unless you turn on **Count retained messages**: a broker
  replays a retained message to every new subscription, however old it is.
- **A broker check that others use cannot be deleted**, and cannot stop being usable by other
  checks. Move or delete the listening checks first.

  ![The page of "Site broker" after a refused delete: "Failed to delete check", with the checks that use it](/showcase/mqtt-listening/17-delete-refused.png)

Every page works on a phone.

![The page of the check "Greenhouse temperature" on a phone](/showcase/mqtt-listening/18-mobile-check.png)
![The Listening card on a phone](/showcase/mqtt-listening/19-mobile-listening-card.png)
![The form of the listening check on a phone](/showcase/mqtt-listening/20-mobile-form.png)

All the options, the result fields and the Prometheus metrics are in the
[check types reference](https://solidping.io/docs/features/check-types.md#mqtt-listening).
