import { useCallback, useEffect, useState } from 'react';
import { apiList } from '../api/client';
import type { AuditEntry } from '../types';
import { formatAge } from '../utils/format';
import { errorMsg } from '../components/Toast';
import { useT } from '../i18n/I18nContext';

const AUDIT_ACTIONS = [
  'login',
  'login_failed',
  'login_blocked',
  'logout',
  'create',
  'update',
  'delete',
  'enable',
  'disable',
  'rotate_token',
  'set_desired',
  'rpc',
  'ota',
  'ota_notify',
  'policy.update',
] as const;

const AUDIT_ENTITY_TYPES = ['auth', 'device', 'product', 'firmware', 'plugin_policy'] as const;
const PAGE_SIZE = 100;

interface Filters {
  action: string;
  entityType: string;
  from: string; // datetime-local value, local time
  to: string;
  search: string;
}

const EMPTY_FILTERS: Filters = { action: '', entityType: '', from: '', to: '', search: '' };

// toMillis converts a datetime-local value to epoch milliseconds (0 = unset).
function toMillis(local: string): number {
  if (!local) return 0;
  const ms = new Date(local).getTime();
  return Number.isFinite(ms) ? ms : 0;
}

function buildQuery(f: Filters, offset: number): URLSearchParams {
  const q = new URLSearchParams({ limit: String(PAGE_SIZE), offset: String(offset) });
  if (f.action) q.set('action', f.action);
  if (f.entityType) q.set('entity_type', f.entityType);
  if (f.search.trim()) q.set('q', f.search.trim());
  const from = toMillis(f.from);
  const to = toMillis(f.to);
  if (from) q.set('from', String(from));
  // datetime-local has minute precision: include the whole selected minute.
  if (to) q.set('to', String(to + 59_999));
  return q;
}

