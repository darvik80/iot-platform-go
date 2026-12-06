import { useCallback, useEffect, useState } from 'react';
import { Link } from 'react-router-dom';
import { api, apiList } from '../api/client';
import { useLiveReload } from '../api/live';
import { listDeviceGroups, type DeviceGroup } from '../api/device_groups';
import { DIALECT_IDS, dialectOf } from '../dialects';
import { ConfirmModal } from '../components/ConfirmModal';
import { CredsModal } from '../components/CredsModal';
import { StatusBadge } from '../components/StatusBadge';
import { errorMsg, useToast } from '../components/Toast';
import { useT } from '../i18n/I18nContext';
import type { Device, DeviceCredentials, Product } from '../types';

type SortKey = 'device_id' | 'name' | 'product' | 'status' | 'fw_version' | 'last_seen';
type SortState = { key: SortKey; dir: 'asc' | 'desc' };

interface Filters {
  search: string;
  product: string;
  group: string;
  status: string;
  transport: '' | 'mqtt' | 'coap' | 'none';
  tag: string;
  stale: '' | '3600' | '86400' | '604800';
}

const EMPTY_FILTERS: Filters = { search: '', product: '', group: '', status: '', transport: '', tag: '', stale: '' };
const PAGE_SIZES = [25, 50, 100] as const;
const LIVE_EVENTS = ['device.status', 'event', 'mqtt', 'telemetry'];
const SORT_COLUMNS: { key: SortKey; labelKey: string }[] = [
  { key: 'product', labelKey: 'common.product' },
  { key: 'device_id', labelKey: 'common.device' },
  { key: 'name', labelKey: 'common.name' },
  { key: 'fw_version', labelKey: 'devices.fw' },
  { key: 'status', labelKey: 'common.status' },
  { key: 'last_seen', labelKey: 'mqtt.lastSeen' },
];

