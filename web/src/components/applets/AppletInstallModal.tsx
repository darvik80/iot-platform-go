import { useRef, useState } from 'react';
import { useT } from '../../i18n/I18nContext';
import { formatBytes } from '../../utils/format';
import { errorMsg, useToast } from '../Toast';
import {
  APPLET_MAX_FILE_SIZE,
  appletRpc,
  crc32Hex,
  inferAppletName,
  installAppletFile,
  isValidAppletName,
} from './protocol';

type SelectedFile = {
  fileName: string;
  bytes: Uint8Array;
  crc32: string;
  version?: string;
};

export function AppletInstallModal({
  deviceId,
  initialName,
  existingState,
  onInstalled,
  onClose,
}: {
  deviceId: number;
  initialName?: string;
  existingState?: string;
  onInstalled: (name: string, version?: string) => Promise<void>;
  onClose: () => void;
}) {
  const t = useT();
  const toast = useToast();
  const [name, setName] = useState(initialName ?? '');
  const [appFile, setAppFile] = useState<SelectedFile | null>(null);
  const [jsonFile, setJsonFile] = useState<SelectedFile | null>(null);
  const [fileError, setFileError] = useState('');
  const [stopAndRestart, setStopAndRestart] = useState(true);
  const [startAfter, setStartAfter] = useState(true);

  const [installing, setInstalling] = useState(false);
  const [stage, setStage] = useState('');
  const [progress, setProgress] = useState<{ sent: number; total: number } | null>(null);
  const [error, setError] = useState('');
  const cancelledRef = useRef(false);

  const isRunning = existingState === 'running';
  const lockedName = !!initialName;

  const readSelected = async (file: File | undefined, kind: 'app' | 'json') => {
    setFileError('');
    if (!file) {
      if (kind === 'app') setAppFile(null);
      else setJsonFile(null);
      return;
    }
    const buf = new Uint8Array(await file.arrayBuffer());
    if (buf.length < 1 || buf.length > APPLET_MAX_FILE_SIZE) {
      setFileError(t('applets.installSizeError', { max: formatBytes(APPLET_MAX_FILE_SIZE) }));
      return;
    }
    let version: string | undefined;
    if (kind === 'json') {
      try {
        const parsed = JSON.parse(new TextDecoder().decode(buf)) as { name?: string; version?: string };
        if (typeof parsed.version === 'string') version = parsed.version;
        if (!lockedName && !name && typeof parsed.name === 'string' && isValidAppletName(parsed.name)) {
          setName(parsed.name);
        }
      } catch {
        setFileError(t('applets.installInvalidJson'));
        return;
      }
    }
    if (!lockedName && !name) {
      const inferred = inferAppletName(file.name);
      if (inferred) setName(inferred);
    }
    const item: SelectedFile = { fileName: file.name, bytes: buf, crc32: crc32Hex(buf), version };
    if (kind === 'app') setAppFile(item);
    else setJsonFile(item);
  };

  const trimmedName = name.trim();
  const nameValid = isValidAppletName(trimmedName);
  const canSubmit = !installing && nameValid && (!!appFile || !!jsonFile) && !fileError;

  const handleInstall = async () => {
    if (!canSubmit) return;
    setInstalling(true);
    setError('');
    setProgress(null);
    cancelledRef.current = false;

    try {
      if (isRunning && stopAndRestart) {
        setStage(t('applets.installStageStop', { name: trimmedName }));
        await appletRpc(deviceId, 'applet', { action: 'stop', name: trimmedName });
      }

      // Upload manifest (.json) first so metadata matches if .app follows.
      if (jsonFile) {
        setStage(t('applets.installStageUpload', { file: `${trimmedName}.json` }));
        await installAppletFile({
          deviceId,
          name: trimmedName,
          file: 'json',
          bytes: jsonFile.bytes,
          isCancelled: () => cancelledRef.current,
          onProgress: (sent, total) => setProgress({ sent, total }),
        });
      }

      if (appFile) {
        setStage(t('applets.installStageUpload', { file: `${trimmedName}.app` }));
        await installAppletFile({
          deviceId,
          name: trimmedName,
          file: 'app',
          bytes: appFile.bytes,
          isCancelled: () => cancelledRef.current,
          onProgress: (sent, total) => setProgress({ sent, total }),
        });
      }

      const shouldStart = isRunning ? stopAndRestart : startAfter;
      if (shouldStart && !cancelledRef.current) {
        setProgress(null);
        setStage(t('applets.installStageStart', { name: trimmedName }));
        await appletRpc(deviceId, 'applet', { action: 'start', name: trimmedName });
      }

      toast.success(t('applets.installDone', { name: trimmedName }));
      await onInstalled(trimmedName, jsonFile?.version);
      onClose();
    } catch (e) {
      if (cancelledRef.current) {
        setError(t('applets.installAborted'));
      } else {
        setError(errorMsg(e));
      }
      // Refresh parent list in case we stopped the applet before a failure.
      await onInstalled(trimmedName);
    } finally {
      setInstalling(false);
      setStage('');
      setProgress(null);
    }
  };

  const pct = progress && progress.total > 0 ? Math.round((progress.sent / progress.total) * 100) : 0;

  return (
    <div
      className="modal d-block"
      style={{ backgroundColor: 'rgba(0,0,0,0.5)' }}
      onClick={() => { if (!installing) onClose(); }}
    >
      <div className="modal-dialog" onClick={(e) => e.stopPropagation()}>
        <div className="modal-content">
          <div className="modal-header">
            <h5 className="modal-title">
              {lockedName ? t('applets.updateTitle', { name: lockedName ? trimmedName : '' }) : t('applets.installTitle')}
            </h5>
            <button
              type="button"
              className="btn-close"
              aria-label={t('common.close')}
              disabled={installing}
              onClick={onClose}
            />
          </div>

          <div className="modal-body">
            {error && <div className="alert alert-danger py-2 small">{error}</div>}
            {fileError && <div className="alert alert-warning py-2 small">{fileError}</div>}

            <div className="mb-3">
              <label className="form-label small muted mb-1" htmlFor="applet-install-name">
                {t('applets.colName')}
              </label>
              <input
                id="applet-install-name"
                type="text"
                className={`form-control form-control-sm mono${trimmedName && !nameValid ? ' is-invalid' : ''}`}
                value={name}
                disabled={lockedName || installing}
                placeholder="site"
                onChange={(e) => setName(e.target.value)}
              />
              {trimmedName && !nameValid && (
                <div className="invalid-feedback">{t('applets.installNameHint')}</div>
              )}
            </div>

            <div className="mb-3">
              <label className="form-label small muted mb-1" htmlFor="applet-install-app">
                {t('applets.installAppFile')}
              </label>
              <input
                id="applet-install-app"
                type="file"
                accept=".app,application/octet-stream"
                className="form-control form-control-sm"
                disabled={installing}
                onChange={(e) => void readSelected(e.target.files?.[0], 'app')}
              />
              {appFile && (
                <div className="small muted mono mt-1">
                  {formatBytes(appFile.bytes.length)} · CRC-32 {appFile.crc32}
                </div>
              )}
            </div>

            <div className="mb-3">
              <label className="form-label small muted mb-1" htmlFor="applet-install-json">
                {t('applets.installJsonFile')}
              </label>
              <input
                id="applet-install-json"
                type="file"
                accept=".json,application/json"
                className="form-control form-control-sm"
                disabled={installing}
                onChange={(e) => void readSelected(e.target.files?.[0], 'json')}
              />
              {jsonFile && (
                <div className="small muted mono mt-1">
                  {formatBytes(jsonFile.bytes.length)} · CRC-32 {jsonFile.crc32}
                  {jsonFile.version ? ` · v${jsonFile.version}` : ''}
                </div>
              )}
            </div>

            {isRunning ? (
              <div className="form-check mb-2">
                <input
                  id="applet-install-stop-restart"
                  className="form-check-input"
                  type="checkbox"
                  checked={stopAndRestart}
                  disabled={installing}
                  onChange={(e) => setStopAndRestart(e.target.checked)}
                />
                <label className="form-check-label small" htmlFor="applet-install-stop-restart">
                  {t('applets.installStopRestart')}
                </label>
              </div>
            ) : (
              <div className="form-check mb-2">
                <input
                  id="applet-install-start-after"
                  className="form-check-input"
                  type="checkbox"
                  checked={startAfter}
                  disabled={installing}
                  onChange={(e) => setStartAfter(e.target.checked)}
                />
                <label className="form-check-label small" htmlFor="applet-install-start-after">
                  {t('applets.installStartAfter')}
                </label>
              </div>
            )}

            {installing && (
              <div className="mt-3">
                <div className="d-flex justify-content-between small mb-1">
                  <span>{stage}</span>
                  {progress && (
                    <span className="mono">
                      {progress.sent} / {progress.total} ({pct}%)
                    </span>
                  )}
                </div>
                <div className="progress" style={{ height: 6 }}>
                  <div
                    className="progress-bar"
                    style={{ width: `${progress ? pct : 100}%` }}
                  />
                </div>
              </div>
            )}
          </div>

          <div className="modal-footer">
            {installing ? (
              <button
                type="button"
                className="btn btn-outline-danger btn-sm"
                onClick={() => { cancelledRef.current = true; }}
              >
                {t('common.cancel')}
              </button>
            ) : (
              <>
                <button type="button" className="btn btn-secondary" onClick={onClose}>
                  {t('common.close')}
                </button>
                <button
                  type="button"
                  className="btn btn-primary"
                  disabled={!canSubmit}
                  onClick={() => void handleInstall()}
                >
                  {t('applets.installBtn')}
                </button>
              </>
            )}
          </div>
        </div>
      </div>
    </div>
  );
}
