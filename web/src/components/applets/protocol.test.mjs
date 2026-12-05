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
  detectAppletProtocol,
  normalizeReportedApps,
  transportState,
  configSetRequest,
  configFits,
  EMBED_CONFIG_MAX_BYTES,
  STM32_CONFIG_MAX_BYTES,
  stm32ConfigSupported,
  SOURCE_CHUNK_BYTES,
  base64ToBytes,
  sha256Hex,
  scriptCapability,
  scriptEditAllowed,
  splitSourceChunks,
  applySourceChunk,
  emptySource,
  uploadScript,
  scriptCommitManifest,
  isScriptAppletName,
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

test('detectAppletProtocol: embed when transport block is present, stm32 otherwise', () => {
  assert.equal(detectAppletProtocol({ transport: { active: 'coap', available: ['coap', 'mqtt'] } }), 'embed');
  assert.equal(detectAppletProtocol({ apps: { http: 'running' } }), 'stm32');
  assert.equal(detectAppletProtocol(undefined), 'stm32');
});

test('normalizeReportedApps reads both string and object shapes', () => {
  const embed = normalizeReportedApps({
    coap: { kind: 'builtin', state: 'running', ram: 10468, version: '1.0.0' },
    thermo: { kind: 'script', state: 'stopped', ram: 0, version: '0.3.1' },
  });
  assert.deepEqual(embed[0], { name: 'coap', state: 'running', kind: 'builtin', version: '1.0.0', ram: 10468 });
  assert.equal(embed[1].kind, 'script');
  const stm32 = normalizeReportedApps({ http: 'running', site: 'stopped' });
  assert.deepEqual(stm32.map((r) => [r.name, r.state]), [['http', 'running'], ['site', 'stopped']]);
  assert.deepEqual(normalizeReportedApps(null), []);
  assert.deepEqual(normalizeReportedApps(['x']), []);
});

test('transportState exposes active transport and filters available list', () => {
  assert.deepEqual(transportState({ transport: { active: 'mqtt', available: ['coap', 'mqtt', 7] } }), { active: 'mqtt', available: ['coap', 'mqtt'] });
  assert.deepEqual(transportState({}), { available: [] });
});

test('configSetRequest uses applet/config-set for embed and applet-config for stm32', () => {
  assert.deepEqual(configSetRequest('embed', 'thermo', { periodS: 120 }), {
    method: 'applet',
    params: { action: 'config-set', name: 'thermo', config: { periodS: 120 } },
  });
  assert.deepEqual(configSetRequest('stm32', 'iot', { logLevel: 'warn' }, true), {
    method: 'applet-config',
    params: { name: 'iot', action: 'set', config: { logLevel: 'warn' }, autostart: true },
  });
});

test('configFits enforces the 2 KB embed config limit', () => {
  assert.equal(EMBED_CONFIG_MAX_BYTES, 2048);
  assert.equal(configFits({ a: 1 }), true);
  assert.equal(configFits({ big: 'x'.repeat(2100) }), false);
});

test('configFits honours an explicit STM32 limit of 127 bytes', () => {
  assert.equal(STM32_CONFIG_MAX_BYTES, 127);
  assert.equal(configFits({ a: 1 }, STM32_CONFIG_MAX_BYTES), true);
  assert.equal(configFits({ big: 'x'.repeat(130) }, STM32_CONFIG_MAX_BYTES), false);
});

test('script capability follows features, langs and editable', () => {
  const full = scriptCapability({
    features: ['applets', 'script', 'lang:lua', 'lang:wasm'],
    script: { langs: ['lua'], editable: true },
  });
  assert.equal(full.enabled, true);
  assert.equal(full.editable, true);
  assert.deepEqual(full.langs, ['lua']);
  const hidden = scriptCapability({ features: ['applets', 'lang:lua'] });
  assert.equal(hidden.enabled, false);
  assert.equal(scriptEditAllowed(hidden, { name: 'thermo', kind: 'script' }), false);
  assert.equal(scriptEditAllowed(full, { name: 'thermo', kind: 'script' }), true);
  assert.equal(scriptEditAllowed(full, { name: 'lua', kind: 'builtin' }), false);
  assert.equal(scriptEditAllowed(full, { name: 'metrics', kind: 'script' }), false);
  assert.equal(isScriptAppletName('thermo'), true);
  assert.equal(isScriptAppletName('wasm'), false);
});

