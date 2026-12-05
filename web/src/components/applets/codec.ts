// Pure protocol helpers for dynamic applets (spec: iot-platform-applets-spec.md).
// No DOM/API imports so these can be unit-tested directly under Node.

export const APPLET_CHUNK_SIZE = 192;
export const APPLET_MAX_FILE_SIZE = 65536;

// embed script editor (iot-platform-script-editor-spec.md): decoded chunk cap.
export const SOURCE_CHUNK_BYTES = 384;

// Names the firmware reserves for builtins and language engines. A script
// cannot be created or edited under one of these.
const RESERVED_APPLET_NAMES = new Set(['mqtt', 'coap', 'metrics', 'ota', 'led', 'lua', 'wasm', 'iot']);

export const SAFE_CONSOLE_COMMANDS = [
  'PING',
  'APPS',
  'LS flash',
  'LS flash apps',
  'LS sd',
  'BOOT',
] as const;

// Standard IEEE 802.3 CRC-32 table (polynomial 0xEDB88320).
const CRC32_TABLE = (() => {
  const table = new Uint32Array(256);
  for (let i = 0; i < 256; i++) {
    let c = i;
    for (let k = 0; k < 8; k++) {
      c = (c & 1) !== 0 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
    }
    table[i] = c >>> 0;
  }
  return table;
})();

export function crc32(bytes: Uint8Array): number {
  let c = 0xffffffff;
  for (let i = 0; i < bytes.length; i++) {
    c = CRC32_TABLE[(c ^ bytes[i]) & 0xff] ^ (c >>> 8);
  }
  return (c ^ 0xffffffff) >>> 0;
}

export function crc32Hex(bytes: Uint8Array): string {
  return crc32(bytes).toString(16).padStart(8, '0');
}

export function bytesToBase64(bytes: Uint8Array): string {
  let bin = '';
  for (let i = 0; i < bytes.length; i++) {
    bin += String.fromCharCode(bytes[i]);
  }
  return btoa(bin);
}

export function base64ToBytes(data: string): Uint8Array {
  const bin = atob(data);
  const out = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
  return out;
}

export async function sha256Hex(bytes: Uint8Array): Promise<string> {
  const digest = await crypto.subtle.digest('SHA-256', bytes);
  return [...new Uint8Array(digest)].map((b) => b.toString(16).padStart(2, '0')).join('');
}

export function isValidAppletName(name: string): boolean {
  return /^[a-z0-9_-]{1,15}$/.test(name) && name !== 'iot';
}

export function isReservedAppletName(name: string): boolean {
  return RESERVED_APPLET_NAMES.has(name);
}

export function isScriptAppletName(name: string): boolean {
  return isValidAppletName(name) && !isReservedAppletName(name);
}

export function inferAppletName(filename: string): string {
  const base = filename.replace(/\.[^.]+$/, '');
  const stripped = base.replace(/[-_]v?\d+(\.\d+)*$/i, '');
  return (stripped || base)
    .toLowerCase()
    .replace(/[^a-z0-9_-]/g, '')
    .slice(0, 15);
}

export type InstallChunk = {
  seq: number;
  crc32: string;
  data: string;
};

export function splitInstallChunks(bytes: Uint8Array): InstallChunk[] {
  const chunks: InstallChunk[] = [];
  for (let offset = 0, seq = 0; offset < bytes.length; offset += APPLET_CHUNK_SIZE, seq++) {
    const slice = bytes.subarray(offset, Math.min(offset + APPLET_CHUNK_SIZE, bytes.length));
    chunks.push({
      seq,
      crc32: crc32Hex(slice),
      data: bytesToBase64(slice),
    });
  }
  return chunks;
}

// Two firmware families report applets differently. STM32 (hello-stm32f4) sends
// apps as name -> state string and has no transport block. embed-framework
// (ESP32) sends apps as name -> { kind, state, ram, version } and reports
// transport { active, available } (embed spec §3, §4.6).
export type AppletProtocol = 'stm32' | 'embed';

export function detectAppletProtocol(reported: Record<string, unknown> | undefined): AppletProtocol {
  const transport = reported?.transport;
  return transport !== null && typeof transport === 'object' ? 'embed' : 'stm32';
}

export type ReportedAppRow = {
  name: string;
  state: string;
  kind?: string;
  version?: string;
  ram?: number;
};

export function normalizeReportedApps(raw: unknown): ReportedAppRow[] {
  if (raw === null || typeof raw !== 'object' || Array.isArray(raw)) return [];
  return Object.entries(raw as Record<string, unknown>).map(([name, value]) => {
    if (value !== null && typeof value === 'object') {
      const o = value as Record<string, unknown>;
      return {
        name,
        state: typeof o.state === 'string' ? o.state : 'unknown',
        kind: typeof o.kind === 'string' ? o.kind : undefined,
        version: typeof o.version === 'string' ? o.version : undefined,
        ram: typeof o.ram === 'number' ? o.ram : undefined,
      };
    }
    return { name, state: String(value) };
  });
}

