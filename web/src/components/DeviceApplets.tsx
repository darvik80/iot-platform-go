import { useCallback, useEffect, useState, type ReactNode } from 'react';
import { useT } from '../i18n/I18nContext';
import { formatBytes } from '../utils/format';
import { errorMsg, useToast } from './Toast';
import { AppletConsole } from './applets/AppletConsole';
import { AppletInstallModal } from './applets/AppletInstallModal';
import { ScriptEditor } from './applets/ScriptEditor';
import { appletRpc, parseAutostart } from './applets/protocol';
import {
  configFits,
  configSetRequest,
  detectAppletProtocol,
  EMBED_CONFIG_MAX_BYTES,
  normalizeReportedApps,
  scriptCapability,
  scriptEditAllowed,
  STM32_CONFIG_MAX_BYTES,
  stm32ConfigSupported,
  transportState,
} from './applets/codec';

// Dynamic applets on the device. Two firmware families are supported:
//  - STM32 (hello-stm32f4, spec iot-platform-applets-spec.md): chunked install, console, autostart.
//  - embed (ESP32, spec iot-platform-embed-applets-spec.md): builtin/script kinds, create/destroy,
//    transport switch, script editor via source-* RPC. Catalog install by URL is not wired.

type AppletListItem = {
  name: string;
  state: string;
  ram: number;
  refs: number;
  kind?: string;
  version?: string;
};

type AppletProperty = {
  key: string;
  type: 'boolean' | 'number' | 'string' | 'enum';
  label: string;
  default?: unknown;
  values?: string[];
  min?: number;
  max?: number;
};

type AppletManifest = {
  name: string;
  title?: string;
  version?: string;
  kind?: string;
  lang?: string;
  abi?: number;
  description?: string;
  exports?: string[];
  deps?: string[];
  properties?: AppletProperty[];
};

type AppletInfo = {
  name: string;
  kind?: string;
  state: string;
  ram: number;
  refs: number;
  manifest?: AppletManifest;
  config?: Record<string, unknown>;
};

function stateBadgeClass(state: string): string {
  switch (state) {
    case 'running':
      return 'badge text-bg-success';
    case 'failed':
      return 'badge text-bg-danger';
    case 'missing':
      return 'badge text-bg-warning';
    default:
      return 'badge text-bg-secondary';
  }
}

type Row = {
  name: string;
  state: string;
  ram: number | null;
  refs: number | null;
  kind?: string;
  version?: string;
};
type SubView = 'list' | 'console';

