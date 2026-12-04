import { useCallback, useEffect, useState } from 'react';
import { useT } from '../i18n/I18nContext';
import { formatBytes } from '../utils/format';
import { errorMsg, useToast } from './Toast';
import { AppletConsole } from './applets/AppletConsole';
import { AppletInstallModal } from './applets/AppletInstallModal';
import { appletRpc, parseAutostart } from './applets/protocol';

// Dynamic applets on the device (spec: iot-platform-applets-spec.md).

type AppletListItem = {
  name: string;
  state: string;
  ram: number;
  refs: number;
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
  description?: string;
  exports?: string[];
  deps?: string[];
  properties?: AppletProperty[];
};

type AppletInfo = {
  name: string;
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

type Row = { name: string; state: string; ram: number | null; refs: number | null };
type SubView = 'list' | 'console';

export function DeviceApplets({
  deviceId,
  online,
  reportedApps,
  canWrite,
}: {
  deviceId: number;
  online: boolean;
  reportedApps?: Record<string, unknown>;
  canWrite: boolean;
}) {
  const t = useT();
  const toast = useToast();
  const [subView, setSubView] = useState<SubView>('list');
  const [applets, setApplets] = useState<AppletListItem[] | null>(null);
  const [versions, setVersions] = useState<Record<string, string>>({});
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState('');
  const [openName, setOpenName] = useState<string | null>(null);
  const [installTarget, setInstallTarget] = useState<{ name?: string; state?: string } | null>(null);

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
    ? (applets ?? []).map((a) => ({ name: a.name, state: a.state, ram: a.ram, refs: a.refs }))
    : Object.entries(reportedApps ?? {}).map(([name, state]) => ({ name, state: String(state), ram: null, refs: null }));

  const running = rows.filter((r) => r.state === 'running');
  const ramTotal = running.reduce((sum, r) => sum + (r.ram ?? 0), 0);

  const act = async (name: string, action: 'start' | 'stop' | 'restart') => {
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

  const stopBlock = (r: Row): string => {
    if (r.name === 'iot') return t('applets.stopBlockedIot');
    if ((r.refs ?? 0) > 0) return t('applets.stopBlockedRefs', { n: r.refs ?? 0 });
    return '';
  };

  const recordVersion = useCallback((name: string, version?: string) => {
    if (!version) return;
    setVersions((cur) => (cur[name] === version ? cur : { ...cur, [name]: version }));
  }, []);

  return (
    <div className="panel">
      <div className="d-flex flex-wrap align-items-center justify-content-between gap-2 mb-3">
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

        <div className="d-flex flex-wrap align-items-center gap-3 small">
          <span>{t('applets.summary', { running: running.length, total: rows.length })}</span>
          <span className="mono">{t('applets.ram', { kb: (ramTotal / 1024).toFixed(1) })}</span>
          {actionsEnabled && subView === 'list' && (
            <div className="d-flex gap-2">
              <button
                type="button"
                className="btn btn-primary btn-sm"
                disabled={!!busy || !!installTarget}
                onClick={() => setInstallTarget({})}
              >
                {t('applets.installBtn')}
              </button>
              <button
                type="button"
                className="btn btn-outline-secondary btn-sm"
                disabled={loading || !!installTarget}
                onClick={() => void loadList()}
              >
                {t('common.refresh')}
              </button>
            </div>
          )}
        </div>
      </div>

      {!actionsEnabled && <p className="small muted mb-2">{online ? t('applets.viewerReadOnly') : t('applets.offlineReadOnly')}</p>}

      {subView === 'console' ? (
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
                    <th>{t('applets.colVersion')}</th>
                    <th>{t('applets.colState')}</th>
                    <th>{t('applets.colRam')}</th>
                    <th>{t('applets.colRefs')}</th>
                    <th></th>
                  </tr>
                </thead>
                <tbody>
                  {rows.map((r) => {
                    const isRunning = r.state === 'running';
                    const stopReason = stopBlock(r);
                    const locked = !actionsEnabled || !!busy || !!installTarget;
                    const stopDisabled = locked || !isRunning || !!stopReason;
                    return (
                      <tr key={r.name}>
                        <td className="mono">{r.name}</td>
                        <td className="mono small muted">{versions[r.name] ?? '—'}</td>
                        <td>
                          <span className={stateBadgeClass(r.state)}>{r.state}</span>
                        </td>
                        <td className="mono">{r.ram === null ? '—' : formatBytes(r.ram)}</td>
                        <td className="mono">{r.refs ?? '—'}</td>
                        <td>
                          <div className="d-flex flex-wrap justify-content-end gap-1">
                            <button
                              type="button"
                              className="btn btn-sm btn-outline-secondary"
                              disabled={locked}
                              onClick={() => setOpenName(r.name)}
                            >
                              {t('applets.details')}
                            </button>
                            {r.name !== 'iot' && (
                              <button
                                type="button"
                                className="btn btn-sm btn-outline-secondary"
                                disabled={locked}
                                onClick={() => setInstallTarget({ name: r.name, state: r.state })}
                              >
                                {t('applets.update')}
                              </button>
                            )}
                            <button
                              type="button"
                              className="btn btn-sm btn-outline-success"
                              disabled={locked || isRunning}
                              onClick={() => void act(r.name, 'start')}
                            >
                              {busy === `${r.name}:start` ? '…' : t('applets.start')}
                            </button>
                            <span className="d-inline-block" title={stopReason || undefined}>
                              <button
                                type="button"
                                className="btn btn-sm btn-outline-danger"
                                disabled={stopDisabled}
                                onClick={() => void act(r.name, 'stop')}
                              >
                                {busy === `${r.name}:stop` ? '…' : t('applets.stop')}
                              </button>
                            </span>
                            {/* restart = stop + start on the device, so the same stop guards apply */}
                            <span className="d-inline-block" title={stopReason || undefined}>
                              <button
                                type="button"
                                className="btn btn-sm btn-outline-primary"
                                disabled={locked || !isRunning || !!stopReason}
                                onClick={() => void act(r.name, 'restart')}
                              >
                                {busy === `${r.name}:restart` ? '…' : t('applets.restart')}
                              </button>
                            </span>
                          </div>
                        </td>
                      </tr>
                    );
                  })}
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
          canEdit={actionsEnabled}
          state={rows.find((r) => r.name === openName)?.state ?? 'stopped'}
          onVersion={(v) => recordVersion(openName, v)}
          onOpenApplet={setOpenName}
          onChanged={loadList}
          onClose={() => setOpenName(null)}
        />
      )}

      {installTarget && (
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
  canEdit,
  state,
  onVersion,
  onOpenApplet,
  onChanged,
  onClose,
}: {
  deviceId: number;
  name: string;
  canEdit: boolean;
  state: string;
  onVersion: (version?: string) => void;
  onOpenApplet: (name: string) => void;
  onChanged: () => Promise<void>;
  onClose: () => void;
}) {
  const t = useT();
  const toast = useToast();
  const [info, setInfo] = useState<AppletInfo | null>(null);
  const [values, setValues] = useState<Record<string, unknown>>({});
  const [autostart, setAutostart] = useState<boolean | undefined>(undefined);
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
        onVersion(data.manifest?.version);
        // Spec: show config ?? default for every declared property.
        const initial: Record<string, unknown> = {};
        for (const p of data.manifest?.properties ?? []) {
          initial[p.key] = data.config?.[p.key] ?? p.default;
        }
        setValues(initial);

        // Best-effort fetch of autostart flag (works with both current map and target object response).
        try {
          const cfgRes = await appletRpc<unknown>(deviceId, 'applet-config', { name, action: 'get' });
          if (!cancelled) {
            setAutostart(parseAutostart(cfgRes.data, name));
          }
        } catch {
          /* applet-config is optional on older firmware */
        }
      } catch (e) {
        if (!cancelled) setError(errorMsg(e));
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [deviceId, name, onVersion]);

  const properties = info?.manifest?.properties ?? [];
  const removable = state !== 'running';
  const hasEditable = properties.length > 0 || autostart !== undefined;

  const save = async () => {
    setBusy(true);
    try {
      const params: Record<string, unknown> = { name, action: 'set' };
      if (autostart !== undefined) params.autostart = autostart;
      if (properties.length > 0) {
        const config: Record<string, unknown> = {};
        for (const p of properties) {
          const v = values[p.key];
          if (v !== undefined && v !== null && v !== '') config[p.key] = v;
        }
        params.config = config;
      }
      await appletRpc(deviceId, 'applet-config', params);
      toast.success(t('applets.saved'));
      await onChanged();
    } catch (e) {
      toast.error(errorMsg(e));
    } finally {
      setBusy(false);
    }
  };

  const remove = async () => {
    if (!window.confirm(t('applets.confirmRemove', { name }))) return;
    setBusy(true);
    try {
      await appletRpc(deviceId, 'applet', { action: 'remove', name });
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
            </h5>
            <button type="button" className="btn-close" aria-label={t('common.close')} onClick={onClose} />
          </div>
          <div className="modal-body">
            {error && <div className="alert alert-danger py-2 small">{error}</div>}
            {!info && !error && <p className="muted small">{t('common.loading')}</p>}
            {info && (
              <>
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
                  {autostart !== undefined && (
                    <div className="col-md-4">
                      <div className="muted mb-1">{t('applets.autostart')}</div>
                      <div className="form-check form-switch">
                        <input
                          id="applet-autostart-toggle"
                          className="form-check-input"
                          type="checkbox"
                          role="switch"
                          checked={autostart}
                          disabled={!canEdit || busy}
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
                        disabled={!canEdit || busy}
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
                  {t('applets.remove')}
                </button>
              </span>
            </span>
            <div className="d-flex gap-2">
              <button type="button" className="btn btn-secondary" onClick={onClose}>{t('common.close')}</button>
              {hasEditable && (
                <button type="button" className="btn btn-primary" disabled={!canEdit || busy || !info} onClick={() => void save()}>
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
