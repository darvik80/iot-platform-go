import { useCallback, useEffect, useMemo, useState, type ReactNode } from 'react';
import { useAuth } from '../auth/AuthContext';
import { useT } from '../i18n/I18nContext';
import type { PluginFormField } from '../types';
import { formatBytes } from '../utils/format';
import { PluginForm } from './PluginForm';
import { errorMsg, useToast } from './Toast';
import { AppletConsole } from './applets/AppletConsole';
import { AppletInstallModal } from './applets/AppletInstallModal';
import { AppletSourceEditor } from './applets/AppletSourceEditor';
import { appletRpc, parseAutostart } from './applets/protocol';
import {
  appletPropertiesToFormFields,
  configFits,
  configSetRequest,
  detectAppletProtocol,
  EMBED_CONFIG_MAX_BYTES,
  findSourceEditorPanel,
  initialAppletConfig,
  normalizeAppletState,
  normalizeReportedApps,
  STM32_CONFIG_MAX_BYTES,
  stm32ConfigSupported,
  transportState,
} from './applets/codec';

// Dynamic applets on the device. Console, install, list/start/stop and details are
// the same for every firmware. Protocol (stm32 vs embed) only changes which RPC
// shape carries config/autostart; optional chrome (transport switch, create/destroy)
// appears when the device reports those capabilities.

type AppletListItem = {
  name: string;
  state: string;
  ram: number;
  refs: number;
  kind?: string;
  version?: string;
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
  dependsOn?: string;
  softDepends?: string[];
  properties?: unknown[];
  ui?: unknown;
};

type AppletInfo = {
  name: string;
  kind?: string;
  state: string;
  ram: number;
  refs: number;
  dependsOn?: string;
  softDepends?: string[];
  manifest?: AppletManifest;
  config?: Record<string, unknown>;
};

function resolveDependsOn(info: AppletInfo): string | undefined {
  for (const raw of [info.dependsOn, info.manifest?.dependsOn]) {
    const v = typeof raw === 'string' ? raw.trim() : '';
    if (v) return v;
  }
  return undefined;
}

