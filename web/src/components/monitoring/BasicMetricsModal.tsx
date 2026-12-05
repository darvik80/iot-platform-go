import { useEffect, useState } from 'react';
import { BASIC_METRIC_PRESETS, matchBasicMetric, newWidgetID, WIDGET_TYPES, type Metric, type Widget, type WidgetType } from '../../api/monitoring';
import { useT } from '../../i18n/I18nContext';
import type { Device } from '../../types';
import { isCancelled, type MonitoringRequest } from './hooks';
import { Editor, Field, FormActions, ResourceState } from './Shared';

interface PresetRow {
  id: string;
  labelKey: string;
  checked: boolean;
  detected: boolean;
  key: string;
  type: WidgetType;
  aggregation: Widget['aggregation'];
  min: number;
  max: number;
  color: string;
}

export function BasicMetricsModal({
  devices,
  remainingSlots,
  request,
  onSave,
  onClose,
}: {
  devices: Device[];
  remainingSlots: number;
  request: MonitoringRequest;
  onSave: (widgets: Widget[]) => Promise<void>;
  onClose: () => void;
}) {
  const t = useT();
  const [deviceId, setDeviceId] = useState(devices[0]?.id || 0);
  const [follow, setFollow] = useState(true);
  const [loading, setLoading] = useState(false);
  const [catalogError, setCatalogError] = useState('');
  const [retry, setRetry] = useState(0);
  const [rows, setRows] = useState<PresetRow[]>([]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  useEffect(() => {
    if (!deviceId) {
      setRows([]);
      return;
    }
    const controller = new AbortController();
    setLoading(true);
    setCatalogError('');
    void request<Metric[]>(`/monitoring/metrics?device_id=${deviceId}`, { signal: controller.signal })
      .then(metrics => {
        if (controller.signal.aborted) return;
        const list = metrics || [];
        let anyDetected = false;
        const next: PresetRow[] = BASIC_METRIC_PRESETS.map(preset => {
          const matched = matchBasicMetric(preset, list);
          if (matched) anyDetected = true;
          return {
            id: preset.id,
            labelKey: preset.labelKey,
            checked: !!matched,
            detected: !!matched,
            key: matched ? matched.key : preset.defaultKey,
            type: preset.type,
            aggregation: preset.aggregation,
            min: preset.min,
            max: preset.max,
            color: preset.color,
          };
        });
        if (!anyDetected) {
          for (const r of next) {
            if (r.id === 'cpu' || r.id === 'memory') r.checked = true;
          }
        }
        setRows(next);
      })
      .catch(err => {
        if (!controller.signal.aborted && !isCancelled(err)) {
          setCatalogError(err instanceof Error ? err.message : String(err));
        }
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false);
      });
    return () => controller.abort();
  }, [deviceId, request, retry]);

  const selected = rows.filter(r => r.checked && r.key.trim());
  const deviceName = devices.find(d => d.id === deviceId)?.name || devices.find(d => d.id === deviceId)?.device_id || String(deviceId);

  const patchRow = (id: string, patch: Partial<PresetRow>) => {
    setRows(cur => cur.map(r => (r.id === id ? { ...r, ...patch } : r)));
    setError('');
  };

  const save = async () => {
    if (!deviceId) {
      setError(t('monitoring.chooseDevice'));
      return;
    }
    if (!selected.length) {
      setError(t('monitoring.basic.selectOne'));
      return;
    }
    if (selected.length > remainingSlots) {
      setError(t('monitoring.widgetLimit', { max: remainingSlots }));
      return;
    }
    const widgets: Widget[] = selected.map(r => ({
      id: newWidgetID(),
      title: follow ? t(r.labelKey) : `${deviceName} — ${t(r.labelKey)}`,
      type: r.type,
      sources: [follow
        ? { device_id: 0, key: r.key.trim(), label: t(r.labelKey), color: r.color, repeat: 'device' as const }
        : { device_id: deviceId, key: r.key.trim(), label: `${deviceName}: ${r.key.trim()}`, color: r.color }],
      window_seconds: 3600,
      aggregation: r.type === 'gauge' || r.type === 'stat' ? 'last' : r.aggregation,
      width: 6,
      min: r.min,
      max: r.max,
    }));
    setBusy(true);
    setError('');
    try {
      await onSave(widgets);
      onClose();
    } catch (err) {
      if (!isCancelled(err)) setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Editor title={t('monitoring.basic.title')} busy={busy} onClose={onClose}>
      <form onSubmit={e => { e.preventDefault(); void save(); }}>
        <fieldset disabled={busy}>
          <p className="small muted">{t('monitoring.basic.help')}</p>
          <label className="d-flex align-items-start gap-2 mb-3">
            <input type="checkbox" className="form-check-input mt-1" checked={follow} onChange={e => setFollow(e.target.checked)} />
            <span><span>{t('monitoring.basic.followFilter')}</span><small className="d-block muted">{t('monitoring.basic.followFilterHelp')}</small></span>
          </label>
          <Field label={t(follow ? 'monitoring.sampleDevice' : 'common.device')}>
            <select className="form-select" value={deviceId} onChange={e => setDeviceId(Number(e.target.value))}>
              <option value={0} disabled>{t('monitoring.chooseDevice')}</option>
              {devices.map(d => <option key={d.id} value={d.id}>{d.name || d.device_id}</option>)}
            </select>
          </Field>
          <ResourceState loading={loading} error={catalogError} retry={() => setRetry(v => v + 1)} />
          {!loading && !catalogError && !!rows.length && (
            <div className="monitoring-metric-list">
              {rows.map(row => (
                <div key={row.id} className="d-flex flex-wrap align-items-center gap-2 border-bottom py-2">
                  <label className="d-flex align-items-center gap-2 mb-0" style={{ minWidth: 150 }}>
                    <input
                      type="checkbox"
                      className="form-check-input mt-0"
                      checked={row.checked}
                      onChange={e => patchRow(row.id, { checked: e.target.checked })}
                    />
                    <span>{t(row.labelKey)}</span>
                    {row.detected && <span className="badge badge-info">{t('monitoring.basic.detected')}</span>}
                  </label>
                  <input
                    className="form-control form-control-sm mono"
                    style={{ maxWidth: 170 }}
                    value={row.key}
                    maxLength={128}
                    aria-label={`${t(row.labelKey)} metric key`}
                    onChange={e => patchRow(row.id, { key: e.target.value })}
                  />
                  <select
                    className="form-select form-select-sm"
                    style={{ maxWidth: 140 }}
                    value={row.type}
                    aria-label={`${t(row.labelKey)} widget type`}
                    onChange={e => patchRow(row.id, { type: e.target.value as WidgetType })}
                  >
                    {(Object.keys(WIDGET_TYPES) as WidgetType[]).map(type => (
                      <option key={type} value={type}>{t(WIDGET_TYPES[type].label)}</option>
                    ))}
                  </select>
                </div>
              ))}
            </div>
          )}
        </fieldset>
        {error && <div className="alert alert-danger mt-3" role="alert">{error}</div>}
        <FormActions busy={busy} onClose={onClose} />
      </form>
    </Editor>
  );
}
