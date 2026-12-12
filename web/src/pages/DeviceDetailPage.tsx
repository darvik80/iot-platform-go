import { useCallback, useMemo, useState } from 'react';
import { Link, useNavigate, useParams } from 'react-router-dom';
import { api } from '../api/client';
import { useLiveReload } from '../api/live';
import type { WSMessage } from '../api/ws';
import { dialectOf } from '../dialects';
import { AttrForm } from '../components/AttrForm';
import { ConfirmModal } from '../components/ConfirmModal';
import { CredsModal } from '../components/CredsModal';
import { MetricCards } from '../components/MetricCards';
import { RpcConsole } from '../components/RpcConsole';
import { SeverityBadge, StatusBadge } from '../components/StatusBadge';
import { DevicePlugins } from '../components/DevicePlugins';
import { DeviceApplets } from '../components/DeviceApplets';
import { errorMsg, useToast } from '../components/Toast';
import { formatOtaProgress } from '../utils/format';
import { useT } from '../i18n/I18nContext';
import { useAuth } from '../auth/AuthContext';
import type { DeviceCredentials, DeviceDetail, Firmware, OTAJob } from '../types';

type DetailTab = 'overview' | 'applets';

const LIVE_EVENTS = ['device.status', 'event', 'telemetry', 'mqtt', 'ota.progress'];