export function DeviceApplets({
  deviceId,
  online,
  reported,
  lastSeenAt,
  canWrite,
}: {
  deviceId: number;
  online: boolean;
  reported?: Record<string, unknown>;
  lastSeenAt?: number | null;
  canWrite: boolean;
}) {
  const t = useT();
  const toast = useToast();
  const protocol = detectAppletProtocol(reported);
  const isEmbed = protocol === 'embed';
  const scriptCaps = scriptCapability(reported);
  const transport = transportState(reported);
  const reportedRows = normalizeReportedApps(reported?.apps);

  const [subView, setSubView] = useState<SubView>('list');
  const [applets, setApplets] = useState<AppletListItem[] | null>(null);
  const [versions, setVersions] = useState<Record<string, string>>({});
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState('');
  const [openName, setOpenName] = useState<string | null>(null);
  const [installTarget, setInstallTarget] = useState<{ name?: string; state?: string } | null>(null);
  const [scriptTarget, setScriptTarget] = useState<
    { mode: 'new' } | { mode: 'edit'; name: string; state: string } | null
  >(null);

  // RPC needs the device online and a write role (the RPC route is write-only).
  const actionsEnabled = online && canWrite;

  const loadList = useCallback(async () => {
    if (!actionsEnabled) return;
    setLoading(true);
    try {
      const res = await appletRpc<{ applets?: AppletListItem[] }>(deviceId, 'applet', { action: 'list' });
      setApplets(Array.isArray(res.data?.applets) ? res.data.applets : []);
      setError('');
    } catch (e) {
      setError(errorMsg(e));
    } finally {
      setLoading(false);
    }
  }, [deviceId, actionsEnabled]);

  useEffect(() => {
    void loadList();
  }, [loadList]);

  // Read-only mode (offline or viewer role): show the last state the device reported.
  const rows: Row[] = actionsEnabled
    ? (applets ?? []).map((a) => ({ name: a.name, state: a.state, ram: a.ram, refs: a.refs, kind: a.kind, version: a.version }))
    : reportedRows.map((r) => ({ name: r.name, state: r.state, ram: r.ram ?? null, refs: null, kind: r.kind, version: r.version }));

  const running = rows.filter((r) => r.state === 'running');
  const ramTotal = running.reduce((sum, r) => sum + (r.ram ?? 0), 0);
  const activeTransport = transport.active;

  const runAction = async (name: string, action: 'start' | 'stop' | 'restart' | 'create' | 'destroy') => {
    setBusy(`${name}:${action}`);
    let scheduled = false;
    try {
      const res = await appletRpc(deviceId, 'applet', { action, name });
      if (res.message === 'scheduled') {
        scheduled = true;
        toast.info(t('applets.scheduled', { name }));
      }
    } catch (e) {
      toast.error(errorMsg(e));
    } finally {
      setBusy('');
      if (scheduled) {
        // Transport applets (coap/mqtt) unload ~400ms after replying.
        window.setTimeout(() => void loadList(), 800);
      } else {
        await loadList();
      }
    }
  };

  const switchTransport = async (to: string) => {
    if (!window.confirm(t('applets.transportConfirm', { name: to }))) return;
    setBusy(`transport:${to}`);
    try {
      await appletRpc(deviceId, 'applet', { action: 'transport.set', transport: to });
      toast.info(t('applets.transportScheduled', { name: to }));
      window.setTimeout(() => void loadList(), 5000);
    } catch (e) {
      const code = (e as { code?: number }).code;
      if (code === 408) {
        // Spec §6.2: a timeout does not mean failure; check the active transport later.
        toast.info(t('applets.transport408'));
        window.setTimeout(() => void loadList(), 60000);
      } else {
        toast.error(errorMsg(e));
      }
    } finally {
      setBusy('');
    }
  };

  // Stop/restart guards. embed: the active transport cannot be stopped by applet stop (switch instead)
  // and refs > 0 blocks. STM32: iot keeps the connection and refs > 0 blocks.
  const stopBlock = (r: Row): string => {
    if (isEmbed) {
      if (r.name === activeTransport) return t('applets.stopBlockedTransport');
      if ((r.refs ?? 0) > 0) return t('applets.stopBlockedRefs', { n: r.refs ?? 0 });
      return '';
    }
    if (r.name === 'iot') return t('applets.stopBlockedIot');
    if ((r.refs ?? 0) > 0) return t('applets.stopBlockedRefs', { n: r.refs ?? 0 });
    return '';
  };

  const recordVersion = useCallback((name: string, version?: string) => {
    if (!version) return;
    setVersions((cur) => (cur[name] === version ? cur : { ...cur, [name]: version }));
  }, []);

  const lastSeenText = lastSeenAt ? new Date(lastSeenAt).toLocaleString() : '—';

  const renderActions = (r: Row) => {
    const locked = !actionsEnabled || !!busy || !!installTarget || !!scriptTarget;
    const isRunning = r.state === 'running';
    const stopReason = stopBlock(r);
    const stopDisabled = locked || !isRunning || !!stopReason;
    const restartDisabled = locked || !isRunning || !!stopReason;
    const isBuiltin = r.kind === 'builtin';
    const isTransport = isEmbed && (r.name === activeTransport || transport.available.includes(r.name));
    const btn = (cls: string, disabled: boolean, onClick: () => void, label: string, key: string) => (
      <button key={key} type="button" className={`btn btn-sm ${cls}`} disabled={disabled} onClick={onClick}>
        {label}
      </button>
    );

    const buttons: ReactNode[] = [];
    buttons.push(btn('btn-outline-secondary', !actionsEnabled || !!busy, () => setOpenName(r.name), t('applets.details'), 'details'));
    if (isEmbed && scriptEditAllowed(scriptCaps, r)) {
      buttons.push(btn('btn-outline-primary', locked, () => setScriptTarget({ mode: 'edit', name: r.name, state: r.state }), t('applets.editScript'), 'edit'));
    }

    if (isEmbed) {
      if (isTransport) {
        // Transport applets are switched with transport.set, never stopped or started directly.
        return buttons;
      }
      if (r.state === 'missing') {
        if (isBuiltin) buttons.push(btn('btn-outline-success', locked, () => void runAction(r.name, 'create'), t('applets.create'), 'create'));
        return buttons;
      }
      if (!isRunning) {
        buttons.push(btn('btn-outline-success', locked, () => void runAction(r.name, 'start'), busy === `${r.name}:start` ? '…' : t('applets.start'), 'start'));
        if (isBuiltin) {
          buttons.push(btn('btn-outline-danger', locked, () => void runAction(r.name, 'destroy'), t('applets.destroy'), 'destroy'));
        }
        return buttons;
      }
    } else if (r.name !== 'iot' && !isRunning) {
      // STM32: update is a chunked install and needs the applet stopped; see the install modal.
      buttons.push(btn('btn-outline-secondary', locked, () => setInstallTarget({ name: r.name, state: r.state }), t('applets.update'), 'update'));
    }

    if (!isRunning) {
      buttons.push(btn('btn-outline-success', locked || isRunning, () => void runAction(r.name, 'start'), busy === `${r.name}:start` ? '…' : t('applets.start'), 'start'));
    } else {
      buttons.push(
        <span key="stop" className="d-inline-block" title={stopReason || undefined}>
          <button type="button" className="btn btn-sm btn-outline-danger" disabled={stopDisabled} onClick={() => void runAction(r.name, 'stop')}>
            {busy === `${r.name}:stop` ? '…' : t('applets.stop')}
          </button>
        </span>,
      );
      // restart = stop + start on the device, so the same stop guards apply
      buttons.push(
        <span key="restart" className="d-inline-block" title={stopReason || undefined}>
          <button type="button" className="btn btn-sm btn-outline-primary" disabled={restartDisabled} onClick={() => void runAction(r.name, 'restart')}>
            {busy === `${r.name}:restart` ? '…' : t('applets.restart')}
          </button>
        </span>,
      );
    }
    return buttons;
  };

  return (
    <div className="panel">
      <div className="d-flex flex-wrap align-items-center justify-content-between gap-2 mb-3">
        {!isEmbed ? (
          <div className="d-flex align-items-center gap-2">
            <div className="btn-group btn-group-sm" role="group">
              <button
                type="button"
                className={`btn ${subView === 'list' ? 'btn-primary' : 'btn-outline-secondary'}`}
                onClick={() => setSubView('list')}
              >
                {t('device.applets')}
              </button>
              <button
                type="button"
                className={`btn ${subView === 'console' ? 'btn-primary' : 'btn-outline-secondary'}`}
                onClick={() => setSubView('console')}
              >
                {t('applets.console')}
              </button>
            </div>
          </div>
        ) : (
          <div />
        )}

        <div className="d-flex flex-wrap align-items-center gap-3 small">
          <span>{t('applets.summary', { running: running.length, total: rows.length })}</span>
          <span className="mono">{t('applets.ram', { kb: (ramTotal / 1024).toFixed(1) })}</span>
          {actionsEnabled && subView === 'list' && (
            <div className="d-flex gap-2">
              {!isEmbed && (
                <button
                  type="button"
                  className="btn btn-primary btn-sm"
                  disabled={!!busy || !!installTarget || !!scriptTarget}
                  onClick={() => setInstallTarget({})}
                >
                  {t('applets.installBtn')}
                </button>
              )}
              {isEmbed && scriptCaps.enabled && scriptCaps.editable && scriptCaps.langs.length > 0 && (
                <button
                  type="button"
                  className="btn btn-primary btn-sm"
                  disabled={!!busy || !!scriptTarget}
                  onClick={() => setScriptTarget({ mode: 'new' })}
                >
                  {t('applets.newScript')}
                </button>
              )}
              <button
                type="button"
                className="btn btn-outline-secondary btn-sm"
                disabled={loading || !!installTarget || !!scriptTarget}
                onClick={() => void loadList()}
              >
                {t('common.refresh')}
              </button>
            </div>
          )}
        </div>
      </div>

      {!actionsEnabled && (
        <p className="small muted mb-2">
          {online ? t('applets.viewerReadOnly') : `${t('applets.offlineReadOnly')} ${t('applets.lastSeen', { time: lastSeenText })}`}
        </p>
      )}

      {isEmbed && transport.available.length > 0 && (
        <div className="d-flex flex-wrap align-items-center gap-2 mb-3 small">
          <span className="muted">{t('applets.transport')}:</span>
          {transport.available.map((name) => (
            <button
              key={name}
              type="button"
              className={`btn btn-sm mono ${name === activeTransport ? 'btn-success' : 'btn-outline-secondary'}`}
              disabled={!actionsEnabled || name === activeTransport || !!busy}
              onClick={() => void switchTransport(name)}
            >
              {name}
              {name === activeTransport ? ` · ${t('applets.transportActive')}` : ''}
            </button>
          ))}
        </div>
      )}

      {subView === 'console' && !isEmbed ? (
        <AppletConsole deviceId={deviceId} disabled={!actionsEnabled || !!installTarget} />
      ) : (
        <>
          {error && <div className="alert alert-danger py-2 small">{error}</div>}
          {loading && !applets && <p className="muted small">{t('common.loading')}</p>}

          {!!rows.length && (
            <div className="table-responsive">
              <table className="table table-sm align-middle mb-0">
                <thead>
                  <tr>
                    <th>{t('applets.colName')}</th>
                    {isEmbed && <th>{t('applets.colKind')}</th>}
                    <th>{t('applets.colVersion')}</th>
                    <th>{t('applets.colState')}</th>
                    <th>{t('applets.colRam')}</th>
                    <th>{t('applets.colRefs')}</th>
                    <th></th>
                  </tr>
                </thead>
                <tbody>
                  {rows.map((r) => (
                    <tr key={r.name}>
                      <td className="mono">{r.name}</td>
                      {isEmbed && (
                        <td>
                          {r.kind ? <span className="badge text-bg-light text-dark">{r.kind}</span> : <span className="muted">—</span>}
                        </td>
                      )}
                      <td className="mono small muted">{r.version ?? versions[r.name] ?? '—'}</td>
                      <td>
                        <span className={stateBadgeClass(r.state)}>{r.state}</span>
                      </td>
                      <td className="mono">{r.ram === null ? '—' : formatBytes(r.ram)}</td>
                      <td className="mono">{r.refs ?? '—'}</td>
                      <td>
                        <div className="d-flex flex-wrap justify-content-end gap-1">{renderActions(r)}</div>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}

          {!rows.length && !loading && !error && <p className="muted small mb-0">{t('applets.empty')}</p>}
        </>
      )}

      {openName && (
        <AppletDetails
          deviceId={deviceId}
          name={openName}
          protocol={protocol}
          canEdit={actionsEnabled}
          state={rows.find((r) => r.name === openName)?.state ?? 'stopped'}
          onOpenApplet={setOpenName}
          onChanged={loadList}
          onClose={() => setOpenName(null)}
        />
      )}

      {scriptTarget && isEmbed && (
        <ScriptEditor
          deviceId={deviceId}
          target={scriptTarget}
          caps={scriptCaps}
          takenNames={rows.map((r) => r.name)}
          onSaved={loadList}
          onClose={() => setScriptTarget(null)}
        />
      )}

      {installTarget && !isEmbed && (
        <AppletInstallModal
          deviceId={deviceId}
          initialName={installTarget.name}
          existingState={installTarget.state}
          onInstalled={async (name, version) => {
            recordVersion(name, version);
            await loadList();
          }}
          onClose={() => setInstallTarget(null)}
        />
      )}
    </div>
  );
}

function AppletDetails({
  deviceId,
  name,
  protocol,
  canEdit,
  state,
  onOpenApplet,
  onChanged,
  onClose,
}: {
  deviceId: number;
  name: string;
  protocol: 'stm32' | 'embed';
  canEdit: boolean;
  state: string;
  onOpenApplet: (name: string) => void;
  onChanged: () => Promise<void>;
  onClose: () => void;
}) {
  const t = useT();
  const toast = useToast();
  const isEmbed = protocol === 'embed';
  const [info, setInfo] = useState<AppletInfo | null>(null);
  const [values, setValues] = useState<Record<string, unknown>>({});
  const [autostart, setAutostart] = useState<boolean | undefined>(undefined);
  // STM32 only: undefined while loading, false when applet-config cannot store config.
  const [configSupported, setConfigSupported] = useState<boolean | undefined>(undefined);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    let cancelled = false;
    (async () => {
      try {
        const res = await appletRpc<AppletInfo | null>(deviceId, 'applet', { action: 'info', name });
        const data = res.data;
        if (!data) throw new Error('empty applet info');
        if (cancelled) return;
        setInfo(data);
        // Spec: show config ?? default for every declared property.
        const initial: Record<string, unknown> = {};
        for (const p of data.manifest?.properties ?? []) {
          initial[p.key] = data.config?.[p.key] ?? p.default;
        }
        setValues(initial);

        // STM32 only: autostart comes from applet-config. embed keeps autostart on the device.
        if (!isEmbed) {
          try {
            const cfgRes = await appletRpc<unknown>(deviceId, 'applet-config', { name, action: 'get' });
            if (!cancelled) {
              setAutostart(parseAutostart(cfgRes.data, name));
              setConfigSupported(stm32ConfigSupported(cfgRes.data));
            }
          } catch {
            // applet-config is missing on older firmware: nothing can be saved there.
            if (!cancelled) setConfigSupported(false);
          }
        }
      } catch (e) {
        if (!cancelled) setError(errorMsg(e));
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [deviceId, name, isEmbed]);

  const kind = info?.manifest?.kind ?? info?.kind;
  const properties = info?.manifest?.properties ?? [];
  const removable = state !== 'running';
  const removeAction = isEmbed && kind === 'builtin' ? 'destroy' : 'remove';
  const hasEditable = properties.length > 0 || (!isEmbed && autostart !== undefined);
  // STM32 firmware without applet-config support: show the state, but do not allow edits.
  const configLocked = !isEmbed && configSupported !== true;
  const configMax = isEmbed ? EMBED_CONFIG_MAX_BYTES : STM32_CONFIG_MAX_BYTES;

  const save = async () => {
    setBusy(true);
    try {
      const config: Record<string, unknown> = {};
      for (const p of properties) {
        const v = values[p.key];
        if (v !== undefined && v !== null && v !== '') config[p.key] = v;
      }
      if (!configFits(config, configMax)) {
        toast.error(t('applets.configTooLarge', { max: configMax }));
        return;
      }
      const req = configSetRequest(protocol, name, config, autostart);
      await appletRpc(deviceId, req.method, req.params);
      toast.success(t('applets.saved'));
      await onChanged();
    } catch (e) {
      toast.error(errorMsg(e));
    } finally {
      setBusy(false);
    }
  };

  const remove = async () => {
    const confirmText = removeAction === 'destroy' ? t('applets.confirmDestroy', { name }) : t('applets.confirmRemove', { name });
    if (!window.confirm(confirmText)) return;
    setBusy(true);
    try {
      await appletRpc(deviceId, 'applet', { action: removeAction, name });
      await onChanged();
      onClose();
    } catch (e) {
      toast.error(errorMsg(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="modal d-block" style={{ backgroundColor: 'rgba(0,0,0,0.5)' }} onClick={onClose}>
      <div className="modal-dialog modal-lg" onClick={(e) => e.stopPropagation()}>
        <div className="modal-content">
          <div className="modal-header">
            <h5 className="modal-title">
              <span className="mono">{name}</span>
              {info?.manifest?.version && <span className="badge text-bg-secondary ms-2">{info.manifest.version}</span>}
              {isEmbed && kind && <span className="badge text-bg-light text-dark ms-2">{kind}</span>}
            </h5>
            <button type="button" className="btn-close" aria-label={t('common.close')} onClick={onClose} />
          </div>
          <div className="modal-body">
            {error && <div className="alert alert-danger py-2 small">{error}</div>}
            {!info && !error && <p className="muted small">{t('common.loading')}</p>}
            {info && (
              <>
                {configLocked && configSupported === false && (
                  <div className="alert alert-warning py-2 small">{t('applets.configUnsupported')}</div>
                )}
                {info.manifest?.title && <div className="fw-semibold mb-1">{info.manifest.title}</div>}
                {info.manifest?.description && <p className="small muted mb-3">{info.manifest.description}</p>}

                <div className="row g-3 mb-3 small">
                  <div className="col-md-4">
                    <div className="muted mb-1">{t('applets.exports')}</div>
                    <div className="d-flex flex-wrap gap-1">
                      {(info.manifest?.exports ?? []).map((e) => (
                        <span key={e} className="badge text-bg-secondary mono">{e}</span>
                      ))}
                      {!(info.manifest?.exports ?? []).length && <span className="muted">—</span>}
                    </div>
                  </div>
                  <div className="col-md-4">
                    <div className="muted mb-1">{t('applets.deps')}</div>
                    <div className="d-flex flex-wrap gap-1">
                      {(info.manifest?.deps ?? []).map((d) => (
                        <button key={d} type="button" className="badge text-bg-info border-0 mono" onClick={() => onOpenApplet(d)}>
                          {d}
                        </button>
                      ))}
                      {!(info.manifest?.deps ?? []).length && <span className="muted">—</span>}
                    </div>
                  </div>
                  {isEmbed && info.manifest?.lang && (
                    <div className="col-md-4">
                      <div className="muted mb-1">{t('applets.lang')}</div>
                      <span className="mono">
                        {info.manifest.lang}
                        {info.manifest.abi !== undefined ? ` · ABI ${info.manifest.abi}` : ''}
                      </span>
                    </div>
                  )}
                  {!isEmbed && autostart !== undefined && (
                    <div className="col-md-4">
                      <div className="muted mb-1">{t('applets.autostart')}</div>
                      <div className="form-check form-switch">
                        <input
                          id="applet-autostart-toggle"
                          className="form-check-input"
                          type="checkbox"
                          role="switch"
                          checked={autostart}
                          disabled={!canEdit || busy || configLocked}
                          onChange={(e) => setAutostart(e.target.checked)}
                        />
                        <label className="form-check-label small" htmlFor="applet-autostart-toggle">
                          {autostart ? t('applets.autostartOn') : t('applets.autostartOff')}
                        </label>
                      </div>
                    </div>
                  )}
                </div>

                <h3 className="h6 text-uppercase muted">{t('applets.properties')}</h3>
                {!properties.length && <p className="small muted mb-0">{t('applets.noProperties')}</p>}
                <div className="row g-3">
                  {properties.map((p) => (
                    <div key={p.key} className="col-md-6">
                      <PropertyInput
                        prop={p}
                        value={values[p.key]}
                        disabled={!canEdit || busy || configLocked}
                        onChange={(v) => setValues((cur) => ({ ...cur, [p.key]: v }))}
                      />
                    </div>
                  ))}
                </div>
              </>
            )}
          </div>
          <div className="modal-footer justify-content-between">
            <span>
              <span className="d-inline-block" title={!removable ? t('applets.removeNeedsStopped') : undefined}>
                <button type="button" className="btn btn-outline-danger btn-sm" disabled={!canEdit || !removable || busy || !info} onClick={() => void remove()}>
                  {removeAction === 'destroy' ? t('applets.destroy') : t('applets.remove')}
                </button>
              </span>
            </span>
            <div className="d-flex gap-2">
              <button type="button" className="btn btn-secondary" onClick={onClose}>{t('common.close')}</button>
              {hasEditable && (
                <button type="button" className="btn btn-primary" disabled={!canEdit || busy || !info || configLocked} onClick={() => void save()}>
                  {t('common.save')}
                </button>
              )}
            </div>
          </div>
        </div>
      </div>
    </div>
  );
}

function PropertyInput({
  prop,
  value,
  disabled,
  onChange,
}: {
  prop: AppletProperty;
  value: unknown;
  disabled: boolean;
  onChange: (value: unknown) => void;
}) {
  const id = `applet-prop-${prop.key}`;

  if (prop.type === 'boolean') {
    return (
      <div className="form-check form-switch">
        <input
          id={id}
          className="form-check-input"
          type="checkbox"
          role="switch"
          checked={value === true}
          disabled={disabled}
          onChange={(e) => onChange(e.target.checked)}
        />
        <label className="form-check-label small" htmlFor={id}>{prop.label}</label>
      </div>
    );
  }

  let control;
  if (prop.type === 'enum') {
    control = (
      <select id={id} className="form-select form-select-sm" value={String(value ?? '')} disabled={disabled} onChange={(e) => onChange(e.target.value)}>
        {(prop.values ?? []).map((v) => (
          <option key={v} value={v}>{v}</option>
        ))}
      </select>
    );
  } else if (prop.type === 'number') {
    control = (
      <input
        id={id}
        type="number"
        className="form-control form-control-sm"
        min={prop.min}
        max={prop.max}
        value={value === undefined || value === null ? '' : String(value)}
        disabled={disabled}
        onChange={(e) => onChange(e.target.value === '' ? undefined : Number(e.target.value))}
      />
    );
  } else {
    control = (
      <input id={id} type="text" className="form-control form-control-sm" value={String(value ?? '')} disabled={disabled} onChange={(e) => onChange(e.target.value)} />
    );
  }

  return (
    <div>
      <label className="form-label small muted mb-1" htmlFor={id}>{prop.label}</label>
      {control}
    </div>
  );
}
