'use strict';

const KINDS = ['telemetry', 'status', 'event', 'attributes/reported', 'attributes/desired', 'rpc/result', 'ota', 'log'];
const COMMANDS = { rpc: 'rpc', desired: 'attributes/desired', ota: 'ota' };

function segment(value, fallback, wild) {
  const raw = String(value == null ? '' : value).trim() || fallback;
  const pattern = wild ? /^[A-Za-z0-9_+.-]+$/ : /^[A-Za-z0-9_.-]+$/;
  return pattern.test(raw) ? raw : '';
}

function eventTopic(slug, product, device, kind) {
  const account = segment(slug, '', false);
  const metric = String(kind || '').trim();
  const productID = segment(product, '+', true);
  const deviceID = segment(device, '+', true);
  if (!account || !productID || !deviceID || !KINDS.includes(metric)) return '';
  return `platform/v1/events/${account}/${productID}/${deviceID}/${metric}`;
}

function commandTopic(slug, product, device, action) {
  const account = segment(slug, '', false);
  const productID = segment(product, '', false);
  const deviceID = segment(device, '', false);
  const kind = COMMANDS[action];
  if (!account || !productID || !deviceID || !kind) return '';
  return `platform/v1/commands/${account}/${productID}/${deviceID}/${kind}`;
}

// MQTT filter match: + is one level, # is the rest and only at the end.
function topicMatches(filter, topic) {
  const want = String(filter || '').split('/');
  const got = String(topic || '').split('/');
  for (let i = 0; i < want.length; i++) {
    if (want[i] === '#') return i === want.length - 1;
    if (i >= got.length) return false;
    if (want[i] !== '+' && want[i] !== got[i]) return false;
  }
  return want.length === got.length;
}

module.exports = { KINDS, COMMANDS, eventTopic, commandTopic, topicMatches };