test('source chunks are 384 decoded bytes in order and reassemble', () => {
  const payload = new Uint8Array(400);
  for (let i = 0; i < payload.length; i++) payload[i] = i & 0xff;
  const chunks = splitSourceChunks(payload);
  assert.equal(chunks.length, 2);
  assert.equal(chunks[0].offset, 0);
  assert.equal(chunks[1].offset, SOURCE_CHUNK_BYTES);
  assert.equal(base64ToBytes(chunks[0].data).length, SOURCE_CHUNK_BYTES);
  let state = emptySource();
  state = applySourceChunk(state, {
    lang: 'lua',
    size: payload.length,
    sha256: 'abc',
    offset: 0,
    length: SOURCE_CHUNK_BYTES,
    content: chunks[0].data,
    manifest: { name: 'thermo', version: '0.3.1' },
  });
  state = applySourceChunk(state, {
    offset: SOURCE_CHUNK_BYTES,
    length: payload.length - SOURCE_CHUNK_BYTES,
    content: chunks[1].data,
    manifest: { name: 'ignored' },
  });
  assert.deepEqual(state.bytes, payload);
  assert.equal(state.lang, 'lua');
  assert.equal(state.manifest.version, '0.3.1');
  assert.throws(() => applySourceChunk(emptySource(), { offset: 10, length: 0, content: '' }), /offset/);
});

test('sha256Hex matches the empty and abc vectors', async () => {
  assert.equal(await sha256Hex(new Uint8Array()), 'e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855');
  assert.equal(await sha256Hex(new TextEncoder().encode('abc')), 'ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad');
});

test('uploadScript stops, sends ordered chunks, commits, then starts', async () => {
  const calls = [];
  const payload = new Uint8Array(400);
  payload[0] = 7;
  await uploadScript(async (params) => {
    calls.push(params.action);
    if (params.action === 'source-chunk') {
      return { data: { received: params.offset + base64ToBytes(params.data).length } };
    }
    return { data: { stage: 'upload' } };
  }, {
    name: 'thermo',
    lang: 'lua',
    bytes: payload,
    manifest: scriptCommitManifest({ description: 'keep' }, { name: 'thermo', title: 'Thermo', version: '0.3.2', lang: 'lua' }),
    stopFirst: true,
    startAfter: true,
  });
  assert.deepEqual(calls, ['stop', 'source-begin', 'source-chunk', 'source-chunk', 'source-commit', 'start']);
});

test('uploadScript aborts the session when commit fails and does not retry', async () => {
  const calls = [];
  await assert.rejects(() => uploadScript(async (params) => {
    calls.push(params.action);
    if (params.action === 'source-commit') throw new Error('sha256 mismatch');
    if (params.action === 'source-chunk') return { data: { received: params.offset + base64ToBytes(params.data).length } };
    return { data: {} };
  }, {
    name: 'thermo',
    lang: 'lua',
    bytes: new Uint8Array([1, 2, 3]),
    manifest: { name: 'thermo', kind: 'script', lang: 'lua', abi: 1 },
    stopFirst: false,
    startAfter: false,
  }), /sha256 mismatch/);
  assert.deepEqual(calls, ['source-begin', 'source-chunk', 'source-commit', 'source-abort']);
});

test('stm32ConfigSupported requires a config object in the applet-config reply', () => {
  assert.equal(stm32ConfigSupported({ name: 'iot', autostart: true, config: {} }), true);
  assert.equal(stm32ConfigSupported({ autostart: { iot: true } }), false);
  assert.equal(stm32ConfigSupported(undefined), false);
  assert.equal(stm32ConfigSupported(null), false);
  assert.equal(stm32ConfigSupported(['config']), false);
});