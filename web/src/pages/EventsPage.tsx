import { useCallback, useEffect, useState } from 'react';
import { Link } from 'react-router-dom';
import { api } from '../api/client';
import { platformWS } from '../api/ws';
import { SeverityBadge } from '../components/StatusBadge';
import { useT } from '../i18n/I18nContext';
import type { Device, EventRow, LogRow } from '../types';

type KindFilter = '' | 'event' | 'log';
type AutoRefreshMode = 'off' | '5' | '30' | 'custom';

// One severity filter for both sources: events use info/warning/error/critical,
// device logs use trace/debug/info/warn/error/crit. An empty event value means
// events never carry that level, so the events request is skipped.
const SEVERITIES = [
  { value: 'trace', event: '', log: 'trace' },
  { value: 'debug', event: '', log: 'debug' },
  { value: 'info', event: 'info', log: 'info' },
  { value: 'warning', event: 'warning', log: 'warn' },
  { value: 'error', event: 'error', log: 'error' },
  { value: 'critical', event: 'critical', log: 'crit' },
] as const;

const LOG_LEVEL_ALIASES: Record<string, string> = { warn: 'warning', crit: 'critical' };
// Upper bound for the in-memory feed, so long "load older" sessions stay responsive.
const MAX_ITEMS = 5000;

interface Item {
  key: string;
  kind: 'event' | 'log';
  ts: number;
  device_pk?: number;
  product_id: string;
  device_id: string;
  severity: string;
  source: string;
  code: string;
  message: string;
}

function toItems(events: EventRow[], logs: LogRow[]): Item[] {
  const fromEvents = events.map(
    (e): Item => ({
      key: `e-${e.id ?? `${e.ts}-${e.device_id}-${e.code}`}`,
      kind: 'event',
      ts: e.ts,
      device_pk: e.device_pk,
      product_id: e.product_id,
      device_id: e.device_id,
      severity: e.severity,
      source: e.type || '',
      code: e.code || '',
      message: e.message || '',
    }),
  );
  const fromLogs = logs.map(
    (l): Item => ({
      key: `l-${l.id}`,
      kind: 'log',
      ts: l.ts,
      device_pk: l.device_pk,
      product_id: l.product_id,
      device_id: l.device_id,
      severity: LOG_LEVEL_ALIASES[l.level] ?? l.level,
      source: l.module || '',
      code: l.code || '',
      message: l.message,
    }),
  );
  return [...fromEvents, ...fromLogs].sort((a, b) => b.ts - a.ts);
}

// mergeItems keeps existing rows first, adds new ones, newest first, and caps the list.
function mergeItems(existing: Item[], incoming: Item[]): Item[] {
  const seen = new Map<string, Item>();
  for (const it of [...existing, ...incoming]) {
    if (!seen.has(it.key)) seen.set(it.key, it);
  }
  return [...seen.values()].sort((a, b) => b.ts - a.ts).slice(0, MAX_ITEMS);
}

// toMillis converts a datetime-local value to epoch milliseconds (0 = unset).
function toMillis(local: string): number {
  if (!local) return 0;
  const ms = new Date(local).getTime();
  return Number.isFinite(ms) ? ms : 0;
}