export type TransportState = {
  active?: string;
  available: string[];
};

export function transportState(reported: Record<string, unknown> | undefined): TransportState {
  const t = reported?.transport;
  if (t === null || typeof t !== 'object') return { available: [] };
  const o = t as Record<string, unknown>;
  const available = Array.isArray(o.available)
    ? o.available.filter((x): x is string => typeof x === 'string')
    : [];
  return { active: typeof o.active === 'string' ? o.active : undefined, available };
}

// Config write request. embed: method "applet" with action "config-set" (spec §5.9).
// STM32: method "applet-config" with action "set" and an optional autostart flag.
export function configSetRequest(
  protocol: AppletProtocol,
  name: string,
  config: Record<string, unknown>,
  autostart?: boolean,
): { method: string; params: Record<string, unknown> } {
  if (protocol === 'embed') {
    return { method: 'applet', params: { action: 'config-set', name, config } };
  }
  const params: Record<string, unknown> = { name, action: 'set', config };
  if (autostart !== undefined) params.autostart = autostart;
  return { method: 'applet-config', params };
}

// embed config limit (spec §5.9): 2 KB for the serialized config object.
export const EMBED_CONFIG_MAX_BYTES = 2048;

// STM32 applet-config limit (hello-stm32f4 spec): the serialized config must fit
// the 127-byte per-applet slot in flash.
export const STM32_CONFIG_MAX_BYTES = 127;

export function configFits(config: Record<string, unknown>, max: number = EMBED_CONFIG_MAX_BYTES): boolean {
  return new TextEncoder().encode(JSON.stringify(config)).length <= max;
}

// STM32 applet-config is usable only when the firmware echoes a `config` object on get.
// Older firmware answers get with autostart only, and its set reply is a stub that
// reports success without persisting anything, so the UI must not offer saving there.
export function stm32ConfigSupported(data: unknown): boolean {
  return data !== null && typeof data === 'object' && !Array.isArray(data) && 'config' in data;
}

// Parse autostart from either current firmware ({ autostart: { [name]: bool } })
// or target firmware ({ name, autostart: bool, config }).
export type ScriptLang = 'lua' | 'wasm';

export type ScriptCaps = {
  enabled: boolean;
  editable: boolean;
  langs: ScriptLang[];
};

function asFeatureList(reported: Record<string, unknown> | undefined): string[] {
  const raw = reported?.features;
  if (!Array.isArray(raw)) return [];
  return raw.filter((x): x is string => typeof x === 'string');
}

function asScriptLang(value: unknown): ScriptLang | null {
  return value === 'lua' || value === 'wasm' ? value : null;
}

// "script" in features shows the editor. Languages come from reported.script.langs
// when that array is present, otherwise from lang:* features. editable gates uploads.
export function scriptCapability(reported: Record<string, unknown> | undefined): ScriptCaps {
  const features = asFeatureList(reported);
  const enabled = features.includes('script');
  const block = reported?.script;
  const fromBlock: ScriptLang[] = [];
  let hasLangBlock = false;
  if (block !== null && typeof block === 'object' && !Array.isArray(block)) {
    const langs = (block as { langs?: unknown }).langs;
    if (Array.isArray(langs)) {
      hasLangBlock = true;
      for (const item of langs) {
        const lang = asScriptLang(item);
        if (lang && !fromBlock.includes(lang)) fromBlock.push(lang);
      }
    }
  }
  const fromFeatures: ScriptLang[] = [];
  for (const feature of features) {
    if (!feature.startsWith('lang:')) continue;
    const lang = asScriptLang(feature.slice('lang:'.length));
    if (lang && !fromFeatures.includes(lang)) fromFeatures.push(lang);
  }
  const langs = hasLangBlock ? fromBlock : fromFeatures;
  const editable = enabled
    && block !== null
    && typeof block === 'object'
    && (block as { editable?: unknown }).editable === true;
  return { enabled, editable, langs };
}

export function scriptEditAllowed(caps: ScriptCaps, row: { name: string; kind?: string }): boolean {
  return caps.enabled && row.kind === 'script' && !isReservedAppletName(row.name);
}

export type SourceChunk = {
  offset: number;
  data: string;
};

export function splitSourceChunks(bytes: Uint8Array): SourceChunk[] {
  const chunks: SourceChunk[] = [];
  for (let offset = 0; offset < bytes.length; offset += SOURCE_CHUNK_BYTES) {
    const slice = bytes.subarray(offset, Math.min(offset + SOURCE_CHUNK_BYTES, bytes.length));
    chunks.push({ offset, data: bytesToBase64(slice) });
  }
  return chunks;
}