export function DeviceDetailPage() {
  const { id } = useParams();
  const navigate = useNavigate();
  const toast = useToast();
  const t = useT();
  const { activeMembership, settings } = useAuth();
  const [detail, setDetail] = useState<DeviceDetail | null>(null);
  const [creds, setCreds] = useState<DeviceCredentials | null>(null);
  const [error, setError] = useState('');
  const [firmwares, setFirmwares] = useState<Firmware[]>([]);
  const [otaJobs, setOtaJobs] = useState<OTAJob[]>([]);
  const [otaFw, setOtaFw] = useState('');
  const [otaBusy, setOtaBusy] = useState(false);
  const [tab, setTab] = useState<DetailTab>('overview');
  const [confirmAction, setConfirmAction] = useState<'rotateToken' | 'deleteDevice' | null>(null);
  const [rotateDtlsPsk, setRotateDtlsPsk] = useState(false);
  const [editingTags, setEditingTags] = useState(false);
  const [newTag, setNewTag] = useState('');

  const load = useCallback(async () => {
    if (!id) return;
    try {
      const detail = await api<DeviceDetail>(`/devices/${id}`);
      setDetail(detail);
      setError('');
      try {
        const [fws, jobs] = await Promise.all([
          api<Firmware[]>(`/ota/firmwares?product_id=${encodeURIComponent(detail.device.product_id)}`),
          api<OTAJob[]>(`/ota/jobs?device_id=${id}`),
        ]);
        setFirmwares(fws);
        setOtaJobs(jobs);
        setOtaFw((prev) => prev || (fws[0] ? String(fws[0].id) : ''));
      } catch {
        /* OTA panel is optional */
      }
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  }, [id]);

  // One event per telemetry sample of every device in the account arrives here, and
  // each refetch is three queries. Filtering to this device and batching the burst is
  // what keeps an open detail page from saturating the database.
  const liveIdentity = useMemo(() => {
    const dev = detail?.device;
    if (!dev) return null;
    return new Set([String(dev.id), dev.device_id, `${dev.product_id}.${dev.device_id}`]);
  }, [detail]);

  // The platform names the device differently per event: telemetry and ota.progress
  // put the numeric key in device_id, device.status in id, events in device_pk, and
  // the broker feed only carries the dialect username.
  const isThisDevice = useCallback(
    (msg: WSMessage) => {
      if (!liveIdentity) return true;
      const data = msg.data as Record<string, unknown> | undefined;
      if (!data) return false;
      return ['device_pk', 'id', 'device_id', 'device', 'username'].some((key) => liveIdentity.has(String(data[key])));
    },
    [liveIdentity],
  );

  useLiveReload(load, LIVE_EVENTS, 15000, 3000, true, isThisDevice);

  const saveTags = async (tags: string[]) => {
    try {
      await api(`/devices/${d.id}`, {
        method: 'PUT',
        body: JSON.stringify({ name: d.name, description: d.description || '', tags }),
      });
      await load();
    } catch (err) {
      toast.error(errorMsg(err));
    }
  };

  const addTag = () => {
    const tag = newTag.trim();
    if (tag && !(d.tags || []).includes(tag)) {
      void saveTags([...(d.tags || []), tag]);
    }
    setNewTag('');
  };

  const removeTag = (tag: string) => {
    void saveTags((d.tags || []).filter((t) => t !== tag));
  };

  if (!detail && !error) return <p className="muted">Loading…</p>;
  if (error && !detail) return <div className="alert alert-danger">{error}</div>;
  if (!detail) return null;

  const d = detail.device;
  const c = detail.connection;
  const connDialect = dialectOf(c.topic_style);
  const devDialect = dialectOf(d.topic_style);
  // Applets tab appears only when the device reports the "applets" feature (spec §2).
  const features = detail.reported?.features;
  const appletsSupported = Array.isArray(features) && features.includes('applets');
  const canWrite = activeMembership?.role === 'admin' || activeMembership?.role === 'operator';
  const currentTab: DetailTab = tab === 'applets' && !appletsSupported ? 'overview' : tab;

  return (
    <div>
      <div className="d-flex flex-wrap align-items-center gap-2 mb-3">
        <button type="button" className="btn btn-outline-secondary btn-sm flex-shrink-0" onClick={() => navigate('/devices')}>
          ← {t('devices.title')}
        </button>
        <h1 className="h4 mb-0" style={{ minWidth: 0 }}>
          {d.product_id} / {d.device_id} <StatusBadge status={d.status} />
        </h1>
        <div className="d-flex flex-wrap align-items-center gap-1 ms-2">
          {(d.tags || []).map((tag) => (
            <span key={tag} className="badge text-bg-secondary d-inline-flex align-items-center gap-1">
              {tag}
              {editingTags && (
                <button type="button" className="btn-close btn-close-white" style={{ fontSize: '0.6rem' }} onClick={() => removeTag(tag)} aria-label={`Remove ${tag}`} />
              )}
            </span>
          ))}
          {editingTags ? (
            <div className="input-group input-group-sm" style={{ width: 'auto' }}>
              <input
                type="text"
                className="form-control"
                placeholder={t('device.addTag')}
                value={newTag}
                onChange={(e) => setNewTag(e.target.value)}
                onKeyDown={(e) => { if (e.key === 'Enter') { e.preventDefault(); addTag(); } }}
                style={{ width: 120 }}
              />
              <button type="button" className="btn btn-outline-secondary" onClick={addTag}>{t('common.add')}</button>
              <button type="button" className="btn btn-outline-secondary" onClick={() => { setEditingTags(false); setNewTag(''); }}>✕</button>
            </div>
          ) : (
            <button type="button" className="btn btn-outline-secondary btn-sm" onClick={() => setEditingTags(true)}>
              {t('device.editTags')}
            </button>
          )}
        </div>
        {detail.product?.id ? (
          <Link className="muted small ms-auto flex-shrink-0" to={`/products/${detail.product.id}`}>
            {t('device.editProductSchema')}
          </Link>
        ) : null}
      </div>

      {/* Tab navigation */}
      <ul className="nav nav-tabs mb-3">
        <li className="nav-item">
          <button className={`nav-link${currentTab === 'overview' ? ' active' : ''}`} onClick={() => setTab('overview')}>
            {t('device.overview')}
          </button>
        </li>
        {appletsSupported && (
          <li className="nav-item">
            <button className={`nav-link${currentTab === 'applets' ? ' active' : ''}`} onClick={() => setTab('applets')}>
              {t('device.applets')}
            </button>
          </li>
        )}
      </ul>

      {currentTab === 'applets' && (
        <DeviceApplets
          deviceId={d.id}
          online={d.status === 'online'}
          reported={detail.reported ?? undefined}
          lastSeenAt={d.last_seen_at}
          canWrite={canWrite}
        />
      )}

      {currentTab === 'overview' && (<>
      <div className="row g-3">
        <div className="col-lg-6">
          <div className="panel">
            <h2 className="h6 text-uppercase muted">{t('device.connection')}</h2>
            <div className="table-responsive">
            <table className="table table-sm table-borderless mb-0 small">
              <tbody>
                <tr>
                  <td className="muted text-nowrap ps-0" style={{ width: 92 }}>Session</td>
                  <td className="pe-0">
                    {!c.mqtt_session && !c.coap_session && <span className="muted">not connected</span>}
                    {c.mqtt_session && (
                      <div className="d-flex flex-wrap align-items-center gap-2">
                        <span className="badge badge-online">MQTT</span>
                        <span className="mono">{c.mqtt_session.remote || '?'}</span>
                        {c.mqtt_session.subscriptions?.length ? (
                          <span className="muted mono text-truncate" style={{ maxWidth: 220 }} title={c.mqtt_session.subscriptions.join(', ')}>
                            {c.mqtt_session.subscriptions.join(', ')}
                          </span>
                        ) : null}
                      </div>
                    )}
                    {c.coap_session && (
                      <div className="d-flex flex-wrap align-items-center gap-2 mt-1">
                        <span className="badge badge-online">CoAP</span>
                        <span className="mono">{c.coap_session.remote || '?'}</span>
                      </div>
                    )}
                  </td>
                </tr>
                <tr>
                  <td className="muted text-nowrap ps-0">Identity</td>
                  <td className="mono pe-0">
                    {connDialect.credential === 'token'
                      ? `${c.token_prefix}… (${t('devices.usernameToken')})`
                      : c.username || c.client_id}
                    {connDialect.credential === 'native' && c.token_prefix ? (
                      <span className="muted ms-2">token: {c.token_prefix}…</span>
                    ) : null}
                  </td>
                </tr>
                <tr>
                  <td colSpan={2} className="ps-0 pe-0">
                    <Link to="/settings">{t('device.connectionSettings')}</Link>
                  </td>
                </tr>
              </tbody>
            </table>
            </div>
            <div className="d-flex flex-wrap gap-2 mt-3">
              <button
                type="button"
                className="btn btn-primary btn-sm"
                onClick={() => {
                  setRotateDtlsPsk(false);
                  setConfirmAction('rotateToken');
                }}
              >
                {devDialect.credential === 'secret' ? t('device.rotateSecret') : t('device.rotateToken')}
              </button>
              <button
                type="button"
                className="btn btn-danger btn-sm"
                onClick={() => setConfirmAction('deleteDevice')}
              >
                {t('device.deleteDevice')}
              </button>
            </div>
          </div>
        </div>
      </div>

      <div className="row g-3 mt-1">
        <div className="col-lg-6">
          <div className="panel">
            <h2 className="h6 text-uppercase muted">{t('device.metrics')}</h2>
            <MetricCards latest={detail.latest_telemetry} product={detail.product} />
          </div>
        </div>
      </div>

      <AttrForm
        product={detail.product}
        reported={detail.reported}
        desired={detail.desired}
        onSave={async (attrs) => {
          await api(`/devices/${d.id}/attributes/desired`, { method: 'PATCH', body: JSON.stringify(attrs) });
          await load();
        }}
      />

      <div className="panel">
        <h2 className="h6 text-uppercase muted">OTA</h2>
        <div className="d-flex flex-wrap align-items-center gap-3 mb-2">
          <div className="small">
            firmware: <span className="mono">{d.fw_version || '—'}</span>
          </div>
          <div className="form-check mb-0">
            <input
              className="form-check-input"
              type="checkbox"
              id="dev-auto-ota"
              checked={d.auto_ota !== false}
              onChange={async (e) => {
                try {
                  await api(`/devices/${d.id}`, {
                    method: 'PUT',
                    body: JSON.stringify({ name: d.name, description: d.description || '', auto_ota: e.target.checked }),
                  });
                  await load();
                } catch (err) {
                  toast.error(errorMsg(err));
                }
              }}
            />
            <label className="form-check-label small" htmlFor="dev-auto-ota">
              {t('device.autoOta')}
            </label>
          </div>
          <div className="form-check mb-0">
            <input
              className="form-check-input"
              type="checkbox"
              id="dev-collect-logs"
              checked={!!d.collect_logs}
              onChange={async (e) => {
                try {
                  await api(`/devices/${d.id}`, {
                    method: 'PUT',
                    body: JSON.stringify({ name: d.name, description: d.description || '', collect_logs: e.target.checked }),
                  });
                  await load();
                } catch (err) {
                  toast.error(errorMsg(err));
                }
              }}
            />
            <label className="form-check-label small" htmlFor="dev-collect-logs">
              {t('device.collectLogs')}
            </label>
          </div>
          {d.collect_logs && (
            <select
              className="form-select form-select-sm"
              style={{ width: 'auto' }}
              value={d.log_level || ''}
              onChange={async (e) => {
                try {
                  await api(`/devices/${d.id}`, {
                    method: 'PUT',
                    body: JSON.stringify({ name: d.name, description: d.description || '', log_level: e.target.value }),
                  });
                  await load();
                } catch (err) {
                  toast.error(errorMsg(err));
                }
              }}
            >
              <option value="">{t('device.logLevelDefault')}</option>
              {['trace', 'debug', 'info', 'warn', 'crit'].map((lvl) => (
                <option key={lvl} value={lvl}>
                  {lvl}
                </option>
              ))}
            </select>
          )}
        </div>
        <div className="row g-2 align-items-end mb-2">
          <div className="col-md-6">
            <label className="form-label small muted mb-0">{t('device.firmware')}</label>
            <select className="form-select form-select-sm" value={otaFw} onChange={(e) => setOtaFw(e.target.value)}>
              {firmwares.map((f) => (
                <option key={f.id} value={f.id}>
                  {f.module}:{f.version}
                </option>
              ))}
            </select>
          </div>
          <div className="col-md-6 d-flex gap-2">
            <button
              type="button"
              className="btn btn-primary btn-sm"
              disabled={otaBusy || !otaFw || d.status !== 'online'}
              onClick={async () => {
                setOtaBusy(true);
                try {
                  await api(`/devices/${d.id}/ota`, { method: 'POST', body: JSON.stringify({ firmware_id: Number(otaFw) }) });
                  await load();
                } catch (err) {
                  toast.error(errorMsg(err));
                } finally {
                  setOtaBusy(false);
                }
              }}
            >
              {t('device.notifyThisDevice')}
            </button>
            <button
              type="button"
              className="btn btn-outline-secondary btn-sm"
              disabled={otaBusy}
              onClick={async () => {
                setOtaBusy(true);
                try {
                  await api(`/devices/${d.id}/ota/cancel`, { method: 'POST', body: JSON.stringify({ reason: 'cancelled from device page' }) });
                  await load();
                } catch (err) {
                  toast.error(errorMsg(err));
                } finally {
                  setOtaBusy(false);
                }
              }}
            >
              {t('common.cancel')}
            </button>
          </div>
        </div>
        {d.status !== 'online' && <p className="small muted mb-2">{t('device.deviceOffline')}</p>}
        {!!otaJobs.length && (
          <div className="table-responsive">
            <table className="table table-sm mb-0">
              <thead>
                <tr>
                  <th>{t('common.time')}</th>
                  <th>{t('common.version')}</th>
                  <th>{t('common.status')}</th>
                  <th>{t('ota.progress')}</th>
                </tr>
              </thead>
              <tbody>
                {otaJobs.slice(0, 8).map((j) => (
                  <tr key={j.id}>
                    <td className="mono small">{new Date(j.created_at).toLocaleString()}</td>
                    <td className="mono">{j.firmware_version}</td>
                    <td>{j.status}</td>
                    <td className="small">{formatOtaProgress(j)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>

      <DevicePlugins deviceId={d.id} online={d.status === 'online'} />

      <div className="panel">
        <h2 className="h6 text-uppercase muted">RPC</h2>
        <RpcConsole product={detail.product} deviceId={d.id} online={d.status === 'online'} />
      </div>

      <div className="panel">
        <h2 className="h6 text-uppercase muted">{t('device.recentEvents')}</h2>
        <div className="table-responsive">
          <table className="table table-sm">
            <thead>
              <tr>
                <th>{t('common.time')}</th>
                <th>{t('overview.severity')}</th>
                <th>{t('overview.code')}</th>
                <th>{t('common.message')}</th>
              </tr>
            </thead>
            <tbody>
              {(detail.recent_events || []).map((e, i) => (
                <tr key={i}>
                  <td className="mono">{new Date(e.ts).toLocaleString()}</td>
                  <td>
                    <SeverityBadge value={e.severity} />
                  </td>
                  <td className="mono">{e.code}</td>
                  <td>{e.message || ''}</td>
                </tr>
              ))}
              {!(detail.recent_events || []).length && (
                <tr>
                  <td colSpan={4} className="muted">
                    {t('overview.noEvents')}
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
      </div>
      </>)}

      {creds && <CredsModal creds={creds} onClose={() => setCreds(null)} />}

      {confirmAction === 'rotateToken' && (
        <ConfirmModal
          message={devDialect.credential === 'secret' ? t('device.rotateSecretConfirm') : t('device.rotateTokenConfirm')}
          danger={false}
          extra={
            settings?.coap_dtls_port && !d.dtls_psk_enabled ? (
              <div className="form-check mt-3">
                <input
                  id="rotate-dtls-psk"
                  className="form-check-input"
                  type="checkbox"
                  checked={rotateDtlsPsk}
                  onChange={(e) => setRotateDtlsPsk(e.target.checked)}
                />
                <label htmlFor="rotate-dtls-psk" className="form-check-label small">
                  {t('device.rotateDtlsPsk')}
                </label>
              </div>
            ) : null
          }
          onConfirm={async () => {
            setConfirmAction(null);
            try {
              setCreds(
                await api<DeviceCredentials>(`/devices/${d.id}/token/rotate`, {
                  method: 'POST',
                  body: JSON.stringify({ dtls_psk: rotateDtlsPsk }),
                }),
              );
            } catch (e) {
              toast.error(errorMsg(e));
            }
          }}
          onCancel={() => setConfirmAction(null)}
        />
      )}

      {confirmAction === 'deleteDevice' && (
        <ConfirmModal
          message={t('device.deleteConfirm')}
          danger
          onConfirm={async () => {
            setConfirmAction(null);
            try {
              await api(`/devices/${d.id}`, { method: 'DELETE' });
              navigate('/devices');
            } catch (e) {
              toast.error(errorMsg(e));
            }
          }}
          onCancel={() => setConfirmAction(null)}
        />
      )}
    </div>
  );
}
