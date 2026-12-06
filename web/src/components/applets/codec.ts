// Pure protocol helpers for dynamic applets (spec: iot-platform-applets-spec.md).
// No DOM/API imports so these can be unit-tested directly under Node.

export const APPLET_CHUNK_SIZE = 192;
export const APPLET_MAX_FILE_SIZE = 65536;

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
