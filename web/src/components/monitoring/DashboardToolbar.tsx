import { useMemo, useState } from 'react';
import { MAX_FILTER_DEVICES, WINDOWS, type DashboardViewState } from '../../api/monitoring';
import { useLang, useT } from '../../i18n/I18nContext';
import type { Device } from '../../types';

function deviceLabel(device: Device) {
  return device.name || device.device_id;
}

export function DashboardToolbar({ devices, view, onDeviceIds, onView, onCopy }: {
  devices: Device[];
  view: DashboardViewState;
  onDeviceIds: (ids: number[]) => void;
  onView: (patch: Partial<DashboardViewState>) => void;
  onCopy: () => Promise<boolean>;
}) {
  const t = useT();
  const { lang } = useLang();
  const deviceIds = view.deviceIds;
  const custom = view.from > 0 && view.to > view.from;
  const [draftFrom, setDraftFrom] = useState(() => localInput(custom ? view.from : Date.now() - 6 * 3600 * 1000));
  const [draftTo, setDraftTo] = useState(() => localInput(custom ? view.to : Date.now()));
  const [rangeError, setRangeError] = useState('');
  const [copied, setCopied] = useState(false);
  const [query, setQuery] = useState('');
  const [product, setProduct] = useState('');
  const products = useMemo(() => [...new Set(devices.map(device => device.product_id))].sort(), [devices]);
  const needle = query.trim().toLowerCase();
  const shown = devices.filter(device => (!product || device.product_id === product) && (!needle || `${device.name} ${device.device_id} ${device.product_id}`.toLowerCase().includes(needle)));
  const selected = new Set(deviceIds);
  const toggle = (id: number) => {
    if (selected.has(id)) onDeviceIds(deviceIds.filter(deviceId => deviceId !== id));
    else if (deviceIds.length < MAX_FILTER_DEVICES) onDeviceIds([...deviceIds, id].sort((a, b) => a - b));
  };
  const selectShown = () => {
    const next = new Set(deviceIds);
    for (const device of shown) {
      if (next.size >= MAX_FILTER_DEVICES) break;
      next.add(device.id);
    }
    onDeviceIds([...next].sort((a, b) => a - b));
  };
  const summary = deviceIds.length ? t('monitoring.deviceFilterCount', { count: deviceIds.length, max: MAX_FILTER_DEVICES }) : t('monitoring.deviceFilterAll');
  return <div className="monitoring-toolbar">
    <div className="monitoring-filter">
      <span className="form-label">{t('monitoring.deviceFilter')}</span>
      <details>
        <summary className="form-select">{summary}</summary>
        <div className="monitoring-filter-panel">
          <input className="form-control form-control-sm mb-2" value={query} placeholder={t('monitoring.deviceFilterSearch')} aria-label={t('monitoring.deviceFilterSearch')} onChange={e => setQuery(e.target.value)} />
          {products.length > 1 && <select className="form-select form-select-sm mb-2" value={product} aria-label={t('common.product')} onChange={e => setProduct(e.target.value)}>
            <option value="">{t('monitoring.productAll')}</option>
            {products.map(id => <option key={id} value={id}>{id}</option>)}
          </select>}
          <div className="d-flex gap-2 mb-2">
            <button type="button" className="btn btn-sm btn-outline-secondary" onClick={selectShown}>{t('monitoring.deviceFilterSelectShown')}</button>
            <button type="button" className="btn btn-sm btn-outline-secondary" onClick={() => onDeviceIds([])}>{t('monitoring.deviceFilterClear')}</button>
          </div>
          {deviceIds.length >= MAX_FILTER_DEVICES && <p className="small text-warning">{t('monitoring.deviceFilterLimit', { max: MAX_FILTER_DEVICES })}</p>}
          <div className="monitoring-metric-list">
            {shown.map(device => <label key={device.id} className="d-flex align-items-start gap-2 py-1 mb-0">
              <input type="checkbox" className="form-check-input mt-1" checked={selected.has(device.id)} disabled={!selected.has(device.id) && deviceIds.length >= MAX_FILTER_DEVICES} onChange={() => toggle(device.id)} />
              <span><span>{deviceLabel(device)}</span>{device.name && <small className="d-block muted mono">{device.device_id}</small>}<small className="d-block muted">{device.product_id}</small></span>
            </label>)}
            {!shown.length && <p className="small muted mb-0">{t('monitoring.deviceFilterEmpty')}</p>}
          </div>
        </div>
      </details>
    </div>
    <div className="monitoring-filter-time">
      <label className="d-block mb-0"><span className="form-label">{t('monitoring.timeRange')}</span>
        <select className="form-select" value={custom ? 'custom' : view.windowSeconds} aria-label={t('monitoring.timeRange')} onChange={e => {
          if (e.target.value === 'custom') {
            const from = Date.now() - 6 * 3600 * 1000;
            const to = Date.now();
            setDraftFrom(localInput(from)); setDraftTo(localInput(to)); setRangeError('');
            onView({ windowSeconds: 0, from, to });
            return;
          }
          onView({ windowSeconds: Number(e.target.value), from: 0, to: 0 });
        }}>
          <option value={0}>{t('monitoring.timeRange.widget')}</option>
          {WINDOWS.map(seconds => <option key={seconds} value={seconds}>{t(`monitoring.window.${seconds}`)}</option>)}
          <option value="custom">{t('monitoring.customRange')}</option>
        </select>
      </label>
      {custom && <div className="monitoring-custom-range mt-2">
        <label className="small muted d-block">{t('monitoring.customFrom')}<input className="form-control form-control-sm" type="datetime-local" value={draftFrom} onChange={e => setDraftFrom(e.target.value)} /></label>
        <label className="small muted d-block">{t('monitoring.customTo')}<input className="form-control form-control-sm" type="datetime-local" value={draftTo} onChange={e => setDraftTo(e.target.value)} /></label>
        <button type="button" className="btn btn-sm btn-outline-secondary" onClick={() => {
          const from = Date.parse(draftFrom);
          const to = Date.parse(draftTo);
          if (!Number.isFinite(from) || !Number.isFinite(to) || to <= from || to - from > 31 * 86400 * 1000 || to > Date.now() + 60000) { setRangeError(t('monitoring.rangeInvalid')); return; }
          setRangeError('');
          onView({ windowSeconds: 0, from, to });
        }}>{t('monitoring.applyRange')}</button>
        {rangeError && <p className="small text-warning mb-0">{rangeError}</p>}
        <p className="small muted mb-0">{new Date(view.from).toLocaleString(lang)} – {new Date(view.to).toLocaleString(lang)}</p>
      </div>}
    </div>
    <div className="d-flex flex-column gap-2">
      <button type="button" className="btn btn-sm btn-outline-secondary" onClick={() => { void onCopy().then(ok => { if (!ok) return; setCopied(true); window.setTimeout(() => setCopied(false), 2000); }); }}>{t(copied ? 'monitoring.copied' : 'monitoring.copyLink')}</button>
      <p className="small muted mb-0">{t('monitoring.toolbarHint', { max: MAX_FILTER_DEVICES })}</p>
    </div>
    {!!deviceIds.length && <div className="monitoring-filter-chips">{deviceIds.map(id => {
      const device = devices.find(item => item.id === id);
      const label = device ? deviceLabel(device) : String(id);
      return <button type="button" key={id} className="btn btn-sm btn-outline-secondary" onClick={() => toggle(id)} aria-label={`${t('monitoring.deviceFilterClear')}: ${label}`}>{label} ×</button>;
    })}</div>}
  </div>;
}
function localInput(ms: number) {
  const date = new Date(ms);
  const pad = (value: number) => String(value).padStart(2, '0');
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}`;
}
