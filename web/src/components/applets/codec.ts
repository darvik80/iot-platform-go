// Pure protocol helpers for dynamic applets (spec: iot-platform-applets-spec.md).
// No DOM/API imports so these can be unit-tested directly under Node.

export const APPLET_CHUNK_SIZE = 192;
export const APPLET_MAX_FILE_SIZE = 65536;
/** embed lua source put limit (spec §5.10). */
export const SOURCE_MAX_PUT_BYTES = 16384;
/** embed lua source-get one-shot limit (spec §5.10). */
export const SOURCE_MAX_GET_BYTES = 12288;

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

export function isValidAppletName(name: string): boolean {
  return /^[a-z0-9_-]{1,15}$/.test(name) && name !== 'iot';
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

/** Map legacy embed aliases onto the shared wire vocabulary. */
export function normalizeAppletState(state: string): string {
  if (state === 'enabled') return 'running';
  if (state === 'disabled') return 'stopped';
  return state;
}

export function normalizeReportedApps(raw: unknown): ReportedAppRow[] {
  if (raw === null || typeof raw !== 'object' || Array.isArray(raw)) return [];
  return Object.entries(raw as Record<string, unknown>).map(([name, value]) => {
    if (value !== null && typeof value === 'object') {
      const o = value as Record<string, unknown>;
      return {
        name,
        state: normalizeAppletState(typeof o.state === 'string' ? o.state : 'unknown'),
        kind: typeof o.kind === 'string' ? o.kind : undefined,
        version: typeof o.version === 'string' ? o.version : undefined,
        ram: typeof o.ram === 'number' ? o.ram : undefined,
      };
    }
    return { name, state: normalizeAppletState(String(value)) };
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

/** Wire types from embed `manifest.properties` (spec §5.7) → PluginFormField types. */
export type AppletFormField = {
  key: string;
  type: 'number' | 'string' | 'select' | 'checkbox' | 'time' | 'timezone' | 'object' | 'array';
  label?: string;
  min?: number;
  max?: number;
  options?: { value: string; label: string }[];
  fields?: AppletFormField[];
  add?: unknown;
  add_label?: string;
  remove_label?: string;
  placeholder?: string;
  wide?: boolean;
};

function mapAppletPropertyType(raw: string): AppletFormField['type'] | null {
  switch (raw) {
    case 'boolean':
      return 'checkbox';
    case 'enum':
      return 'select';
    case 'number':
    case 'string':
    case 'time':
    case 'timezone':
    case 'object':
    case 'array':
      return raw;
    default:
      return null;
  }
}

/**
 * Map embed/STM32 `manifest.properties[]` onto the shared PluginForm schema.
 * Unknown `type` values are dropped (never String(object)).
 */
export function appletPropertiesToFormFields(props: unknown): AppletFormField[] {
  if (!Array.isArray(props)) return [];
  const out: AppletFormField[] = [];
  for (const raw of props) {
    if (!raw || typeof raw !== 'object' || Array.isArray(raw)) continue;
    const p = raw as Record<string, unknown>;
    const key = typeof p.key === 'string' ? p.key : '';
    if (!key) continue;
    const type = mapAppletPropertyType(typeof p.type === 'string' ? p.type : '');
    if (!type) continue;

    const field: AppletFormField = {
      key,
      type,
      label: typeof p.label === 'string' ? p.label : key,
    };
    if (typeof p.min === 'number') field.min = p.min;
    if (typeof p.max === 'number') field.max = p.max;
    if (typeof p.placeholder === 'string') field.placeholder = p.placeholder;
    if (typeof p.add_label === 'string') field.add_label = p.add_label;
    if (typeof p.remove_label === 'string') field.remove_label = p.remove_label;
    if (p.add !== undefined) field.add = p.add;
    if (type === 'object' || type === 'array') field.wide = true;

    if (type === 'select' && Array.isArray(p.values)) {
      field.options = p.values
        .filter((v): v is string => typeof v === 'string')
        .map((v) => ({ value: v, label: v }));
    }
    if ((type === 'object' || type === 'array') && Array.isArray(p.fields)) {
      field.fields = appletPropertiesToFormFields(p.fields);
    }
    out.push(field);
  }
  return out;
}

/** Seed missing config keys from property defaults / nested field defaults. */
export function initialAppletConfig(
  properties: unknown,
  config: Record<string, unknown> | undefined,
): Record<string, unknown> {
  const initial: Record<string, unknown> = {};
  if (!Array.isArray(properties)) return initial;
  for (const raw of properties) {
    if (!raw || typeof raw !== 'object' || Array.isArray(raw)) continue;
    const p = raw as Record<string, unknown>;
    const key = typeof p.key === 'string' ? p.key : '';
    if (!key) continue;
    if (config && key in config) {
      initial[key] = config[key];
      continue;
    }
    if (p.default !== undefined) {
      initial[key] = p.default;
      continue;
    }
    if (p.type === 'array') {
      initial[key] = [];
      continue;
    }
    if (p.type === 'object' && Array.isArray(p.fields)) {
      const nested: Record<string, unknown> = {};
      for (const f of p.fields) {
        if (!f || typeof f !== 'object' || Array.isArray(f)) continue;
        const fp = f as Record<string, unknown>;
        if (typeof fp.key === 'string' && fp.default !== undefined) nested[fp.key] = fp.default;
      }
      initial[key] = nested;
    }
  }
  return initial;
}

export type SourceEditorPanel = {
  id?: string;
  title?: string;
  lang: string;
};

function walkUiPanels(node: unknown, out: Record<string, unknown>[]): void {
  if (!node || typeof node !== 'object') return;
  const o = node as Record<string, unknown>;
  if (Array.isArray(o.panels)) {
    for (const p of o.panels) {
      if (p && typeof p === 'object' && !Array.isArray(p)) {
        out.push(p as Record<string, unknown>);
        walkUiPanels(p, out);
      }
    }
  }
}

/** Spec §5.10: show editor when ui has panel type=editor, or manifest.lang=lua. */
export function findSourceEditorPanel(manifest: unknown): SourceEditorPanel | null {
  if (!manifest || typeof manifest !== 'object' || Array.isArray(manifest)) return null;
  const m = manifest as Record<string, unknown>;
  const panels: Record<string, unknown>[] = [];
  walkUiPanels(m.ui, panels);
  for (const p of panels) {
    if (p.type !== 'editor') continue;
    const bind = p.bind && typeof p.bind === 'object' && !Array.isArray(p.bind)
      ? (p.bind as Record<string, unknown>)
      : {};
    const lang =
      (typeof bind.lang === 'string' && bind.lang) ||
      (typeof m.lang === 'string' && m.lang) ||
      'lua';
    return {
      id: typeof p.id === 'string' ? p.id : undefined,
      title: typeof p.title === 'string' ? p.title : undefined,
      lang,
    };
  }
  if (m.lang === 'lua') return { title: 'main.lua', lang: 'lua' };
  return null;
}

export function textToUtf8Bytes(text: string): Uint8Array {
  return new TextEncoder().encode(text);
}

export function utf8BytesToText(bytes: Uint8Array): string {
  return new TextDecoder().decode(bytes);
}