export function EventsPage() {
  const t = useT();
  const [items, setItems] = useState<Item[]>([]);
  const [devices, setDevices] = useState<Device[]>([]);
  const [kind, setKind] = useState<KindFilter>('');
  const [severity, setSeverity] = useState('');
  const [devicePK, setDevicePK] = useState('');
  const [limit, setLimit] = useState('200');
  const [from, setFrom] = useState('');
  const [to, setTo] = useState('');
  const [error, setError] = useState('');
  const [refreshing, setRefreshing] = useState(false);
  const [loadingOlder, setLoadingOlder] = useState(false);
  const [autoRefresh, setAutoRefresh] = useState<AutoRefreshMode>('off');
  const [customSec, setCustomSec] = useState('10');

  // fetchPage returns one page of events and logs. With `before` set, only rows
  // older than that timestamp are requested ("load older").
  const fetchPage = useCallback(
    async (before: number): Promise<Item[]> => {
      const sev = SEVERITIES.find((s) => s.value === severity);
      const wantEvents = kind !== 'log' && (!sev || sev.event !== '');
      const wantLogs = kind !== 'event';

      const fromMs = toMillis(from);
      const userTo = toMillis(to);
      const toMs = before > 0 ? Math.min(before - 1, userTo || Number.MAX_SAFE_INTEGER) : userTo;

      const common = new URLSearchParams({ limit });
      if (devicePK) common.set('device_id', devicePK);
      if (fromMs) common.set('from', String(fromMs));
      if (toMs) common.set('to', String(toMs));

      const eventQ = new URLSearchParams(common);
      if (sev?.event) eventQ.set('severity', sev.event);
      const logQ = new URLSearchParams(common);
      if (sev) logQ.set('level', sev.log);

      const [events, logs] = await Promise.all([
        wantEvents ? api<EventRow[]>(`/events?${eventQ}`) : Promise.resolve<EventRow[]>([]),
        wantLogs ? api<LogRow[]>(`/logs?${logQ}`) : Promise.resolve<LogRow[]>([]),
      ]);
      const max = Number(limit) || 200;
      return toItems(events || [], logs || []).slice(0, max * 2);
    },
    [kind, severity, devicePK, limit, from, to],
  );

  // reset replaces the feed. Used when the filters change.
  const reset = useCallback(async () => {
    setRefreshing(true);
    try {
      const [fresh, devs] = await Promise.all([fetchPage(0), api<Device[]>('/devices')]);
      setItems(fresh);
      setDevices(devs || []);
      setError('');
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setRefreshing(false);
    }
  }, [fetchPage]);

  // refresh pulls the newest page and merges it in, so rows the user loaded
  // with "load older" stay on screen while live updates arrive.
  const refresh = useCallback(async () => {
    setRefreshing(true);
    try {
      const fresh = await fetchPage(0);
      setItems((prev) => mergeItems(prev, fresh));
      setError('');
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setRefreshing(false);
    }
  }, [fetchPage]);

  const loadOlder = async () => {
    const oldest = items.length ? items[items.length - 1].ts : 0;
    if (!oldest) return;
    setLoadingOlder(true);
    try {
      const older = await fetchPage(oldest);
      setItems((prev) => mergeItems(prev, older));
      setError('');
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setLoadingOlder(false);
    }
  };

  useEffect(() => {
    void reset();
  }, [reset]);

  useEffect(() => {
    return platformWS.subscribe((msg) => {
      if (msg.event === 'event' || msg.event === 'log' || msg.event === 'device.status') void refresh();
    });
  }, [refresh]);

  useEffect(() => {
    if (autoRefresh === 'off') return;
    const sec = autoRefresh === 'custom' ? Math.max(1, Number.parseInt(customSec, 10) || 0) : Number(autoRefresh);
    if (!Number.isFinite(sec) || sec < 1) return;
    const timer = window.setInterval(() => {
      void refresh();
    }, sec * 1000);
    return () => window.clearInterval(timer);
  }, [autoRefresh, customSec, refresh]);

  const datesActive = Boolean(from || to);

  return (
    <div>
      <h1 className="h3 mb-3">{t('events.title')}</h1>
      <p className="muted small mb-3">{t('events.description')}</p>
      {error && <div className="alert alert-danger py-2">{error}</div>}
      <div className="d-flex flex-wrap gap-2 mb-3" role="group" aria-label={t('common.filters')}>
        <select
          className="form-select form-select-sm"
          style={{ width: 'auto' }}
          aria-label={t('events.kind')}
          value={kind}
          onChange={(e) => setKind(e.target.value as KindFilter)}
        >
          <option value="">{t('events.filterAll')}</option>
          <option value="event">{t('events.filterEvents')}</option>
          <option value="log">{t('events.filterLogs')}</option>
        </select>
        <select
          className="form-select form-select-sm"
          style={{ maxWidth: 220 }}
          aria-label={t('common.device')}
          value={devicePK}
          onChange={(e) => setDevicePK(e.target.value)}
        >
          <option value="">{t('events.allDevices')}</option>
          {devices.map((d) => (
            <option key={d.id} value={d.id}>
              {d.product_id}.{d.device_id}
            </option>
          ))}
        </select>
        <select
          className="form-select form-select-sm"
          style={{ maxWidth: 160 }}
          aria-label={t('overview.severity')}
          value={severity}
          onChange={(e) => setSeverity(e.target.value)}
        >
          <option value="">{t('events.allSeverities')}</option>
          {SEVERITIES.map((s) => (
            <option key={s.value} value={s.value}>
              {s.value}
            </option>
          ))}
        </select>
        <label className="input-group input-group-sm" style={{ width: 'auto' }}>
          <span className="input-group-text">{t('events.from')}</span>
          <input type="datetime-local" className="form-control" value={from} onChange={(e) => setFrom(e.target.value)} />
        </label>
        <label className="input-group input-group-sm" style={{ width: 'auto' }}>
          <span className="input-group-text">{t('events.to')}</span>
          <input type="datetime-local" className="form-control" value={to} onChange={(e) => setTo(e.target.value)} />
        </label>
        {datesActive && (
          <button
            type="button"
            className="btn btn-link btn-sm"
            onClick={() => {
              setFrom('');
              setTo('');
            }}
          >
            {t('events.clearDates')}
          </button>
        )}
        <select className="form-select form-select-sm" style={{ width: 'auto' }} aria-label={t('events.pageSize')} value={limit} onChange={(e) => setLimit(e.target.value)}>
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
          <button type="button" className="btn btn-sm btn-outline-secondary" onClick={() => void refresh()} disabled={refreshing}>
            {t('common.refresh')}
          </button>
        </div>
      </div>
      <div className="panel table-responsive">
        <table className="table table-sm align-middle">
          <thead>
            <tr>
              <th scope="col">{t('common.time')}</th>
              <th scope="col">{t('events.kind')}</th>
              <th scope="col">{t('common.device')}</th>
              <th scope="col">{t('overview.severity')}</th>
              <th scope="col">{t('events.source')}</th>
              <th scope="col">{t('overview.code')}</th>
              <th scope="col">{t('common.message')}</th>
            </tr>
          </thead>
          <tbody>
            {items.map((it) => (
              <tr key={it.key}>
                <td className="mono small">{new Date(it.ts).toLocaleString()}</td>
                <td>
                  <span className={`badge ${it.kind === 'event' ? 'text-bg-secondary' : 'text-bg-primary'}`}>
                    {it.kind === 'event' ? t('events.kindEvent') : t('events.kindLog')}
                  </span>
                </td>
                <td className="mono">
                  {it.device_pk ? (
                    <Link to={`/devices/${it.device_pk}`}>
                      {it.product_id}.{it.device_id}
                    </Link>
                  ) : (
                    `${it.product_id}.${it.device_id}`
                  )}
                </td>
                <td>
                  <SeverityBadge value={it.severity} />
                </td>
                <td className="mono small">{it.source || '—'}</td>
                <td className="mono">{it.code}</td>
                <td>{it.message}</td>
              </tr>
            ))}
            {!items.length && (
              <tr>
                <td colSpan={7} className="muted">
                  {t('events.noItems')}
                </td>
              </tr>
            )}
          </tbody>
        </table>
        <div className="d-flex flex-wrap align-items-center justify-content-between gap-2 p-2 small">
          <span className="muted" aria-live="polite">
            {t('events.showing', { n: items.length })}
          </span>
          <button type="button" className="btn btn-sm btn-outline-secondary" disabled={loadingOlder || !items.length} onClick={() => void loadOlder()}>
            {t('events.loadOlder')}
          </button>
        </div>
      </div>
    </div>
  );
}
