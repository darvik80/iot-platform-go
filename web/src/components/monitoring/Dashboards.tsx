import { useEffect, useRef, useState } from 'react';
import { useSearchParams } from 'react-router-dom';
import { applyDashboardSearch, createWidget, duplicateWidget, loadDashboardView, MAX_WIDGETS, moveWidget, newWidgetID, parseDashboardSearch, reorderWidgets, saveDashboardView, spreadWidgetColors, type AlertRule, type DashboardViewState, type MonitoringDashboard, type Widget } from '../../api/monitoring';
import { useT } from '../../i18n/I18nContext';
import type { Device } from '../../types';
import { isCancelled, type MonitoringRequest, useMonitoringResource } from './hooks';
import { BasicMetricsModal } from './BasicMetricsModal';
import { DashboardToolbar } from './DashboardToolbar';
import { Editor, Field, FormActions, ResourceState } from './Shared';
import { WidgetQuery } from './WidgetView';
import { WidgetWizard } from './WidgetWizard';

export function Dashboards({ request, writable, devices, devicesReady, refresh }: { request: MonitoringRequest; writable: boolean; devices: Device[]; devicesReady: boolean; refresh: number }) {
  const t = useT();
  const [params, setParams] = useSearchParams();
  const list = useMonitoringResource<MonitoringDashboard[]>(request, '/monitoring/dashboards', refresh);
  const [selected, setSelected] = useState<number | null>(() => parseDashboardSearch(params).dashboardId ?? null);
  const [creating, setCreating] = useState(false);
  const dashboards = list.data || [];
  const id = dashboards.find(d => d.id === selected)?.id ?? dashboards[0]?.id;
  const replace = (dashboard: MonitoringDashboard) => list.setData(current => (current || []).map(d => d.id === dashboard.id ? dashboard : d));
  return <>
    <div className="d-flex align-items-end flex-wrap gap-2 mb-3">
      {!!dashboards.length && <div className="flex-grow-1"><label className="form-label" htmlFor="monitoring-dashboard">{t('monitoring.dashboard')}</label><select id="monitoring-dashboard" className="form-select" value={id} onChange={e => {
        const nextId = Number(e.target.value);
        setSelected(nextId);
        setParams(current => { const next = new URLSearchParams(current); next.set('dashboard', String(nextId)); next.delete('devices'); next.delete('range'); next.delete('from'); next.delete('to'); return next; }, { replace: true });
      }}>{dashboards.map(d => <option key={d.id} value={d.id}>{d.name}</option>)}</select></div>}
      {writable && <button className="btn btn-primary" onClick={() => setCreating(true)}>{t('monitoring.createDashboard')}</button>}
    </div>
    <ResourceState loading={list.loading} error={list.error} retry={list.reload} />
    {!list.loading && !list.error && !dashboards.length && <div className="panel text-center py-5"><h2 className="h5">{t('monitoring.noDashboards')}</h2><p className="muted mb-0">{t(writable ? 'monitoring.createDashboardHint' : 'monitoring.viewerDashboardHint')}</p></div>}
    {id != null && <DashboardDetail key={id} id={id} request={request} devices={devices} devicesReady={devicesReady} writable={writable} refresh={refresh} onChange={replace} onDelete={() => { list.setData(current => (current || []).filter(d => d.id !== id)); setSelected(current => current === id ? null : current); }} />}
    {creating && writable && <NameEditor title={t('monitoring.createDashboard')} initial="" onClose={() => setCreating(false)} onSave={async name => {
      const dashboard = await request<MonitoringDashboard>('/monitoring/dashboards', { method: 'POST', body: JSON.stringify({ name, widgets: [] }) });
      list.setData(current => [...(current || []), dashboard]); setSelected(dashboard.id);
    }} />}
  </>;
}
function DashboardDetail({ id, request, devices, devicesReady, writable, refresh, onChange, onDelete }: { id: number; request: MonitoringRequest; devices: Device[]; devicesReady: boolean; writable: boolean; refresh: number; onChange: (dashboard: MonitoringDashboard) => void; onDelete: () => void }) {
  const t = useT();
  const [params, setParams] = useSearchParams();
  const resource = useMonitoringResource<MonitoringDashboard>(request, `/monitoring/dashboards/${id}`, refresh);
  const rules = useMonitoringResource<AlertRule[]>(request, '/monitoring/rules', refresh);
  const [view, setView] = useState<DashboardViewState>(() => {
    const parsed = parseDashboardSearch(params);
    return parsed.view && parsed.dashboardId === id ? parsed.view : loadDashboardView(id);
  });
  const [collapsed, setCollapsed] = useState<string[]>([]);
  const [dropTarget, setDropTarget] = useState('');
  const paramsRef = useRef(params);
  paramsRef.current = params;
  useEffect(() => {
    if (!devicesReady) return;
    const known = new Set(devices.map(device => device.id));
    setView(current => {
      const deviceIds = current.deviceIds.filter(deviceId => known.has(deviceId));
      if (deviceIds.length === current.deviceIds.length) return current;
      const next = { ...current, deviceIds };
      saveDashboardView(id, next);
      return next;
    });
  }, [devices, devicesReady, id]);
  const updateView = (patch: Partial<DashboardViewState>) => setView(current => {
    const next = { ...current, ...patch };
    saveDashboardView(id, next);
    return next;
  });
  useEffect(() => {
    const next = applyDashboardSearch(paramsRef.current, id, view);
    if (next.toString() !== paramsRef.current.toString()) setParams(next, { replace: true });
  }, [view, id, setParams]);
  const copyLink = async () => {
    const next = applyDashboardSearch(paramsRef.current, id, view);
    const url = `${window.location.origin}${window.location.pathname}?${next.toString()}`;
    try { await navigator.clipboard.writeText(url); return true; } catch { return false; }
  };
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [editing, setEditing] = useState<{ widget: Widget; dashboard: MonitoringDashboard } | null>(null);
  const [addingBasic, setAddingBasic] = useState<MonitoringDashboard | null>(null);
  const [renaming, setRenaming] = useState<MonitoringDashboard | null>(null);
  const dashboard = resource.data;
  const sections = widgetSections(dashboard?.widgets || []);
  const painted = new Map(spreadWidgetColors(dashboard?.widgets || []).map(item => [item.id, item]));
  const absolute = view.from > 0 && view.to > view.from ? { from: view.from, to: view.to } : undefined;
  const update = async (next: MonitoringDashboard) => {
    if (!writable || busy) return;
    setBusy(true); setError('');
    try {
      const saved = await request<MonitoringDashboard>(`/monitoring/dashboards/${id}`, { method: 'PUT', body: JSON.stringify(next) });
      resource.setData(saved); onChange(saved);
    } finally { setBusy(false); }
  };
  const action = (next: MonitoringDashboard) => { void update(next).catch(err => { if (!isCancelled(err)) setError(err instanceof Error ? err.message : String(err)); }); };
  const remove = async () => {
    if (!dashboard || !writable || busy || !window.confirm(t('monitoring.deleteDashboardConfirm', { name: dashboard.name }))) return;
    setBusy(true); setError('');
    try { await request(`/monitoring/dashboards/${id}`, { method: 'DELETE' }); onDelete(); }
    catch (err) { if (!isCancelled(err)) setError(err instanceof Error ? err.message : String(err)); }
    finally { setBusy(false); }
  };
  return <>
    <ResourceState loading={resource.loading} error={resource.error} retry={resource.reload} />
    {error && <div className="alert alert-danger" role="alert">{error}<p className="small mb-0 mt-1">{t('monitoring.conflictHint')}</p><button className="btn btn-sm btn-outline-light mt-2" disabled={busy} onClick={() => { setError(''); resource.reload(); }}>{t('common.refresh')}</button></div>}
    {dashboard && <>
      <div className="d-flex flex-wrap align-items-center justify-content-between gap-2 mb-3"><h2 className="h5 mb-0 text-break">{dashboard.name}</h2>
        {writable && <div className="d-flex gap-2 flex-wrap">
          <button className="btn btn-sm btn-outline-secondary" disabled={busy} onClick={() => setRenaming(dashboard)}>{t('monitoring.rename')}</button>
          <button className="btn btn-sm btn-outline-danger" disabled={busy} onClick={() => { void remove(); }}>{t('common.delete')}</button>
          <button className="btn btn-sm btn-outline-primary" disabled={busy || dashboard.widgets.length >= MAX_WIDGETS || !devices.length} onClick={() => setAddingBasic(dashboard)}>{t('monitoring.basic.button')}</button>
          <button className="btn btn-sm btn-primary" disabled={busy || dashboard.widgets.length >= MAX_WIDGETS} onClick={() => setEditing({ widget: createWidget(newWidgetID()), dashboard })}>{t('monitoring.addWidget')}</button>
        </div>}
      </div>
      <DashboardToolbar devices={devices} view={view} onDeviceIds={deviceIds => updateView({ deviceIds })} onView={updateView} onCopy={copyLink} />
      {dashboard.widgets.length >= MAX_WIDGETS && <p className="small muted">{t('monitoring.widgetLimit', { max: MAX_WIDGETS })}</p>}
      {!dashboard.widgets.length && <div className="panel muted py-5 text-center">{t('monitoring.noWidgets')}</div>}
      {sections.map(section => {
        const hidden = section.name !== '' && collapsed.includes(section.name);
        return <div key={section.name || 'default'} className="mb-3">
          {section.name && <button type="button" className="monitoring-section" aria-expanded={!hidden} onClick={() => setCollapsed(current => current.includes(section.name) ? current.filter(name => name !== section.name) : [...current, section.name])}>{section.name}</button>}
          {!hidden && <div className="row g-3">{section.widgets.map(({ widget, index }) => <div className={widget.width === 12 ? 'col-12' : 'col-12 col-xl-6'} key={widget.id}
            onDragOver={event => { if (!writable) return; event.preventDefault(); setDropTarget(widget.id); }}
            onDragLeave={() => setDropTarget(current => current === widget.id ? '' : current)}
            onDrop={event => { event.preventDefault(); setDropTarget(''); const fromId = event.dataTransfer.getData('text/plain'); if (fromId) action({ ...dashboard, widgets: reorderWidgets(dashboard.widgets, fromId, widget.id) }); }}>
            <section className={`panel h-100 mb-0 monitoring-widget${dropTarget === widget.id ? ' is-drop-target' : ''}`} aria-label={widget.title}>
              <div className="d-flex align-items-start justify-content-between gap-2 mb-3"><h3 className="h6 text-break mb-0">{widget.title}</h3>
                {writable && <div className="d-flex flex-wrap justify-content-end gap-1">
                  <button type="button" className="btn btn-sm btn-outline-secondary monitoring-drag" draggable aria-label={t('monitoring.drag')} title={t('monitoring.drag')} onDragStart={event => { event.dataTransfer.setData('text/plain', widget.id); event.dataTransfer.effectAllowed = 'move'; }}>⋮⋮</button>
                  <button className="btn btn-sm btn-outline-secondary" disabled={busy || index === 0} title={t('monitoring.moveUp')} aria-label={`${t('monitoring.moveUp')}: ${widget.title}`} onClick={() => action({ ...dashboard, widgets: moveWidget(dashboard.widgets, index, -1) })}>↑</button>
                  <button className="btn btn-sm btn-outline-secondary" disabled={busy || index === dashboard.widgets.length - 1} title={t('monitoring.moveDown')} aria-label={`${t('monitoring.moveDown')}: ${widget.title}`} onClick={() => action({ ...dashboard, widgets: moveWidget(dashboard.widgets, index, 1) })}>↓</button>
                  <button className="btn btn-sm btn-outline-secondary" disabled={busy} onClick={() => action({ ...dashboard, widgets: dashboard.widgets.map(w => w.id === widget.id ? { ...w, width: w.width === 6 ? 12 : 6 } : w) })}>{t(widget.width === 6 ? 'monitoring.fullWidth' : 'monitoring.halfWidth')}</button>
                  <button className="btn btn-sm btn-outline-secondary" disabled={busy || dashboard.widgets.length >= MAX_WIDGETS} onClick={() => action({ ...dashboard, widgets: duplicateWidget(dashboard.widgets, widget.id, t('monitoring.copySuffix')) })}>{t('monitoring.duplicate')}</button>
                  <button className="btn btn-sm btn-outline-secondary" disabled={busy} onClick={() => setEditing({ widget, dashboard })}>{t('common.edit')}</button>
                  <button className="btn btn-sm btn-outline-danger" disabled={busy} aria-label={`${t('common.delete')}: ${widget.title}`} onClick={() => { if (window.confirm(t('monitoring.deleteWidgetConfirm', { name: widget.title }))) action({ ...dashboard, widgets: dashboard.widgets.filter(w => w.id !== widget.id) }); }}>{t('common.delete')}</button>
                </div>}
              </div>
              <WidgetQuery key={JSON.stringify(painted.get(widget.id) ?? widget)} widget={painted.get(widget.id) ?? widget} request={request} refresh={refresh} deviceIds={view.deviceIds} windowSeconds={view.windowSeconds} absolute={absolute} rules={rules.data || []} />
            </section>
          </div>)}</div>}
        </div>;
      })}
    </>}
    {renaming && writable && <NameEditor initial={renaming.name} title={t('monitoring.rename')} onClose={() => setRenaming(null)} onSave={name => update({ ...renaming, name })} />}
    {addingBasic && writable && <BasicMetricsModal devices={devices} remainingSlots={MAX_WIDGETS - addingBasic.widgets.length} request={request} onClose={() => setAddingBasic(null)} onSave={widgets => update({ ...addingBasic, widgets: [...addingBasic.widgets, ...widgets] })} />}
    {editing && writable && <WidgetWizard initial={editing.widget} colorOffset={editing.dashboard.widgets.some(item => item.id === editing.widget.id) ? 0 : editing.dashboard.widgets.reduce((count, item) => count + item.sources.length, 0)} devices={devices} request={request} onClose={() => setEditing(null)} onSave={widget => {
      const base = editing.dashboard;
      const exists = base.widgets.some(w => w.id === widget.id);
      return update({ ...base, widgets: exists ? base.widgets.map(w => w.id === widget.id ? widget : w) : [...base.widgets, widget] });
    }} />}
  </>;
}
function widgetSections(widgets: Widget[]) {
  const order: string[] = [];
  const groups = new Map<string, { widget: Widget; index: number }[]>();
  widgets.forEach((widget, index) => {
    const name = widget.section?.trim() || '';
    if (!groups.has(name)) { groups.set(name, []); order.push(name); }
    groups.get(name)!.push({ widget, index });
  });
  return order.map(name => ({ name, widgets: groups.get(name) || [] }));
}
function NameEditor({ initial, title, onSave, onClose }: { initial: string; title: string; onSave: (name: string) => Promise<void>; onClose: () => void }) {
  const t = useT();
  const [name, setName] = useState(initial);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const save = async () => {
    if (!name.trim()) { setError(t('monitoring.validation.title')); return; }
    setBusy(true); setError('');
    try { await onSave(name.trim()); onClose(); }
    catch (err) { if (!isCancelled(err)) setError(err instanceof Error ? err.message : String(err)); }
    finally { setBusy(false); }
  };
  return <Editor title={title} busy={busy} onClose={onClose}><form onSubmit={e => { e.preventDefault(); void save(); }}>
    <Field label={t('common.name')}><input autoFocus className="form-control" value={name} onChange={e => setName(e.target.value)} maxLength={100} required disabled={busy} /></Field>
    {error && <div className="alert alert-danger" role="alert">{error}<p className="small mb-0">{t('monitoring.conflictHint')}</p></div>}
    <FormActions busy={busy} onClose={onClose} />
  </form></Editor>;
}
