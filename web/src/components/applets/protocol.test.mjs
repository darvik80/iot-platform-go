import test from 'node:test';
import assert from 'node:assert/strict';
import {
  APPLET_CHUNK_SIZE,
  SAFE_CONSOLE_COMMANDS,
  crc32Hex,
  inferAppletName,
  isValidAppletName,
  parseAutostart,
  splitInstallChunks,
} from './codec.ts';
import { en } from '../../i18n/en.ts';
import { ru } from '../../i18n/ru.ts';

test('crc32Hex matches IEEE 802.3 standard vector', () => {
  const bytes = new TextEncoder().encode('123456789');
  assert.equal(crc32Hex(bytes), 'cbf43926');
  assert.equal(crc32Hex(new Uint8Array(0)), '00000000');
});

test('splitInstallChunks splits into 192-byte base64 chunks with per-chunk crc32', () => {
  const payload = new Uint8Array(400);
  for (let i = 0; i < payload.length; i++) payload[i] = i & 0xff;
  const chunks = splitInstallChunks(payload);
  assert.equal(chunks.length, 3);
  assert.equal(chunks[0].seq, 0);
  assert.equal(chunks[1].seq, 1);
  assert.equal(chunks[2].seq, 2);
  assert.equal(chunks[0].data.length, 256); // 192 raw bytes = 256 base64 chars
  assert.equal(chunks[0].crc32, crc32Hex(payload.subarray(0, APPLET_CHUNK_SIZE)));
  assert.equal(chunks[2].crc32, crc32Hex(payload.subarray(APPLET_CHUNK_SIZE * 2)));
});

test('isValidAppletName enforces [a-z0-9_-]{1,15} and rejects iot', () => {
  assert.equal(isValidAppletName('site'), true);
  assert.equal(isValidAppletName('my_app-2'), true);
  assert.equal(isValidAppletName('iot'), false);
  assert.equal(isValidAppletName(''), false);
  assert.equal(isValidAppletName('Site'), false);
  assert.equal(isValidAppletName('a'.repeat(16)), false);
});

test('inferAppletName strips extensions and version suffixes', () => {
  assert.equal(inferAppletName('site-1.0.1.app'), 'site');
  assert.equal(inferAppletName('coap_v2.json'), 'coap');
  assert.equal(inferAppletName('store.app'), 'store');
});

test('parseAutostart handles both current map and target boolean formats', () => {
  assert.equal(parseAutostart({ autostart: { site: true, coap: false } }, 'site'), true);
  assert.equal(parseAutostart({ autostart: { site: true, coap: false } }, 'coap'), false);
  assert.equal(parseAutostart({ name: 'site', autostart: true, config: {} }, 'site'), true);
  assert.equal(parseAutostart({}, 'site'), undefined);
});

test('SAFE_CONSOLE_COMMANDS excludes forbidden commands', () => {
  for (const cmd of SAFE_CONSOLE_COMMANDS) {
    assert.ok(!/^(PUT|D|END|ABORT|RM|REBOOT)\b/i.test(cmd), `forbidden command in hints: ${cmd}`);
  }
});

test('all applets.* i18n keys exist in both en and ru', () => {
  const enKeys = Object.keys(en).filter((k) => k.startsWith('applets.')).sort();
  const ruKeys = Object.keys(ru).filter((k) => k.startsWith('applets.')).sort();
  assert.deepEqual(enKeys, ruKeys);
});
