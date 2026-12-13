import net from "node:net";

/**
 * A minimal MQTT 3.1.1 publisher (QoS 0) over a plain TCP socket.
 *
 * The MQTT listening capture needs devices that publish, and the dashboard has
 * no dependency that speaks MQTT. Four packets are all a QoS 0 publisher ever
 * sends, so they are encoded here rather than pulling a client library into
 * dash0 for a recording.
 *
 * The encoders are pure, so `mqtt-publish.test.ts` covers them under
 * `bun run test:unit`.
 */

export interface MqttMessage {
  topic: string;
  payload: string;
}

export interface MqttBroker {
  host: string;
  port: number;
}

/** The variable-length "remaining length" field of an MQTT fixed header. */
export function encodeRemainingLength(length: number): Buffer {
  if (!Number.isInteger(length) || length < 0 || length > 268_435_455) {
    throw new Error(`MQTT remaining length out of range: ${length}`);
  }
  const bytes: number[] = [];
  let rest = length;
  do {
    let digit = rest % 128;
    rest = Math.floor(rest / 128);
    if (rest > 0) digit |= 0x80;
    bytes.push(digit);
  } while (rest > 0);
  return Buffer.from(bytes);
}

function utf8Field(value: string): Buffer {
  const text = Buffer.from(value, "utf8");
  const size = Buffer.alloc(2);
  size.writeUInt16BE(text.length);
  return Buffer.concat([size, text]);
}

/** CONNECT with a clean session, no credentials and a 60 s keep-alive. */
export function connectPacket(clientId: string): Buffer {
  const body = Buffer.concat([
    utf8Field("MQTT"),
    Buffer.from([0x04, 0x02, 0x00, 0x3c]),
    utf8Field(clientId),
  ]);
  return Buffer.concat([
    Buffer.from([0x10]),
    encodeRemainingLength(body.length),
    body,
  ]);
}

/** PUBLISH at QoS 0, not retained. */
export function publishPacket(message: MqttMessage): Buffer {
  const body = Buffer.concat([
    utf8Field(message.topic),
    Buffer.from(message.payload, "utf8"),
  ]);
  return Buffer.concat([
    Buffer.from([0x30]),
    encodeRemainingLength(body.length),
    body,
  ]);
}

export const DISCONNECT_PACKET = Buffer.from([0xe0, 0x00]);

/**
 * Connects, publishes every message and disconnects.
 *
 * Rejects when the broker refuses the connection or does not answer within
 * five seconds: a capture whose devices never published would film "no
 * message" for the wrong reason.
 */
export function mqttPublish(
  broker: MqttBroker,
  messages: MqttMessage[],
): Promise<void> {
  return new Promise((resolve, reject) => {
    const socket = net.createConnection(broker);
    const fail = (reason: string) => {
      socket.destroy();
      reject(
        new Error(
          `MQTT publish to ${broker.host}:${broker.port} failed: ${reason}`,
        ),
      );
    };
    socket.setTimeout(5000, () => fail("no answer within 5 s"));
    socket.once("error", (err) => fail(err.message));
    socket.once("connect", () => {
      socket.write(connectPacket(`showcase-${process.pid}-${Date.now()}`));
    });
    socket.once("data", (connack) => {
      // CONNACK: 0x20, remaining length 2, flags, return code (0 = accepted).
      if (connack.length < 4 || connack[0] !== 0x20 || connack[3] !== 0) {
        fail(`connection refused (CONNACK ${connack.toString("hex")})`);
        return;
      }
      for (const message of messages) socket.write(publishPacket(message));
      socket.end(DISCONNECT_PACKET, () => resolve());
    });
  });
}