export type SourceGetChunk = {
  lang?: unknown;
  size?: unknown;
  sha256?: unknown;
  offset?: unknown;
  length?: unknown;
  eof?: unknown;
  content?: unknown;
  manifest?: unknown;
};

export type SourceAssembly = {
  bytes: Uint8Array;
  lang?: ScriptLang;
  size?: number;
  sha256?: string;
  manifest?: Record<string, unknown>;
};

export function emptySource(): SourceAssembly {
  return { bytes: new Uint8Array(0) };
}

export function applySourceChunk(state: SourceAssembly, chunk: SourceGetChunk): SourceAssembly {
  const offset = typeof chunk.offset === 'number' ? chunk.offset : 0;
  if (offset !== state.bytes.length) {
    throw new Error('offset');
  }
  const raw = typeof chunk.content === 'string' && chunk.content !== '' ? base64ToBytes(chunk.content) : new Uint8Array(0);
  if (typeof chunk.length === 'number' && raw.length !== chunk.length) {
    throw new Error('length');
  }
  const bytes = new Uint8Array(state.bytes.length + raw.length);
  bytes.set(state.bytes);
  bytes.set(raw, state.bytes.length);
  const lang = asScriptLang(chunk.lang) ?? state.lang;
  const manifest = offset === 0 && chunk.manifest !== null && typeof chunk.manifest === 'object' && !Array.isArray(chunk.manifest)
    ? chunk.manifest as Record<string, unknown>
    : state.manifest;
  return {
    bytes,
    lang,
    size: typeof chunk.size === 'number' ? chunk.size : state.size,
    sha256: typeof chunk.sha256 === 'string' ? chunk.sha256.toLowerCase() : state.sha256,
    manifest,
  };
}

export function luaScriptTemplate(name: string): string {
  return `-- ${name}\n`;
}

// Smallest WASM module: magic + version. Enough for a new script before a file is chosen.
export const MINIMAL_WASM = new Uint8Array([0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00]);

export function scriptCommitManifest(
  base: Record<string, unknown> | undefined,
  fields: { name: string; title: string; version: string; lang: ScriptLang },
): Record<string, unknown> {
  return {
    ...(base ?? {}),
    name: fields.name,
    title: fields.title,
    version: fields.version,
    kind: 'script',
    lang: fields.lang,
    abi: typeof base?.abi === 'number' ? base.abi : 1,
  };
}

export type ScriptRpc = (params: Record<string, unknown>) => Promise<{ data?: Record<string, unknown> | null }>;

export async function uploadScript(rpc: ScriptRpc, opts: {
  name: string;
  lang: ScriptLang;
  bytes: Uint8Array;
  manifest: Record<string, unknown>;
  stopFirst: boolean;
  startAfter: boolean;
}): Promise<void> {
  if (opts.bytes.length < 1 || opts.bytes.length > APPLET_MAX_FILE_SIZE) {
    throw new Error('size');
  }
  if (opts.stopFirst) {
    await rpc({ action: 'stop', name: opts.name });
  }
  const sha256 = await sha256Hex(opts.bytes);
  const chunks = splitSourceChunks(opts.bytes);
  try {
    await rpc({
      action: 'source-begin',
      name: opts.name,
      lang: opts.lang,
      size: opts.bytes.length,
      sha256,
    });
    let received = 0;
    for (const chunk of chunks) {
      if (chunk.offset !== received) throw new Error('offset');
      const res = await rpc({
        action: 'source-chunk',
        name: opts.name,
        offset: chunk.offset,
        data: chunk.data,
      });
      const next = res.data?.received;
      received = typeof next === 'number' ? next : received + base64ToBytes(chunk.data).length;
    }
    if (received !== opts.bytes.length) throw new Error('size');
    await rpc({ action: 'source-commit', name: opts.name, manifest: opts.manifest });
  } catch (err) {
    try {
      await rpc({ action: 'source-abort', name: opts.name });
    } catch {
      /* the device may already have dropped the session */
    }
    throw err;
  }
  if (opts.startAfter) {
    await rpc({ action: 'start', name: opts.name });
  }
}

export function parseAutostart(data: unknown, name: string): boolean | undefined {
  if (!data || typeof data !== 'object') return undefined;
  const raw = (data as { autostart?: unknown }).autostart;
  if (typeof raw === 'boolean') return raw;
  if (raw && typeof raw === 'object') {
    const val = (raw as Record<string, unknown>)[name];
    if (typeof val === 'boolean') return val;
  }
  return undefined;
}
