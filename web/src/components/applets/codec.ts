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
