import { useEffect, useState } from 'react';
import { AGGREGATIONS, COLORS, MAX_SOURCES, WINDOWS, WIDGET_TYPES, monitoringQueryBody, sourceId, validateSources, validateWidget, type Metric, type QueryResult, type Widget, type WidgetSource, type WidgetType } from '../../api/monitoring';
import type { Device } from '../../types';
import { useLang, useT } from '../../i18n/I18nContext';
import { isCancelled, type MonitoringRequest, useMonitoringResource } from './hooks';
import { Editor, Field, ResourceState } from './Shared';
import { WidgetView } from './WidgetView';

type BindMode = 'devices' | 'dashboard';

export function WidgetWizard({ initial, devices, request, onSave, onClose, colorOffset = 0 }: { initial: Widget; devices: Device[]; request: MonitoringRequest; onSave: (widget: Widget) => Promise<void>; onClose: () => void; colorOffset?: number }) {
  const t = useT();
  const { lang } = useLang();
  const [widget, setWidget] = useState<Widget>(() => ({ ...initial, sources: initial.sources.map(s => ({ ...s })) }));
  const [step, setStep] = useState(0);
  const [bind, setBind] = useState<BindMode>(initial.sources.some(source => source.repeat === 'device') ? 'dashboard' : 'devices');
  const [picked, setPicked] = useState<number[]>(() => {
    const ids = [...new Set(initial.sources.map(source => source.device_id).filter(id => id > 0))];
    return ids.length ? ids : devices[0] ? [devices[0].id] : [];
  });
  const [sampleId, setSampleId] = useState(devices[0]?.id || 0);
  const [deviceQuery, setDeviceQuery] = useState('');
  const [catalog, setCatalog] = useState<Record<number, Metric[]>>({});
  const [loading, setLoading] = useState(true);
  const [catalogError, setCatalogError] = useState('');
  const [retry, setRetry] = useState(0);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const catalogIds = [...new Set((bind === 'dashboard' ? [sampleId] : picked).filter(id => id > 0))].sort((a, b) => a - b);
  const idsKey = JSON.stringify(catalogIds);
  useEffect(() => {
    const controller = new AbortController();
    setLoading(true);
    setCatalogError('');
    const ids = JSON.parse(idsKey) as number[];
    if (!ids.length) { setCatalog({}); setLoading(false); return; }
    void Promise.all(ids.map(async id => [id, await request<Metric[]>(`/monitoring/metrics?device_id=${id}`, { signal: controller.signal }) || []] as const))
      .then(entries => { if (!controller.signal.aborted) setCatalog(Object.fromEntries(entries)); })
      .catch(err => { if (!controller.signal.aborted && !isCancelled(err)) setCatalogError(err instanceof Error ? err.message : String(err)); })
      .finally(() => { if (!controller.signal.aborted) setLoading(false); });
    return () => controller.abort();
  }, [idsKey, request, retry]);
  const kinds: Record<string, Metric['kind']> = {};
  for (const [id, metrics] of Object.entries(catalog)) {
    for (const metric of metrics) {
      kinds[sourceId({ device_id: Number(id), key: metric.key })] = metric.kind;
      kinds[sourceId({ device_id: 0, key: metric.key, repeat: 'device' })] = metric.kind;
    }
  }
  const validation = validateWidget(widget, kinds);
  const previewDevices = widget.sources.some(source => source.repeat === 'device') ? catalogIds.slice(0, 1) : [];
  const preview = useMonitoringResource<QueryResult>(request, step === 2 ? '/monitoring/query' : null, 0, false, monitoringQueryBody(widget, previewDevices));
  const change = (patch: Partial<Widget>) => { setWidget(current => ({ ...current, ...patch })); setError(''); };
  const deviceName = (id: number) => devices.find(device => device.id === id)?.name || devices.find(device => device.id === id)?.device_id || String(id);
  const rows = metricRows(bind === 'dashboard' ? [sampleId] : picked, catalog);
  const missing = widget.sources.some(source => !kinds[sourceId(source)]);
  const sourceError = validateSources(widget.sources) || (missing ? 'monitoring.validation.metric' : '');
  const switchBind = (next: BindMode) => {
    if (next === bind) return;
    setBind(next);
    change({ sources: [] });
  };
  const toggleDevice = (id: number) => {
    const next = picked.includes(id) ? picked.filter(deviceId => deviceId !== id) : [...picked, id];
    setPicked(next);
    change({ sources: widget.sources.filter(source => source.repeat === 'device' || next.includes(source.device_id)) });
  };
  const toggleMetric = (row: MetricRow) => {
    if (bind === 'dashboard') {
      const exists = widget.sources.some(source => source.repeat === 'device' && source.key === row.key);
      change({ sources: exists
        ? widget.sources.filter(source => !(source.repeat === 'device' && source.key === row.key))
        : widget.sources.length >= MAX_SOURCES ? widget.sources : [...widget.sources, { device_id: 0, key: row.key, label: row.key, color: COLORS[(colorOffset + widget.sources.length) % COLORS.length], repeat: 'device' }] });
      return;
    }
    const has = (id: number) => widget.sources.some(source => source.repeat !== 'device' && source.device_id === id && source.key === row.key);
    if (row.deviceIds.length > 0 && row.deviceIds.every(has)) {
      change({ sources: widget.sources.filter(source => !(source.repeat !== 'device' && source.key === row.key && row.deviceIds.includes(source.device_id))) });
      return;
    }
    const next = [...widget.sources];
    for (const id of row.deviceIds) {
      if (has(id) || next.some(source => source.repeat !== 'device' && source.device_id === id && source.key === row.key)) continue;
      if (next.length >= MAX_SOURCES) break;
      next.push({ device_id: id, key: row.key, label: picked.length > 1 ? `${deviceName(id)}: ${row.key}` : row.key, color: COLORS[(colorOffset + next.length) % COLORS.length] });
    }
    change({ sources: next });
  };
  const next = () => {
    const problem = step === 0 ? sourceError : validation;
    if (problem) { setError(t(problem)); return; }
    setError(''); setStep(current => current + 1);
  };
  const save = async () => {
    if (validation || !preview.data || preview.loading || preview.error) return;
    setBusy(true); setError('');
    try { await onSave({ ...widget, title: widget.title.trim() }); onClose(); }
    catch (err) { if (!isCancelled(err)) setError(err instanceof Error ? err.message : String(err)); }
    finally { setBusy(false); }
  };
  const needle = deviceQuery.trim().toLowerCase();
  const visibleDevices = devices.filter(device => !needle || `${device.name} ${device.device_id} ${device.product_id}`.toLowerCase().includes(needle));
  return <Editor title={t(initial.title ? 'monitoring.editWidget' : 'monitoring.addWidget')} busy={busy} onClose={onClose}>
    <ol className="monitoring-steps mb-4">{['sources', 'configure', 'preview'].map((name, index) => <li key={name} className={step === index ? 'active' : ''} aria-current={step === index ? 'step' : undefined}>{t(`monitoring.step.${name}`)}</li>)}</ol>
    <form onSubmit={e => { e.preventDefault(); if (step < 2) next(); else void save(); }}>
      <fieldset disabled={busy}>
        {step === 0 && <>
          <div className="btn-group mb-3" role="group" aria-label={t('monitoring.bind.devices')}>
            <button type="button" className={`btn btn-sm ${bind === 'dashboard' ? 'btn-primary' : 'btn-outline-secondary'}`} onClick={() => switchBind('dashboard')}>{t('monitoring.bind.dashboard')}</button>
            <button type="button" className={`btn btn-sm ${bind === 'devices' ? 'btn-primary' : 'btn-outline-secondary'}`} onClick={() => switchBind('devices')}>{t('monitoring.bind.devices')}</button>
          </div>
          <p className="small muted">{t(bind === 'dashboard' ? 'monitoring.bind.dashboardHelp' : 'monitoring.bind.devicesHelp', { max: MAX_SOURCES })}</p>
          {bind === 'dashboard' ? <Field label={t('monitoring.sampleDevice')}><select className="form-select" value={sampleId} onChange={e => setSampleId(Number(e.target.value))}>
            <option value={0} disabled>{t('monitoring.chooseDevice')}</option>{devices.map(device => <option key={device.id} value={device.id}>{device.name || device.device_id}</option>)}
          </select></Field> : <>
            <Field label={t('monitoring.deviceSearch')}><input className="form-control" value={deviceQuery} placeholder={t('monitoring.deviceFilterSearch')} onChange={e => setDeviceQuery(e.target.value)} /></Field>
            {picked.length > MAX_SOURCES && <p className="small text-warning">{t('monitoring.bind.tooManyDevices', { max: MAX_SOURCES })}</p>}
            <div className="monitoring-metric-list mb-3">{visibleDevices.map(device => <label key={device.id} className="d-flex align-items-start gap-2 border-bottom py-2 mb-0">
              <input type="checkbox" className="form-check-input mt-1" checked={picked.includes(device.id)} onChange={() => toggleDevice(device.id)} />
              <span><span>{device.name || device.device_id}</span>{device.name && <small className="d-block muted mono">{device.device_id}</small>}</span>
            </label>)}{!visibleDevices.length && <p className="muted mb-0">{t('monitoring.deviceFilterEmpty')}</p>}</div>
          </>}
          <ResourceState loading={loading} error={catalogError} retry={() => setRetry(v => v + 1)} />
          {!loading && !catalogError && !rows.length && <p className="muted">{t('monitoring.noMetrics')}</p>}
          {!loading && !catalogError && <div className="monitoring-metric-list">{rows.map(row => {
            const checked = metricChecked(widget.sources, row, bind);
            const adds = row.deviceIds.filter(id => !widget.sources.some(source => source.repeat !== 'device' && source.device_id === id && source.key === row.key)).length;
            const blocked = !checked && (bind === 'dashboard' ? widget.sources.length >= MAX_SOURCES : widget.sources.length + adds > MAX_SOURCES);
            return <label key={row.key} className="d-flex align-items-start gap-2 border-bottom py-2">
              <input type="checkbox" className="form-check-input" checked={checked} disabled={blocked} onChange={() => toggleMetric(row)} />
              <span><span className="mono">{row.key}</span> <span className="badge badge-info">{t(`monitoring.metricKind.${row.kind}`)}</span>
                {bind === 'devices' && picked.length > 1 && <small className="d-block muted">{t('monitoring.metricDevices', { count: row.deviceIds.length })}</small>}
                <small className="d-block muted">{t('monitoring.lastSeen')}: {new Date(row.lastSeen).toLocaleString(lang)}</small></span>
            </label>;
          })}</div>}
          <div className="small muted mt-3">{t('monitoring.selectedSources', { count: widget.sources.length, max: MAX_SOURCES })}</div>
          <ul className="list-unstyled mt-2">{widget.sources.map(source => <li key={sourceId(source)} className="d-flex align-items-center justify-content-between gap-2 mb-1"><span>{source.repeat === 'device' ? source.key : source.label || source.key}</span><button type="button" className="btn btn-sm btn-outline-danger" aria-label={`${t('common.delete')}: ${source.label || source.key}`} onClick={() => change({ sources: widget.sources.filter(item => sourceId(item) !== sourceId(source)) })}>{t('common.delete')}</button></li>)}</ul>
        </>}
        {step === 1 && <>
          <Field label={t('monitoring.widgetTitle')}><input className="form-control" autoFocus required maxLength={100} value={widget.title} onChange={e => change({ title: e.target.value })} /></Field>
          <div className="row"><div className="col-sm-6"><Field label={t('monitoring.widgetType')}><select className="form-select" value={widget.type} onChange={e => change({ type: e.target.value as WidgetType })}>{(Object.keys(WIDGET_TYPES) as WidgetType[]).map(type => <option key={type} value={type}>{t(WIDGET_TYPES[type].label)}</option>)}</select></Field></div>
          <div className="col-sm-6"><Field label={t('monitoring.window')}><select className="form-select" value={widget.window_seconds} onChange={e => change({ window_seconds: Number(e.target.value) })}>{!WINDOWS.some(w => w === widget.window_seconds) && <option value={widget.window_seconds}>{t('monitoring.seconds', { count: widget.window_seconds })}</option>}{WINDOWS.map(seconds => <option key={seconds} value={seconds}>{t(`monitoring.window.${seconds}`)}</option>)}</select></Field></div></div>
          <div className="row"><div className="col-sm-6"><Field label={t('monitoring.aggregation')} hint={t('monitoring.numericHelp')}><select className="form-select" value={widget.aggregation} onChange={e => change({ aggregation: e.target.value as Widget['aggregation'] })}>{AGGREGATIONS.map(a => <option key={a} value={a}>{t(`monitoring.aggregation.${a}`)}</option>)}</select></Field></div>
          <div className="col-sm-6"><Field label={t('monitoring.width')}><select className="form-select" value={widget.width} onChange={e => change({ width: Number(e.target.value) as 6 | 12 })}><option value={6}>{t('monitoring.halfWidth')}</option><option value={12}>{t('monitoring.fullWidth')}</option></select></Field></div>
          <div className="col-sm-6"><Field label={t('monitoring.section')} hint={t('monitoring.sectionHelp')}><input className="form-control" maxLength={40} value={widget.section || ''} onChange={e => change({ section: e.target.value })} /></Field></div></div>
          <div className="row"><div className="col-sm-6"><Field label={t('monitoring.unit')}><input className="form-control" maxLength={16} value={widget.unit || ''} placeholder="°C" onChange={e => change({ unit: e.target.value })} /></Field></div>
          <div className="col-sm-6"><Field label={t('monitoring.decimals')}><select className="form-select" value={widget.decimals ?? ''} onChange={e => change({ decimals: e.target.value === '' ? undefined : Number(e.target.value) })}><option value="">{t('monitoring.decimals.auto')}</option>{[0, 1, 2, 3, 4, 5, 6].map(digits => <option key={digits} value={digits}>{digits}</option>)}</select></Field></div></div>
          <div className="mb-3"><div className="d-flex justify-content-between align-items-center gap-2"><span className="form-label mb-0">{t('monitoring.thresholds')}</span><button type="button" className="btn btn-sm btn-outline-secondary" disabled={(widget.thresholds?.length || 0) >= 4} onClick={() => change({ thresholds: [...(widget.thresholds || []), { value: 0, color: '#e6a23c' }] })}>{t('monitoring.addThreshold')}</button></div>
            <p className="small muted">{t('monitoring.thresholdsHelp')}</p>
            {(widget.thresholds || []).map((band, index) => <div className="row align-items-center mb-2" key={index}><div className="col-7"><input className="form-control" type="number" step="any" aria-label={t('monitoring.thresholds')} value={Number.isNaN(band.value) ? '' : band.value} onChange={e => change({ thresholds: widget.thresholds?.map((item, itemIndex) => itemIndex === index ? { ...item, value: e.target.valueAsNumber } : item) })} /></div><div className="col-3"><input className="form-control form-control-color" type="color" aria-label={t('monitoring.color')} value={band.color} onChange={e => change({ thresholds: widget.thresholds?.map((item, itemIndex) => itemIndex === index ? { ...item, color: e.target.value } : item) })} /></div><div className="col-2"><button type="button" className="btn btn-sm btn-outline-danger" aria-label={t('common.delete')} onClick={() => change({ thresholds: widget.thresholds?.filter((_, itemIndex) => itemIndex !== index) })}>{t('common.delete')}</button></div></div>)}
          </div>
          {WIDGET_TYPES[widget.type].view === 'gauge' && <div className="row">{(['min', 'max'] as const).map(key => <div className="col-sm-6" key={key}><Field label={t(`monitoring.${key}`)}><input className="form-control" type="number" step="any" required value={Number.isNaN(widget[key]) ? '' : widget[key]} onChange={e => change({ [key]: e.target.valueAsNumber })} /></Field></div>)}</div>}
          {widget.sources.map((source, i) => <div className="row align-items-start" key={sourceId(source)}><div className="col-9"><Field label={`${t('monitoring.label')}: ${source.key}`}><input className="form-control" value={source.label} maxLength={100} onChange={e => change({ sources: widget.sources.map((s, index) => index === i ? { ...s, label: e.target.value } : s) })} /></Field></div><div className="col-3"><Field label={t('monitoring.color')}><input className="form-control form-control-color" type="color" value={source.color} onChange={e => change({ sources: widget.sources.map((s, index) => index === i ? { ...s, color: e.target.value } : s) })} /></Field></div></div>)}
          {validation && <p className="small text-warning" role="status">{t(validation)}</p>}
        </>}
        {step === 2 && <><h3 className="h6">{widget.title}</h3><p className="small muted">{t(widget.sources.some(source => source.repeat === 'device') ? 'monitoring.previewFilterHelp' : 'monitoring.previewHelp')}</p><ResourceState loading={preview.loading} error={preview.error} retry={preview.reload} />{preview.data && <WidgetView widget={widget} result={preview.data} />}</>}
      </fieldset>
      {error && <div className="alert alert-danger mt-3" role="alert">{error}</div>}
      <div className="d-flex justify-content-between gap-2 mt-4">
        <button type="button" className="btn btn-outline-secondary" disabled={busy} onClick={onClose}>{t('common.cancel')}</button>
        <div className="d-flex gap-2">{step > 0 && <button type="button" className="btn btn-outline-secondary" disabled={busy} onClick={() => { setError(''); setStep(v => v - 1); }}>{t('common.back')}</button>}
        <button type="submit" className="btn btn-primary" disabled={busy || (step === 0 && (loading || !!catalogError || !!sourceError)) || (step === 1 && !!validation) || (step === 2 && (!preview.data || preview.loading || !!preview.error))}>{busy ? t('common.loading') : t(step === 2 ? 'common.save' : 'monitoring.next')}</button></div>
      </div>
    </form>
  </Editor>;
}

interface MetricRow { key: string; kind: Metric['kind']; lastSeen: number; deviceIds: number[] }

function metricRows(deviceIds: number[], catalog: Record<number, Metric[]>): MetricRow[] {
  const rows = new Map<string, MetricRow>();
  for (const id of deviceIds) {
    for (const metric of catalog[id] || []) {
      const row = rows.get(metric.key) || { key: metric.key, kind: metric.kind, lastSeen: 0, deviceIds: [] };
      if (!row.deviceIds.includes(id)) row.deviceIds.push(id);
      row.lastSeen = Math.max(row.lastSeen, metric.last_seen);
      rows.set(metric.key, row);
    }
  }
  return [...rows.values()].sort((a, b) => a.key.localeCompare(b.key));
}

function metricChecked(sources: WidgetSource[], row: MetricRow, bind: BindMode) {
  if (bind === 'dashboard') return sources.some(source => source.repeat === 'device' && source.key === row.key);
  return row.deviceIds.length > 0 && row.deviceIds.every(id => sources.some(source => source.repeat !== 'device' && source.device_id === id && source.key === row.key));
}