function resolveSoftDepends(info: AppletInfo): string[] {
  const pick = (raw: unknown): string[] =>
    Array.isArray(raw)
      ? raw.filter((d): d is string => typeof d === 'string' && !!d.trim()).map((d) => d.trim())
      : [];
  const top = pick(info.softDepends);
  if (top.length) return top;
  return pick(info.manifest?.softDepends);
}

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
    ? (applets ?? []).map((a) => ({
        name: a.name,
        state: normalizeAppletState(a.state),
        ram: a.ram,
        refs: a.refs,
        kind: a.kind,
        version: a.version,
      }))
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

  // Stop/restart guards are capability-based, not firmware-family-based.
  const stopBlock = (r: Row): string => {
    if (activeTransport && r.name === activeTransport) return t('applets.stopBlockedTransport');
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
    const locked = !actionsEnabled || !!busy || !!installTarget;
    const isRunning = r.state === 'running';
    const stopReason = stopBlock(r);
    const stopDisabled = locked || !isRunning || !!stopReason;
    const restartDisabled = locked || !isRunning || !!stopReason;
    const isBuiltin = r.kind === 'builtin';
    const isTransport = !!activeTransport && (r.name === activeTransport || transport.available.includes(r.name));
    const btn = (cls: string, disabled: boolean, onClick: () => void, label: string, key: string) => (
      <button key={key} type="button" className={`btn btn-sm ${cls}`} disabled={disabled} onClick={onClick}>
        {label}
      </button>
    );

    const buttons: ReactNode[] = [];
    buttons.push(btn('btn-outline-secondary', !actionsEnabled || !!busy, () => setOpenName(r.name), t('applets.details'), 'details'));

    // Transport applets are switched with transport.set, never stopped or started directly.
    if (isTransport) return buttons;

    if (r.state === 'missing') {
      if (isBuiltin) buttons.push(btn('btn-outline-success', locked, () => void runAction(r.name, 'create'), t('applets.create'), 'create'));
      return buttons;
    }

    if (!isRunning) {
      if (r.name !== 'iot') {
        buttons.push(btn('btn-outline-secondary', locked, () => setInstallTarget({ name: r.name, state: r.state }), t('applets.update'), 'update'));
      }
      buttons.push(btn('btn-outline-success', locked, () => void runAction(r.name, 'start'), busy === `${r.name}:start` ? '…' : t('applets.start'), 'start'));
      if (isBuiltin) {
        buttons.push(btn('btn-outline-danger', locked, () => void runAction(r.name, 'destroy'), t('applets.destroy'), 'destroy'));
      }
      return buttons;
    }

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
    return buttons;
  };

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

      {!actionsEnabled && (
        <p className="small muted mb-2">
          {online ? t('applets.viewerReadOnly') : `${t('applets.offlineReadOnly')} ${t('applets.lastSeen', { time: lastSeenText })}`}
        </p>
      )}

      {transport.available.length > 0 && (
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
                    <th>{t('applets.colKind')}</th>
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
                      <td>
                        {r.kind ? <span className="badge text-bg-light text-dark">{r.kind}</span> : <span className="muted">—</span>}
                      </td>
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
  const platformTz = useAuth().settings?.timezone || 'UTC';
  const [info, setInfo] = useState<AppletInfo | null>(null);
  const [values, setValues] = useState<Record<string, unknown>>({});
  const [autostart, setAutostart] = useState<boolean | undefined>(undefined);
  // undefined while loading; false when applet-config cannot store config (older STM32).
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
        // Spec: config ?? default (including nested object field defaults).
        setValues(initialAppletConfig(data.manifest?.properties, data.config));

        // Prefer applet-config when the firmware has it (autostart + STM32 config slot).
        // Embed may reject the method; then config is saved via applet/config-set only.
        try {
          const cfgRes = await appletRpc<unknown>(deviceId, 'applet-config', { name, action: 'get' });
          if (!cancelled) {
            setAutostart(parseAutostart(cfgRes.data, name));
            setConfigSupported(stm32ConfigSupported(cfgRes.data));
          }
        } catch {
          if (!cancelled && protocol === 'stm32') setConfigSupported(false);
        }
      } catch (e) {
        if (!cancelled) setError(errorMsg(e));
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [deviceId, name, protocol]);

  const kind = info?.manifest?.kind ?? info?.kind;
  const dependsOn = info ? resolveDependsOn(info) : undefined;
  const softDepends = info ? resolveSoftDepends(info) : [];
  const formFields = useMemo(
    () => appletPropertiesToFormFields(info?.manifest?.properties) as PluginFormField[],
    [info?.manifest?.properties],
  );
  const editorPanel = useMemo(() => findSourceEditorPanel(info?.manifest), [info?.manifest]);
  const removable = state !== 'running';
  const removeAction = kind === 'builtin' ? 'destroy' : 'remove';
  const hasEditable = formFields.length > 0 || autostart !== undefined;
  const depChip = (name: string, cls: string) => (
    <button key={name} type="button" className={`badge border-0 mono ${cls}`} onClick={() => onOpenApplet(name)}>
      {name}
    </button>
  );
  // Older STM32 without a config object on get: show values, but do not allow edits.
  // Embed saves via applet/config-set and does not depend on applet-config.
  const configLocked = protocol === 'stm32' && configSupported !== true;
  const configMax = protocol === 'embed' ? EMBED_CONFIG_MAX_BYTES : STM32_CONFIG_MAX_BYTES;

  const save = async () => {
    setBusy(true);
    try {
      // Keep empty strings (timezone "" = platform/local); drop only nullish.
      const config: Record<string, unknown> = {};
      for (const f of formFields) {
        const v = values[f.key];
        if (v !== undefined && v !== null) config[f.key] = v;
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
              {kind && <span className="badge text-bg-light text-dark ms-2">{kind}</span>}
            </h5>
            <button type="button" className="btn-close" aria-label={t('common.close')} onClick={onClose} />
          </div>
          <div className="modal-body">
            {error && <div className="alert alert-danger py-2 small">{error}</div>}
            {!info && !error && <p className="muted small">{t('common.loading')}</p>}
            {info && (
              <>
                {configLocked && (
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
                    <div className="muted mb-1">{t('applets.dependsOn')}</div>
                    <div className="d-flex flex-wrap gap-1">
                      {dependsOn ? depChip(dependsOn, 'text-bg-warning text-dark') : <span className="muted">—</span>}
                    </div>
                  </div>
                  <div className="col-md-4">
                    <div className="muted mb-1">{t('applets.softDepends')}</div>
                    <div className="d-flex flex-wrap gap-1">
                      {softDepends.length
                        ? softDepends.map((d) => depChip(d, 'text-bg-info'))
                        : <span className="muted">—</span>}
                    </div>
                  </div>
                  <div className="col-md-4">
                    <div className="muted mb-1">{t('applets.colRefs')}</div>
                    <span className="mono">{info.refs ?? 0}</span>
                  </div>
                  {info.manifest?.lang && (
                    <div className="col-md-4">
                      <div className="muted mb-1">{t('applets.lang')}</div>
                      <span className="mono">
                        {info.manifest.lang}
                        {info.manifest.abi !== undefined ? ` · ABI ${info.manifest.abi}` : ''}
                      </span>
                    </div>
                  )}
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
                {!formFields.length && <p className="small muted mb-0">{t('applets.noProperties')}</p>}
                {!!formFields.length && (
                  <fieldset disabled={!canEdit || busy || configLocked} className="border-0 p-0 m-0">
                    <PluginForm
                      fields={formFields}
                      value={values}
                      onChange={setValues}
                      root={values}
                      platformTz={platformTz}
                      idPrefix={`applet-${name}`}
                    />
                  </fieldset>
                )}

                {editorPanel && (
                  <AppletSourceEditor
                    deviceId={deviceId}
                    appletName={name}
                    panel={editorPanel}
                    canEdit={canEdit && !busy}
                  />
                )}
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
