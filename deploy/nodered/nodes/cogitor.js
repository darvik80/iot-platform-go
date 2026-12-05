'use strict';

const { eventTopic, commandTopic, topicMatches } = require('./topics');

function loadMqtt() {
  const paths = [
    'mqtt',
    '/opt/iot-platform/automation/node_modules/mqtt',
    '/usr/src/node-red/node_modules/mqtt',
  ];
  let last;
  for (const id of paths) {
    try {
      return require(id);
    } catch (err) {
      last = err;
    }
  }
  throw last || new Error('mqtt module not found');
}

module.exports = function (RED) {
  function slug() {
    return process.env.ACCOUNT_SLUG || 'default';
  }

  function BusNode(config) {
    RED.nodes.createNode(this, config);
    const node = this;
    node.slug = slug();
    node.subs = new Map();
    node.connected = false;
    const user = process.env.IOT_MQTT_USER || '';
    const pass = process.env.IOT_MQTT_PASS || '';
    const host = process.env.MQTT_BROKER_HOST || '127.0.0.1';
    const port = process.env.MQTT_BROKER_PORT || '1883';
    node.brokerLabel = `${host}:${port}`;
    if (!user || !pass) {
      node.reason = 'no credentials';
      return;
    }
    let mqtt;
    try {
      mqtt = loadMqtt();
    } catch (err) {
      node.reason = err.message;
      return;
    }
    const client = mqtt.connect(`mqtt://${host}:${port}`, {
      username: user,
      password: pass,
      clientId: `nr${Math.random().toString(16).slice(2, 10)}`,
      reconnectPeriod: 5000,
      protocolVersion: 4,
    });
    node.client = client;
    client.on('connect', () => {
      node.connected = true;
      node.reason = '';
      const filters = [...new Set([...node.subs.values()].map(sub => sub.filter).filter(Boolean))];
      if (filters.length) client.subscribe(filters);
      node.emit('iot-bus:status');
    });
    client.on('close', () => {
      node.connected = false;
      node.emit('iot-bus:status');
    });
    client.on('error', err => {
      node.reason = err.message;
      node.emit('iot-bus:status');
    });
    client.on('message', (topic, payload) => {
      for (const sub of node.subs.values()) {
        if (topicMatches(sub.filter, topic)) sub.onMessage(topic, payload);
      }
    });
    node.on('close', done => {
      if (!client) return done();
      client.end(true, {}, done);
    });
  }

  BusNode.prototype.statusOf = function () {
    if (this.reason === 'no credentials') return { fill: 'red', shape: 'ring', text: 'set IOT_MQTT_USER' };
    if (this.connected) return { fill: 'green', shape: 'dot', text: `bus ${this.slug}` };
    return { fill: 'yellow', shape: 'ring', text: this.reason || 'connecting' };
  };
  BusNode.prototype.watch = function (id, filter, onMessage, onStatus) {
    this.subs.set(id, { filter, onMessage });
    if (filter && this.client && this.connected) this.client.subscribe(filter);
    const report = () => onStatus(this.statusOf());
    this.on('iot-bus:status', report);
    report();
    return () => this.removeListener('iot-bus:status', report);
  };
  BusNode.prototype.unwatch = function (id) {
    const sub = this.subs.get(id);
    this.subs.delete(id);
    if (sub && sub.filter && this.client) this.client.unsubscribe(sub.filter);
  };
  BusNode.prototype.publish = function (topic, payload, done) {
    if (!this.client || !this.connected) return done(new Error('bus offline'));
    this.client.publish(topic, Buffer.from(JSON.stringify(payload)), { qos: 0 }, done);
  };
  RED.nodes.registerType('iot-bus', BusNode);

  function EventNode(config) {
    RED.nodes.createNode(this, config);
    const node = this;
    const bus = RED.nodes.getNode(config.bus);
    if (!bus) {
      node.status({ fill: 'red', shape: 'ring', text: 'bus missing' });
      return;
    }
    const filter = eventTopic(bus.slug, config.product, config.device, config.kind);
    if (!filter) {
      node.status({ fill: 'red', shape: 'ring', text: 'bad topic' });
      return;
    }
    const stop = bus.watch(node.id, filter, (topic, payload) => {
      let body;
      try { body = JSON.parse(payload.toString()); } catch { body = payload.toString(); }
      node.send({ topic, payload: body });
    }, status => node.status(status));
    node.on('close', () => {
      stop();
      bus.unwatch(node.id);
    });
  }
  RED.nodes.registerType('iot-event', EventNode);

  function publishCommand(node, config, action, bodyOf) {
    const bus = RED.nodes.getNode(config.bus);
    if (!bus) {
      node.status({ fill: 'red', shape: 'ring', text: 'bus missing' });
      return;
    }
    const stop = bus.watch(node.id, '', () => {}, status => node.status(status));
    node.on('input', (msg, _send, done) => {
      const topic = commandTopic(bus.slug, msg.product || config.product, msg.device || config.device, action);
      let body;
      try { body = bodyOf(msg, config); } catch (err) { done(err); return; }
      if (!topic || body == null) {
        done(new Error('name one device in this account'));
        return;
      }
      bus.publish(topic, body, err => {
        if (err) return done(err);
        msg.topic = topic;
        node.send(msg);
        done();
      });
    });
    node.on('close', () => {
      stop();
      bus.unwatch(node.id);
    });
  }

  function RpcNode(config) {
    RED.nodes.createNode(this, config);
    publishCommand(this, config, 'rpc', (msg, cfg) => {
      const method = String(msg.method || cfg.method || '').trim();
      if (!method) throw new Error('method required');
      const params = msg.payload && typeof msg.payload === 'object' && !Array.isArray(msg.payload) ? msg.payload : {};
      const timeout = Number(msg.timeout_ms || cfg.timeout_ms || 30000);
      return { method, params, timeout_ms: Number.isFinite(timeout) ? timeout : 30000, correlation_id: String(msg.correlation_id || `nr-${Date.now()}`) };
    });
  }
  function DesiredNode(config) {
    RED.nodes.createNode(this, config);
    publishCommand(this, config, 'desired', msg => {
      if (!msg.payload || typeof msg.payload !== 'object' || Array.isArray(msg.payload)) throw new Error('payload must be an attribute object');
      return msg.payload;
    });
  }
  function OtaNode(config) {
    RED.nodes.createNode(this, config);
    publishCommand(this, config, 'ota', msg => {
      const firmware = msg.payload && typeof msg.payload === 'object' ? Number(msg.payload.firmware_id) : Number(msg.payload);
      if (!Number.isInteger(firmware) || firmware <= 0) throw new Error('firmware_id required');
      return { firmware_id: firmware };
    });
  }
  RED.nodes.registerType('iot-rpc', RpcNode);
  RED.nodes.registerType('iot-desired', DesiredNode);
  RED.nodes.registerType('iot-ota', OtaNode);
};
