import test from 'node:test';
import assert from 'node:assert/strict';
import { createRequire } from 'node:module';

const require = createRequire(import.meta.url);
const { eventTopic, commandTopic, topicMatches } = require('./topics.js');

test('event topics stay inside the account rules bus', () => {
  assert.equal(eventTopic('acme', '+', '+', 'telemetry'), 'platform/v1/events/acme/+/+/telemetry');
  assert.equal(eventTopic('acme', 'env', 'sensor-1', 'attributes/reported'), 'platform/v1/events/acme/env/sensor-1/attributes/reported');
  assert.equal(eventTopic('acme', '+', '+', 'shell'), '');
  assert.equal(eventTopic('acme', '../other', '+', 'status'), '');
  assert.equal(eventTopic('', '+', '+', 'status'), '');
});

test('commands name one device and one action', () => {
  assert.equal(commandTopic('acme', 'env', 'sensor-1', 'rpc'), 'platform/v1/commands/acme/env/sensor-1/rpc');
  assert.equal(commandTopic('acme', 'env', 'sensor-1', 'desired'), 'platform/v1/commands/acme/env/sensor-1/attributes/desired');
  assert.equal(commandTopic('acme', 'env', 'sensor-1', 'ota'), 'platform/v1/commands/acme/env/sensor-1/ota');
  assert.equal(commandTopic('acme', '+', 'sensor-1', 'rpc'), '');
  assert.equal(commandTopic('acme', 'env', 'sensor-1', 'log'), '');
});

test('subscription filters match one level or the rest', () => {
  const filter = 'platform/v1/events/acme/+/+/telemetry';
  assert.equal(topicMatches(filter, 'platform/v1/events/acme/env/sensor-1/telemetry'), true);
  assert.equal(topicMatches(filter, 'platform/v1/events/acme/env/sensor-1/status'), false);
  assert.equal(topicMatches(filter, 'platform/v1/events/other/env/sensor-1/telemetry'), false);
  assert.equal(topicMatches('platform/v1/events/acme/#', 'platform/v1/events/acme/env/sensor-1/log'), true);
  assert.equal(topicMatches('platform/v1/events/acme/#/log', 'platform/v1/events/acme/log'), false);
});