export function DevicesPage() {
  const [devices, setDevices] = useState<Device[]>([]);
  const [total, setTotal] = useState(0);
  const [products, setProducts] = useState<Product[]>([]);
  const [groups, setGroups] = useState<DeviceGroup[]>([]);
  const [filters, setFilters] = useState<Filters>(EMPTY_FILTERS);
  // The filters the list is actually fetched with: updated after typing settles.
  const [applied, setApplied] = useState<Filters>(EMPTY_FILTERS);
  const [sort, setSort] = useState<SortState>({ key: 'last_seen', dir: 'desc' });
  const [page, setPage] = useState(0);
  const [pageSize, setPageSize] = useState<(typeof PAGE_SIZES)[number]>(25);
  const [selected, setSelected] = useState<Set<number>>(() => new Set());
  const [pendingBulk, setPendingBulk] = useState<'enable' | 'disable' | null>(null);
  const [busy, setBusy] = useState(false);
  const [showAdd, setShowAdd] = useState(false);
  const [creds, setCreds] = useState<DeviceCredentials | null>(null);
  const [error, setError] = useState('');
  const [form, setForm] = useState({ product_id: '', device_id: '', name: '', topic_style: '', alink_secret: '', tags: '' });
  const toast = useToast();
  const t = useT();
  const formDialect = dialectOf(form.topic_style);

  useEffect(() => {
    const id = window.setTimeout(() => setApplied(filters), 300);
    return () => window.clearTimeout(id);
  }, [filters]);

  useEffect(() => {
    void listDeviceGroups()
      .then((gs) => setGroups(gs))
      .catch(() => setGroups([]));
    void api<Product[]>('/products')
      .then((prods) => {
        setProducts(prods);
        setForm((f) => (!f.product_id && prods[0] ? { ...f, product_id: prods[0].product_id } : f));
      })
      .catch((e) => setError(errorMsg(e)));
  }, []);

  const load = useCallback(async () => {
    const qs = new URLSearchParams({
      limit: String(pageSize),
      offset: String(page * pageSize),
      sort: sort.key,
      dir: sort.dir,
    });
    const q = applied.search.trim();
    if (q) qs.set('q', q);
    if (applied.product) qs.set('product_id', applied.product);
    if (applied.group) qs.set('group_id', applied.group);
    if (applied.status) qs.set('status', applied.status);
    if (applied.transport) qs.set('transport', applied.transport);
    if (applied.tag.trim()) qs.set('tag', applied.tag.trim());
    if (applied.stale) qs.set('stale_secs', applied.stale);
    try {
      const res = await apiList<Device>(`/devices?${qs}`);
      setDevices(res.items);
      setTotal(res.total);
      setError('');
      // The page can fall past the end after rows disappear; step back into range.
      if (!res.items.length && res.total > 0 && page > 0) {
        setPage(Math.max(0, Math.ceil(res.total / pageSize) - 1));
      }
    } catch (e) {
      setError(errorMsg(e));
    }
  }, [applied, page, pageSize, sort]);

  useLiveReload(load, LIVE_EVENTS, 15000, 1000);

  // Changing any filter, the sort or the page size starts from the first page
  // and clears the selection, so bulk actions never hit rows that are off screen.
  const updateFilters = (patch: Partial<Filters>) => {
    setFilters((f) => ({ ...f, ...patch }));
    setPage(0);
    setSelected(new Set());
  };

  const clearFilters = () => {
    setFilters(EMPTY_FILTERS);
    setApplied(EMPTY_FILTERS);
    setPage(0);
    setSelected(new Set());
  };

  const toggleSort = (key: SortKey) => {
    setSort((s) => (s.key === key ? { key, dir: s.dir === 'asc' ? 'desc' : 'asc' } : { key, dir: 'asc' }));
    setPage(0);
  };

  const sortLabel = (key: SortKey) => (sort.key === key ? (sort.dir === 'asc' ? ' ▲' : ' ▼') : '');
  const ariaSort = (key: SortKey): 'ascending' | 'descending' | 'none' =>
    sort.key === key ? (sort.dir === 'asc' ? 'ascending' : 'descending') : 'none';

  const filtersActive = JSON.stringify(filters) !== JSON.stringify(EMPTY_FILTERS);
  const pageCount = Math.max(1, Math.ceil(total / pageSize));
  const from = total === 0 ? 0 : page * pageSize + 1;
  const to = Math.min(total, (page + 1) * pageSize);
  const allOnPageSelected = devices.length > 0 && devices.every((d) => selected.has(d.id));

  const toggleRow = (id: number) => {
    setSelected((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  };

  const toggleAllOnPage = () => {
    setSelected(allOnPageSelected ? new Set() : new Set(devices.map((d) => d.id)));
  };

  const runBulk = async (action: 'enable' | 'disable') => {
    const ids = [...selected];
    setBusy(true);
    const results = await Promise.allSettled(ids.map((id) => api(`/devices/${id}/${action}`, { method: 'POST' })));
    setBusy(false);
    const failed = results.filter((r) => r.status === 'rejected').length;
    if (ids.length - failed > 0) toast.success(t('devices.bulkDone', { n: ids.length - failed }));
    if (failed > 0) toast.error(t('devices.bulkFailed', { n: failed }));
    setSelected(new Set());
    await load();
  };

  const requestBulk = (action: 'enable' | 'disable') => {
    if (action === 'disable') setPendingBulk(action);
    else void runBulk(action);
  };

  const create = async () => {
    try {
      const tags = form.tags.split(',').map((x) => x.trim()).filter((x) => x.length > 0);
      const res = await api<{ credentials: DeviceCredentials }>('/devices', {
        method: 'POST',
        body: JSON.stringify({
          product_id: form.product_id,
          device_id: form.device_id,
          name: form.name,
          topic_style: form.topic_style,
          tags,
          ...(formDialect.credential === 'secret' ? { alink_secret: form.alink_secret.trim() } : {}),
        }),
      });
      setCreds(res.credentials);
      setShowAdd(false);
      await load();
    } catch (e) {
      toast.error(errorMsg(e));
    }
  };

  return (
    <div>
      <h1 className="h3 mb-3">{t('devices.title')}</h1>
      {error && <div className="alert alert-danger py-2">{error}</div>}

      <div className="d-flex flex-wrap gap-2 mb-2 align-items-center">
        <label className="visually-hidden" htmlFor="devices-search">
          {t('common.search')}
        </label>
        <input
          id="devices-search"
          type="search"
          className="form-control form-control-sm"
          style={{ maxWidth: 240, minWidth: 0, flex: '1 1 160px' }}
          placeholder={t('common.search')}
          value={filters.search}
          onChange={(e) => updateFilters({ search: e.target.value })}
        />
        <button type="button" className="btn btn-primary btn-sm flex-shrink-0" onClick={() => setShowAdd((v) => !v)}>
          {t('devices.addDevice')}
        </button>
      </div>

      <div className="d-flex flex-wrap gap-2 mb-3" role="group" aria-label={t('common.filters')}>
        <select
          className="form-select form-select-sm"
          style={{ width: 'auto' }}
          aria-label={t('devices.filter.product')}
          value={filters.product}
          onChange={(e) => updateFilters({ product: e.target.value })}
        >
          <option value="">{t('devices.filter.allProducts')}</option>
          {products.map((p) => (
            <option key={p.id} value={p.product_id}>
              {p.name} ({p.product_id})
            </option>
          ))}
        </select>
        <select
          className="form-select form-select-sm"
          style={{ width: 'auto' }}
          aria-label={t('devices.filter.group')}
          value={filters.group}
          onChange={(e) => updateFilters({ group: e.target.value })}
        >
          <option value="">{t('devices.filter.allGroups')}</option>
          {groups.map((g) => (
            <option key={g.id} value={String(g.id)}>
              {g.name}
            </option>
          ))}
        </select>
        <select
          className="form-select form-select-sm"
          style={{ width: 'auto' }}
          aria-label={t('common.status')}
          value={filters.status}
          onChange={(e) => updateFilters({ status: e.target.value })}
        >
          <option value="">{t('devices.filter.allStatuses')}</option>
          <option value="online">online</option>
          <option value="offline">offline</option>
        </select>
        <select
          className="form-select form-select-sm"
          style={{ width: 'auto' }}
          aria-label={t('devices.filter.transport')}
          value={filters.transport}
          onChange={(e) => updateFilters({ transport: e.target.value as Filters['transport'] })}
        >
          <option value="">{t('devices.filter.transportAny')}</option>
          <option value="mqtt">MQTT</option>
          <option value="coap">CoAP</option>
          <option value="none">{t('devices.filter.transportNone')}</option>
        </select>
        <input
          type="search"
          className="form-control form-control-sm"
          style={{ width: 160 }}
          placeholder={t('devices.filter.tag')}
          aria-label={t('devices.filter.tag')}
          value={filters.tag}
          onChange={(e) => updateFilters({ tag: e.target.value })}
        />
        <select
          className="form-select form-select-sm"
          style={{ width: 'auto' }}
          aria-label={t('devices.filter.stale')}
          value={filters.stale}
          onChange={(e) => updateFilters({ stale: e.target.value as Filters['stale'] })}
        >
          <option value="">{t('devices.filter.staleAny')}</option>
          <option value="3600">{t('devices.filter.stale1h')}</option>
          <option value="86400">{t('devices.filter.stale1d')}</option>
          <option value="604800">{t('devices.filter.stale7d')}</option>
        </select>
        {filtersActive && (
          <button type="button" className="btn btn-link btn-sm" onClick={clearFilters}>
            {t('devices.filter.clear')}
          </button>
        )}
      </div>

      {showAdd && (
        <div className="panel">
          <h2 className="h6 text-uppercase muted">{t('devices.registerDevice')}</h2>
          <div className="row g-2">
            <div className="col-md-4">
              <select
                className="form-select"
                aria-label={t('common.product')}
                value={form.product_id}
                onChange={(e) => setForm({ ...form, product_id: e.target.value })}
              >
                {products.map((p) => (
                  <option key={p.id} value={p.product_id}>
                    {p.name} ({p.product_id})
                  </option>
                ))}
              </select>
            </div>
            <div className="col-md-4">
              <input className="form-control" placeholder="device_id" aria-label="device_id" value={form.device_id} onChange={(e) => setForm({ ...form, device_id: e.target.value })} />
            </div>
            <div className="col-md-4">
              <input className="form-control" placeholder={t('common.displayName')} value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} />
            </div>
            <div className="col-md-4">
              <input className="form-control" placeholder={t('devices.tags')} value={form.tags} onChange={(e) => setForm({ ...form, tags: e.target.value })} />
            </div>
            <div className="col-md-4">
              <select
                className="form-select"
                value={form.topic_style}
                onChange={(e) => setForm({ ...form, topic_style: e.target.value })}
                aria-label={t('devices.topicStyle')}
              >
                <option value="">{t('devices.styleProductDefault')}</option>
                {DIALECT_IDS.map((s) => (
                  <option key={s} value={s}>
                    {t(dialectOf(s).labelKey)}
                  </option>
                ))}
              </select>
            </div>
            {formDialect.credential === 'secret' && (
              <div className="col-md-6">
                <input
                  className="form-control"
                  placeholder={t('devices.alinkSecretPlaceholder')}
                  value={form.alink_secret}
                  onChange={(e) => setForm({ ...form, alink_secret: e.target.value })}
                />
              </div>
            )}
            {formDialect.hintKey && <p className="form-text small muted mb-0">{t(formDialect.hintKey)}</p>}
            <div className="col-md-2">
              <button type="button" className="btn btn-primary w-100" onClick={create}>
                {t('common.create')}
              </button>
            </div>
          </div>
        </div>
      )}

      {selected.size > 0 && (
        <div className="d-flex flex-wrap align-items-center gap-2 mb-2 panel py-2" role="region" aria-label={t('devices.selected', { n: selected.size })}>
          <span className="small">{t('devices.selected', { n: selected.size })}</span>
          <button type="button" className="btn btn-sm btn-outline-success" disabled={busy} onClick={() => requestBulk('enable')}>
            {t('devices.bulkEnable')}
          </button>
          <button type="button" className="btn btn-sm btn-outline-danger" disabled={busy} onClick={() => requestBulk('disable')}>
            {t('devices.bulkDisable')}
          </button>
          <button type="button" className="btn btn-sm btn-link ms-auto" onClick={() => setSelected(new Set())}>
            {t('common.cancel')}
          </button>
        </div>
      )}

      <div className="panel">
        <div className="table-responsive">
          <table className="table table-hover align-middle">
            <thead>
              <tr>
                <th scope="col" style={{ width: 36 }}>
                  <input
                    type="checkbox"
                    className="form-check-input"
                    aria-label={t('devices.selectAll')}
                    checked={allOnPageSelected}
                    disabled={devices.length === 0}
                    onChange={toggleAllOnPage}
                  />
                </th>
                {SORT_COLUMNS.map((c) => (
                  <th key={c.key} scope="col" aria-sort={ariaSort(c.key)}>
                    <button
                      type="button"
                      className="btn btn-link p-0 text-reset text-decoration-none fw-semibold"
                      aria-label={t('devices.sortBy', { column: t(c.labelKey) })}
                      onClick={() => toggleSort(c.key)}
                    >
                      {t(c.labelKey)}
                      <span aria-hidden="true">{sortLabel(c.key)}</span>
                    </button>
                  </th>
                ))}
                <th scope="col">{t('devices.col.transport')}</th>
              </tr>
            </thead>
            <tbody>
              {devices.map((d) => (
                <tr key={d.id} className={selected.has(d.id) ? 'table-active' : undefined}>
                  <td>
                    <input
                      type="checkbox"
                      className="form-check-input"
                      aria-label={t('devices.selectRow', { device: `${d.product_id}.${d.device_id}` })}
                      checked={selected.has(d.id)}
                      onChange={() => toggleRow(d.id)}
                    />
                  </td>
                  <td className="mono">{d.product_id}</td>
                  <td className="mono">
                    <Link to={`/devices/${d.id}`}>{d.device_id}</Link>
                  </td>
                  <td>{d.name}</td>
                  <td className="mono small">{d.fw_version || '—'}</td>
                  <td>
                    <StatusBadge status={d.status} />
                    {d.enabled === false && <span className="badge text-bg-secondary ms-1">disabled</span>}
                  </td>
                  <td className="mono">{d.last_seen_at ? new Date(d.last_seen_at).toLocaleString() : t('devices.neverSeen')}</td>
                  <td>
                    {d.transports && d.transports.length > 0 ? (
                      d.transports.map((tr) => (
                        <span key={tr} className="badge text-bg-info me-1 text-uppercase">
                          {tr}
                        </span>
                      ))
                    ) : (
                      <span className="muted">—</span>
                    )}
                  </td>
                </tr>
              ))}
              {!devices.length && (
                <tr>
                  <td colSpan={9} className="muted">
                    {t('devices.noDevices')}
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
        <div className="d-flex flex-wrap align-items-center justify-content-between gap-2 px-2 pt-2 small">
          <div className="d-flex align-items-center gap-2">
            <label htmlFor="devices-page-size" className="muted">
              {t('devices.pageSize')}
            </label>
            <select
              id="devices-page-size"
              className="form-select form-select-sm"
              style={{ width: 'auto' }}
              value={pageSize}
              onChange={(e) => {
                setPageSize(Number(e.target.value) as (typeof PAGE_SIZES)[number]);
                setPage(0);
                setSelected(new Set());
              }}
            >
              {PAGE_SIZES.map((n) => (
                <option key={n} value={n}>
                  {n}
                </option>
              ))}
            </select>
          </div>
          <div className="d-flex align-items-center gap-2">
            <span className="muted" aria-live="polite">
              {t('devices.showing', { from, to, total })}
            </span>
            <button type="button" className="btn btn-sm btn-outline-secondary" disabled={page === 0} onClick={() => setPage((p) => Math.max(0, p - 1))}>
              {t('devices.prev')}
            </button>
            <button
              type="button"
              className="btn btn-sm btn-outline-secondary"
              disabled={page + 1 >= pageCount}
              onClick={() => setPage((p) => p + 1)}
            >
              {t('devices.next')}
            </button>
          </div>
        </div>
      </div>

      {pendingBulk === 'disable' && (
        <ConfirmModal
          message={t('devices.bulkDisable') + ' (' + selected.size + ')?'}
          danger
          onCancel={() => setPendingBulk(null)}
          onConfirm={() => {
            setPendingBulk(null);
            void runBulk('disable');
          }}
        />
      )}
      {creds && <CredsModal creds={creds} onClose={() => setCreds(null)} />}
    </div>
  );
}
