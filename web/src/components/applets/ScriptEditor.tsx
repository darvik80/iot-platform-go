import { useEffect, useState } from 'react';
import { useT } from '../../i18n/I18nContext';
import { formatBytes } from '../../utils/format';
import { errorMsg, useToast } from '../Toast';
import {
  APPLET_MAX_FILE_SIZE,
  isReservedAppletName,
  isScriptAppletName,
  luaScriptTemplate,
  MINIMAL_WASM,
  scriptCommitManifest,
  sha256Hex,
  type ScriptCaps,
  type ScriptLang,
} from './codec';
import { LuaEditor } from './LuaEditor';
import { AppletRpcError, fetchScriptSource, saveScriptSource } from './protocol';

type EditorTarget =
  | { mode: 'new' }
  | { mode: 'edit'; name: string; state: string };

export function ScriptEditor({
  deviceId,
  target,
  caps,
  takenNames,
  onSaved,
  onClose,
}: {
  deviceId: number;
  target: EditorTarget;
  caps: ScriptCaps;
  takenNames: string[];
  onSaved: () => Promise<void>;
  onClose: () => void;
}) {
  const t = useT();
  const toast = useToast();
  const isNew = target.mode === 'new';
  const readOnly = !caps.editable;

  const [name, setName] = useState(isNew ? '' : target.name);
  const [lang, setLang] = useState<ScriptLang>(caps.langs[0] ?? 'lua');
  const [title, setTitle] = useState(isNew ? '' : target.name);
  const [version, setVersion] = useState('0.1.0');
  const [text, setText] = useState(isNew ? luaScriptTemplate('') : '');
  const [bytes, setBytes] = useState<Uint8Array>(MINIMAL_WASM);
  const [baseManifest, setBaseManifest] = useState<Record<string, unknown> | undefined>();
  const [sha, setSha] = useState('');
  const [loading, setLoading] = useState(!isNew);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const [stopFirst, setStopFirst] = useState(!isNew && target.mode === 'edit' && target.state === 'running');
  const [startAfter, setStartAfter] = useState(!isNew && target.mode === 'edit' && target.state === 'running');

  const running = !isNew && target.state === 'running';
  const trimmed = name.trim();
  const nameTaken = isNew && takenNames.includes(trimmed);
  const nameOk = isScriptAppletName(trimmed) && !nameTaken;

  useEffect(() => {
    if (isNew) return;
    let live = true;
    setLoading(true);
    fetchScriptSource(deviceId, target.name)
      .then(async (src) => {
        if (!live) return;
        const nextLang: ScriptLang = src.lang === 'wasm' ? 'wasm' : 'lua';
        setLang(nextLang);
        setBytes(src.bytes);
        setBaseManifest(src.manifest);
        const manifestTitle = typeof src.manifest?.title === 'string' ? src.manifest.title : target.name;
        const manifestVersion = typeof src.manifest?.version === 'string' ? src.manifest.version : '0.1.0';
        setTitle(manifestTitle);
        setVersion(manifestVersion);
        if (nextLang === 'lua') setText(new TextDecoder().decode(src.bytes));
        setSha(src.sha256 || await sha256Hex(src.bytes));
        setError('');
      })
      .catch((err) => {
        if (live) setError(errorMsg(err));
      })
      .finally(() => {
        if (live) setLoading(false);
      });
    return () => { live = false; };
  }, [deviceId, isNew, target]);

  const currentBytes = (): Uint8Array => (lang === 'lua' ? new TextEncoder().encode(text) : bytes);

  const downloadWasm = () => {
    const blob = new Blob([bytes], { type: 'application/wasm' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = `${trimmed || 'script'}.wasm`;
    a.click();
    URL.revokeObjectURL(url);
  };

  const replaceWasm = async (file: File | undefined) => {
    if (!file) return;
    const buf = new Uint8Array(await file.arrayBuffer());
    if (buf.length < 1 || buf.length > APPLET_MAX_FILE_SIZE) {
      setError(t('applets.scriptSize', { max: formatBytes(APPLET_MAX_FILE_SIZE) }));
      return;
    }
    setBytes(buf);
    setSha(await sha256Hex(buf));
    setError('');
  };

  const handleSave = async () => {
    const payload = currentBytes();
    if (payload.length < 1 || payload.length > APPLET_MAX_FILE_SIZE) {
      setError(t('applets.scriptSize', { max: formatBytes(APPLET_MAX_FILE_SIZE) }));
      return;
    }
    if (running && !stopFirst) {
      setError(t('applets.scriptNeedStop'));
      return;
    }
    setSaving(true);
    setError('');
    try {
      await saveScriptSource(deviceId, {
        name: trimmed,
        lang,
        bytes: payload,
        manifest: scriptCommitManifest(baseManifest, {
          name: trimmed,
          title: title.trim() || trimmed,
          version: version.trim() || '0.1.0',
          lang,
        }),
        stopFirst,
        startAfter,
      });
      toast.success(t('applets.scriptSaved', { name: trimmed }));
      await onSaved();
      onClose();
    } catch (err) {
      if (err instanceof AppletRpcError && err.code === 422) setError(t('applets.scriptShaMismatch'));
      else if (err instanceof AppletRpcError && err.code === 503) setError(t('applets.scriptBusy'));
      else if (err instanceof AppletRpcError && err.code === 409 && /stop/i.test(err.rpcMessage)) setError(t('applets.scriptNeedStop'));
      else setError(errorMsg(err));
      await onSaved();
    } finally {
      setSaving(false);
    }
  };

  const size = currentBytes().length;
  const canSave = !readOnly && !loading && !saving && nameOk && size >= 1 && size <= APPLET_MAX_FILE_SIZE && (lang !== 'wasm' || bytes.length > 0);

  return (
    <div
      className="modal d-block"
      style={{ backgroundColor: 'rgba(0,0,0,0.5)' }}
      onClick={() => { if (!saving) onClose(); }}
    >
      <div className="modal-dialog modal-lg" onClick={(e) => e.stopPropagation()}>
        <div className="modal-content">
          <div className="modal-header">
            <h5 className="modal-title">
              {isNew ? t('applets.scriptNewTitle') : t('applets.scriptTitle', { name: target.mode === 'edit' ? target.name : trimmed })}
            </h5>
            <button type="button" className="btn-close" aria-label={t('common.close')} disabled={saving} onClick={onClose} />
          </div>
          <div className="modal-body">
            {error && <div className="alert alert-danger py-2 small">{error}</div>}
            {readOnly && <p className="small muted">{t('applets.scriptReadOnly')}</p>}
            {loading ? (
              <p className="muted small mb-0">{t('applets.scriptLoading')}</p>
            ) : (
              <>
                <div className="row g-2 mb-3">
                  <div className="col-md-4">
                    <label className="form-label small muted mb-1" htmlFor="script-name">{t('applets.colName')}</label>
                    <input
                      id="script-name"
                      className={`form-control form-control-sm mono${trimmed && !nameOk ? ' is-invalid' : ''}`}
                      value={name}
                      disabled={!isNew || saving}
                      onChange={(e) => {
                        const next = e.target.value;
                        setName(next);
                        if (isNew && lang === 'lua' && (text === luaScriptTemplate('') || text === luaScriptTemplate(name))) {
                          setText(luaScriptTemplate(next.trim()));
                        }
                        if (isNew && !title) setTitle(next.trim());
                      }}
                    />
                    {trimmed && !isScriptAppletName(trimmed) && <div className="invalid-feedback">{isReservedAppletName(trimmed) ? t('applets.scriptReserved') : t('applets.installNameHint')}</div>}
                    {nameTaken && <div className="invalid-feedback d-block">{t('applets.scriptNameTaken')}</div>}
                  </div>
                  <div className="col-md-3">
                    <label className="form-label small muted mb-1" htmlFor="script-lang">{t('applets.scriptLang')}</label>
                    <select
                      id="script-lang"
                      className="form-select form-select-sm"
                      value={lang}
                      disabled={!isNew || saving || caps.langs.length < 2}
                      onChange={(e) => {
                        const next = e.target.value === 'wasm' ? 'wasm' : 'lua';
                        setLang(next);
                        if (next === 'lua') setText(luaScriptTemplate(trimmed));
                        if (next === 'wasm') setBytes(MINIMAL_WASM);
                      }}
                    >
                      {(caps.langs.length ? caps.langs : [lang]).map((item) => (
                        <option key={item} value={item}>{item}</option>
                      ))}
                    </select>
                  </div>
                  <div className="col-md-3">
                    <label className="form-label small muted mb-1" htmlFor="script-title">{t('applets.scriptTitleField')}</label>
                    <input id="script-title" className="form-control form-control-sm" value={title} disabled={readOnly || saving} onChange={(e) => setTitle(e.target.value)} />
                  </div>
                  <div className="col-md-2">
                    <label className="form-label small muted mb-1" htmlFor="script-version">{t('applets.scriptVersion')}</label>
                    <input id="script-version" className="form-control form-control-sm mono" value={version} disabled={readOnly || saving} onChange={(e) => setVersion(e.target.value)} />
                  </div>
                </div>

                {lang === 'lua' ? (
                  <div className="mb-3">
                    <label className="form-label small muted mb-1" htmlFor="script-source">{t('applets.scriptSource')}</label>
                    <LuaEditor
                      value={text}
                      readOnly={readOnly || saving}
                      label={t('applets.scriptSource')}
                      onChange={setText}
                    />
                  </div>
                ) : (
                  <div className="mb-3">
                    <p className="small muted">{t('applets.scriptWasmHint')}</p>
                    <div className="d-flex flex-wrap gap-2">
                      <button type="button" className="btn btn-outline-secondary btn-sm" onClick={downloadWasm}>
                        {t('applets.scriptDownload')}
                      </button>
                      {!readOnly && (
                        <label className="btn btn-outline-secondary btn-sm mb-0">
                          {t('applets.scriptReplace')}
                          <input
                            type="file"
                            accept=".wasm,application/wasm"
                            className="d-none"
                            disabled={saving}
                            onChange={(e) => void replaceWasm(e.target.files?.[0])}
                          />
                        </label>
                      )}
                    </div>
                  </div>
                )}

                <p className="small muted mono mb-2">
                  {formatBytes(size)}
                  {sha ? ` · ${t('applets.scriptSha', { sha })}` : ''}
                </p>

                {!readOnly && running && (
                  <div className="form-check mb-2">
                    <input id="script-stop" className="form-check-input" type="checkbox" checked={stopFirst} disabled={saving} onChange={(e) => setStopFirst(e.target.checked)} />
                    <label className="form-check-label small" htmlFor="script-stop">{t('applets.scriptStopBefore')}</label>
                  </div>
                )}
                {!readOnly && (
                  <div className="form-check mb-2">
                    <input id="script-start" className="form-check-input" type="checkbox" checked={startAfter} disabled={saving} onChange={(e) => setStartAfter(e.target.checked)} />
                    <label className="form-check-label small" htmlFor="script-start">{t('applets.scriptStartAfter')}</label>
                  </div>
                )}
                {saving && <p className="small muted mb-0">{t('applets.scriptSaving')}</p>}
              </>
            )}
          </div>
          <div className="modal-footer">
            <button type="button" className="btn btn-secondary" disabled={saving} onClick={onClose}>{t('common.close')}</button>
            {!readOnly && (
              <button type="button" className="btn btn-primary" disabled={!canSave} onClick={() => void handleSave()}>
                {saving ? t('applets.scriptSaving') : t('common.save')}
              </button>
            )}
          </div>
        </div>
      </div>
    </div>
  );
}
