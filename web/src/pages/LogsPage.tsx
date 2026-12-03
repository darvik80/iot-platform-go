import { useCallback, useEffect, useState } from 'react';
import { Link } from 'react-router-dom';
import { api } from '../api/client';
import { platformWS } from '../api/ws';
import { SeverityBadge } from '../components/StatusBadge';
import { useT } from '../i18n/I18nContext';
import type { Device, LogRow } from '../types';

type AutoRefreshMode = 'off' | '5' | '30' | 'custom';

export function LogsPage() {
  const t = useT();
  const [logs, setLogs] = useState<LogRow[]>([]);
  const [devices, setDevices] = useState<Device[]>([]);
  const [devicePK, setDevicePK] = useState('');
  const [level, setLevel] = useState('');
  const [limit, setLimit] = useState('200');
  const [error, setError] = useState('');
  const [refreshing, setRefreshing] = useState(false);
  const [autoRefresh, setAutoRefresh] = useState<AutoRefreshMode>('off');
  const [customSec, setCustomSec] = useState('10');

  const load = useCallback(async () => {
    setRefreshing(true);
    try {
      const q = new URLSearchParams({ limit });
      if (level) q.set('level', level);
      if (devicePK) q.set('device_id', devicePK);
      const [list, devs] = await Promise.all([api<LogRow[]>(`/logs?${q}`), api<Device[]>('/devices')]);
      setLogs(list || []);
      setDevices(devs || []);
      setError('');
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setRefreshing(false);
    }
  }, [devicePK, level, limit]);

  useEffect(() => {
    void load();
    return platformWS.subscribe((msg) => {
      if (msg.event === 'log' || msg.event === 'device.status') void load();
    });
  }, [load]);

  useEffect(() => {
    if (autoRefresh === 'off') return;
    const sec = autoRefresh === 'custom' ? Math.max(1, Number.parseInt(customSec, 10) || 0) : Number(autoRefresh);
    if (!Number.isFinite(sec) || sec < 1) return;
    const timer = window.setInterval(() => {
      void load();
    }, sec * 1000);
    return () => window.clearInterval(timer);
  }, [autoRefresh, customSec, load]);

  return (
    <div>
      <h1 className="h3 mb-3">{t('logs.title')}</h1>
      <p className="muted small mb-3">
        {t('logs.description')}
      </p>
      {error && <div className="alert alert-danger py-2">{error}</div>}
      <div className="d-flex flex-wrap gap-2 mb-3">
        <select className="form-select form-select-sm" style={{ maxWidth: 220 }} value={devicePK} onChange={(e) => setDevicePK(e.target.value)}>
          <option value="">{t('logs.allDevices')}</option>
          {devices.map((d) => (
            <option key={d.id} value={d.id}>
              {d.product_id}.{d.device_id}
            </option>
          ))}
        </select>
        <select className="form-select form-select-sm" style={{ maxWidth: 160 }} value={level} onChange={(e) => setLevel(e.target.value)}>
          <option value="">{t('logs.allLevels')}</option>
          {['trace', 'debug', 'info', 'warn', 'error', 'crit'].map((s) => (
            <option key={s} value={s}>
              {s}
            </option>
          ))}
        </select>
        <select className="form-select form-select-sm" style={{ width: 'auto' }} value={limit} onChange={(e) => setLimit(e.target.value)}>
          {['200', '500', '1000'].map((n) => (
            <option key={n} value={n}>
              {n}
            </option>
          ))}
        </select>
        <div className="ms-auto d-flex flex-wrap align-items-center gap-2">
          <div className="input-group input-group-sm" style={{ width: 'auto' }}>
            <span className="input-group-text">{t('logs.autoRefresh')}</span>
            <select
              className="form-select form-select-sm"
              style={{ width: 'auto' }}
              value={autoRefresh}
              onChange={(e) => setAutoRefresh(e.target.value as AutoRefreshMode)}
            >
              <option value="off">{t('logs.autoRefreshOff')}</option>
              <option value="5">5{t('logs.secondsShort')}</option>
              <option value="30">30{t('logs.secondsShort')}</option>
              <option value="custom">{t('logs.autoRefreshCustom')}</option>
            </select>
            {autoRefresh === 'custom' && (
              <>
                <input
                  type="number"
                  min={1}
                  max={3600}
                  className="form-control form-control-sm"
                  style={{ width: 72 }}
                  value={customSec}
                  onChange={(e) => setCustomSec(e.target.value)}
                  aria-label={t('logs.autoRefreshCustom')}
                />
                <span className="input-group-text">{t('logs.secondsShort')}</span>
              </>
            )}
          </div>
          <button
            type="button"
            className="btn btn-sm btn-outline-secondary"
            onClick={() => void load()}
            disabled={refreshing}
          >
            {t('common.refresh')}
          </button>
        </div>
      </div>
      <div className="panel table-responsive">
        <table className="table table-sm align-middle">
          <thead>
            <tr>
              <th>{t('common.time')}</th>
              <th>{t('logs.level')}</th>
              <th>{t('common.device')}</th>
              <th>{t('logs.module')}</th>
              <th>{t('common.message')}</th>
            </tr>
          </thead>
          <tbody>
            {logs.map((l) => (
              <tr key={l.id}>
                <td className="mono small">{new Date(l.ts).toLocaleString()}</td>
                <td><SeverityBadge value={l.level} /></td>
                <td className="mono">
                  <Link to={`/devices/${l.product_id}.${l.device_id}`} className="text-decoration-none">
                    {l.product_id}.{l.device_id}
                  </Link>
                </td>
                <td>{l.module}</td>
                <td>{l.message}</td>
              </tr>
            ))}
            {!logs.length && (
              <tr>
                <td colSpan={5} className="muted">
                  {t('logs.noLogs')}
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </div>
    </div>
  );
}
