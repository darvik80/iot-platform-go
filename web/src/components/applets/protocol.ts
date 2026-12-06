import { api } from '../../api/client';
import {
  APPLET_MAX_FILE_SIZE,
  crc32Hex,
  splitInstallChunks,
} from './codec';

export {
  APPLET_CHUNK_SIZE,
  APPLET_MAX_FILE_SIZE,
  SAFE_CONSOLE_COMMANDS,
  appletPropertiesToFormFields,
  bytesToBase64,
  crc32,
  crc32Hex,
  inferAppletName,
  initialAppletConfig,
  isValidAppletName,
  normalizeAppletState,
  parseAutostart,
  splitInstallChunks,
} from './codec';
export type { AppletFormField, InstallChunk } from './codec';

export type RPCCall = {
  status?: string;
  code?: number | null;
  message?: string;
  data_json?: string | null;
};

export type AppletRpcResult<T> = {
  data: T;
  message: string;
  code: number;
};

export class AppletRpcError extends Error {
  readonly code: number;
  readonly rpcMessage: string;

  constructor(message: string, code: number, rpcMessage: string) {
    super(message);
    this.name = 'AppletRpcError';
    this.code = code;
    this.rpcMessage = rpcMessage;
  }
}

export async function appletRpc<T>(
  deviceId: number,
  method: string,
  params: Record<string, unknown>,
): Promise<AppletRpcResult<T>> {
  const call = await api<RPCCall>(`/devices/${deviceId}/rpc`, {
    method: 'POST',
    body: JSON.stringify({ method, params }),
  });
  const code = typeof call.code === 'number' ? call.code : 0;
  const rpcMessage = call.message || call.status || 'failed';
  if (call.status !== 'ok') {
    const suffix = code !== 0 ? ` (code ${code})` : '';
    throw new AppletRpcError(`${rpcMessage}${suffix}`, code, rpcMessage);
  }
  const data = (call.data_json ? JSON.parse(call.data_json) : null) as T;
  return { data, message: rpcMessage, code };
}

export type InstallFileOptions = {
  deviceId: number;
  name: string;
  file: 'app' | 'json';
  bytes: Uint8Array;
  isCancelled: () => boolean;
  onProgress: (sent: number, total: number) => void;
};

export async function installAppletFile(opts: InstallFileOptions): Promise<void> {
  const { deviceId, name, file, bytes, isCancelled, onProgress } = opts;
  if (bytes.length < 1 || bytes.length > APPLET_MAX_FILE_SIZE) {
    throw new Error(`File size must be between 1 and ${APPLET_MAX_FILE_SIZE} bytes`);
  }

  const chunks = splitInstallChunks(bytes);
  onProgress(0, chunks.length);

  await appletRpc(deviceId, 'applet', {
    action: 'install-begin',
    name,
    file,
    size: bytes.length,
    crc32: crc32Hex(bytes),
  });

  try {
    for (const chunk of chunks) {
      if (isCancelled()) {
        throw new Error('cancelled');
      }
      await appletRpc(deviceId, 'applet', {
        action: 'install-chunk',
        seq: chunk.seq,
        crc32: chunk.crc32,
        data: chunk.data,
      });
      onProgress(chunk.seq + 1, chunks.length);
    }

    if (isCancelled()) {
      throw new Error('cancelled');
    }

    await appletRpc(deviceId, 'applet', { action: 'install-end' });
  } catch (err) {
    // Best-effort abort so the device does not wait 30s to clean up the temp file.
    try {
      await appletRpc(deviceId, 'applet', { action: 'install-abort' });
    } catch {
      /* ignore abort errors */
    }
    throw err;
  }
}