function csvCell(v: string | number | null | undefined): string {
  const s = v === null || v === undefined ? '' : String(v);
  return /[",\n\r]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s;
}

export function AuditLogPage() {
  const t = useT();
  const [entries, setEntries] = useState<AuditEntry[]>([]);
  const [total, setTotal] = useState(0);
  const [filters, setFilters] = useState<Filters>(EMPTY_FILTERS);
  // Filters the list is fetched with; the search text is applied after typing settles.
  const [applied, setApplied] = useState<Filters>(EMPTY_FILTERS);
  const [loading, setLoading] = useState(true);
  const [loadingMore, setLoadingMore] = useState(false);
  const [error, setError] = useState('');

  useEffect(() => {
    const id = window.setTimeout(() => setApplied(filters), 300);
    return () => window.clearTimeout(id);
  }, [filters]);

  const reload = useCallback(async () => {
    setLoading(true);
    try {
      const res = await apiList<AuditEntry>(`/audit-log?${buildQuery(applied, 0)}`);
      setEntries(res.items);
      setTotal(res.total);
      setError('');
    } catch (e) {
      setError(errorMsg(e));
    } finally {
      setLoading(false);
    }
  }, [applied]);

  useEffect(() => {
    void reload();
  }, [reload]);

  const loadMore = async () => {
    setLoadingMore(true);
    try {
      const res = await apiList<AuditEntry>(`/audit-log?${buildQuery(applied, entries.length)}`);
      setEntries((prev) => [...prev, ...res.items]);
      setTotal(res.total);
    } catch (e) {
      setError(errorMsg(e));
    } finally {
      setLoadingMore(false);
    }
  };

  const update = (patch: Partial<Filters>) => setFilters((f) => ({ ...f, ...patch }));
  const filtersActive = JSON.stringify(filters) !== JSON.stringify(EMPTY_FILTERS);

  const exportCsv = () => {
    // Exports the rows loaded so far; use "Load more" first to include older entries.
    const header = ['time', 'user', 'actor', 'action', 'entity_type', 'entity_id', 'detail'];
    const lines = entries.map((e) =>
      [
        new Date(e.created_at).toISOString(),
        e.user_login,
        e.actor_kind,
        e.action,
        e.entity_type,
        e.entity_id,
        e.detail_json ?? '',
      ]
        .map(csvCell)
        .join(','),
    );
    const blob = new Blob([[header.join(','), ...lines].join('\r\n') + '\r\n'], { type: 'text/csv;charset=utf-8' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = `audit-log-${new Date().toISOString().slice(0, 10)}.csv`;
    a.click();
    URL.revokeObjectURL(url);
  };

  return (
    <div>
      <div className="d-flex align-items-center justify-content-between mb-3">
        <h1 className="h3 mb-0">{t('audit.title')}</h1>
        <div className="d-flex gap-2">
          <button type="button" className="btn btn-outline-secondary btn-sm" onClick={exportCsv} disabled={!entries.length}>
            {t('audit.export')}
          </button>
          <button type="button" className="btn btn-outline-secondary btn-sm" onClick={() => void reload()}>
            {t('common.refresh')}
          </button>
        </div>
      </div>

      <div className="d-flex flex-wrap gap-2 mb-3" role="group" aria-label={t('common.filters')}>
        <select
          className="form-select form-select-sm"
          style={{ maxWidth: 200 }}
          aria-label={t('audit.action')}
          value={filters.action}
          onChange={(e) => update({ action: e.target.value })}
        >
          <option value="">{t('audit.allActions')}</option>
          {AUDIT_ACTIONS.map((a) => (
            <option key={a} value={a}>
              {a}
            </option>
          ))}
        </select>
        <select
          className="form-select form-select-sm"
          style={{ maxWidth: 200 }}
          aria-label={t('audit.entityType')}
          value={filters.entityType}
          onChange={(e) => update({ entityType: e.target.value })}
        >
          <option value="">{t('audit.allTypes')}</option>
          {AUDIT_ENTITY_TYPES.map((et) => (
            <option key={et} value={et}>
              {et}
            </option>
          ))}
        </select>
        <label className="input-group input-group-sm" style={{ width: 'auto' }}>
          <span className="input-group-text">{t('audit.from')}</span>
          <input type="datetime-local" className="form-control" value={filters.from} onChange={(e) => update({ from: e.target.value })} />
        </label>
        <label className="input-group input-group-sm" style={{ width: 'auto' }}>
          <span className="input-group-text">{t('audit.to')}</span>
          <input type="datetime-local" className="form-control" value={filters.to} onChange={(e) => update({ to: e.target.value })} />
        </label>
        <input
          type="search"
          className="form-control form-control-sm"
          style={{ maxWidth: 280, minWidth: 180 }}
          placeholder={t('audit.search')}
          aria-label={t('audit.search')}
          value={filters.search}
          onChange={(e) => update({ search: e.target.value })}
        />
        {filtersActive && (
          <button type="button" className="btn btn-link btn-sm" onClick={() => setFilters(EMPTY_FILTERS)}>
            {t('audit.clear')}
          </button>
        )}
      </div>

      {error && <div className="alert alert-danger py-2">{error}</div>}

      {loading ? (
        <div className="muted">{t('common.loading')}</div>
      ) : (
        <div className="panel table-responsive">
          <table className="table table-sm align-middle mb-0">
            <thead>
              <tr>
                <th scope="col">{t('common.time')}</th>
                <th scope="col">{t('overview.user')}</th>
                <th scope="col">{t('audit.actor')}</th>
                <th scope="col">{t('audit.action')}</th>
                <th scope="col">{t('audit.entityType')}</th>
                <th scope="col">{t('audit.entityId')}</th>
                <th scope="col">{t('audit.details')}</th>
              </tr>
            </thead>
            <tbody>
              {entries.length === 0 && (
                <tr>
                  <td colSpan={7} className="muted small">
                    {t('audit.noEntries')}
                  </td>
                </tr>
              )}
              {entries.map((e) => (
                <tr key={e.id}>
                  <td className="mono small text-nowrap" title={new Date(e.created_at).toLocaleString()}>
                    {formatAge(e.created_at)}
                  </td>
                  <td className="small">{e.user_login || '—'}</td>
                  <td>
                    <span className={`badge ${e.actor_kind === 'user' ? 'text-bg-primary' : 'text-bg-secondary'}`}>{e.actor_kind}</span>
                  </td>
                  <td className="mono small">
                    {e.action}
                    {e.action.startsWith('login_') && (
                      <span className="badge text-bg-warning ms-1">{e.action === 'login_blocked' ? 'rate limit' : 'failed'}</span>
                    )}
                  </td>
                  <td className="small">{e.entity_type}</td>
                  <td className="mono small text-truncate" style={{ maxWidth: 160 }} title={e.entity_id}>
                    {e.entity_id}
                  </td>
                  <td className="mono small">
                    {e.detail_json ? (
                      <details>
                        <summary className="cursor-pointer text-truncate" style={{ maxWidth: 200 }}>
                          JSON
                        </summary>
                        <pre className="bg-dark border border-secondary rounded p-2 small mono mb-0 mt-1" style={{ maxHeight: 200, overflow: 'auto' }}>
                          {(() => {
                            try {
                              return JSON.stringify(JSON.parse(e.detail_json), null, 2);
                            } catch {
                              return e.detail_json;
                            }
                          })()}
                        </pre>
                      </details>
                    ) : (
                      <span className="muted">—</span>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          <div className="d-flex flex-wrap align-items-center justify-content-between gap-2 p-2 small">
            <span className="muted" aria-live="polite">
              {t('audit.showing', { n: entries.length, total })}
            </span>
            {entries.length < total && (
              <button type="button" className="btn btn-sm btn-outline-secondary" disabled={loadingMore} onClick={() => void loadMore()}>
                {t('audit.loadMore')}
              </button>
            )}
          </div>
        </div>
      )}
    </div>
  );
}
