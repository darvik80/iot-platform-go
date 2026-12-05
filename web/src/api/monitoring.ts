// This registry is the source of truth for wizard choices, validation and rendering.
export const WIDGET_TYPES = {
  line: { label: 'monitoring.type.line', numericOnly: true, view: 'chart', bars: false },
  bar: { label: 'monitoring.type.bar', numericOnly: true, view: 'chart', bars: true },
  stat: { label: 'monitoring.type.stat', numericOnly: false, view: 'stat', bars: false },
  gauge: { label: 'monitoring.type.gauge', numericOnly: true, view: 'gauge', bars: false },
  table: { label: 'monitoring.type.table', numericOnly: false, view: 'table', bars: false },
} as const;
export type WidgetType = keyof typeof WIDGET_TYPES;
export const AGGREGATIONS = ['avg', 'min', 'max', 'sum', 'last'] as const;
export const WINDOWS = [300, 900, 3600, 21600, 86400, 604800] as const;
export const COLORS = ['#3d9cf0', '#3ecf8e', '#e6a23c', '#f07178', '#b69cff', '#46c9d4', '#ed91c1', '#b9c96c', '#ff8a5b', '#7aa2ff', '#5dcaa5', '#e36bb0', '#d2b15a', '#8fd0ff', '#c084fc', '#f0a3a3'];
export const MAX_SOURCES = 8;
export const MAX_WIDGETS = 24;
export const MAX_FILTER_DEVICES = 32;
export const RULE_KINDS = ['threshold', 'no_data', 'offline'] as const;
export const CHANNEL_KINDS = ['email', 'telegram'] as const;
export interface Scope {
  type: 'device' | 'group' | 'product' | 'tag';
  device_id?: number;
  group_id?: number;
  product_id?: number;
  tag?: string;
}
export interface Metric { key: string; kind: 'number' | 'boolean' | 'text'; last_seen: number }
export interface WidgetSource { device_id: number; key: string; label: string; color: string; scope?: Scope; repeat?: 'device' }
export interface WidgetThreshold { value: number; color: string }
export interface Widget {
  id: string;
  title: string;
  type: WidgetType;
  sources: WidgetSource[];
  window_seconds: number;
  aggregation: typeof AGGREGATIONS[number];
  width: 6 | 12;
  min: number;
  max: number;
  unit?: string;
  decimals?: number;
  thresholds?: WidgetThreshold[];
  section?: string;
}
export interface MonitoringDashboard { id: number; account_id: number; name: string; version: number; widgets: Widget[] }
export interface Point { ts: number; value: number | string | boolean | null }
export interface Series extends WidgetSource { points: Point[] }
export interface QueryResult { from: number; to: number; series: Series[] }
export interface AlertRule {
  id: number; account_id: number; name: string; device_id: number; metric: string;
  kind: typeof RULE_KINDS[number]; operator: 'gt' | 'lt'; threshold: number; recovery: number;
  for_seconds: number; missing_seconds: number; cooldown_seconds: number; enabled: boolean;
  channel_ids: number[]; state: string; since: number; scope?: Scope;
}
export type RuleInput = Omit<AlertRule, 'id' | 'account_id' | 'state' | 'since'>;
export interface Channel {
  id: number; account_id: number; name: string; kind: typeof CHANNEL_KINDS[number];
  destination: string; enabled: boolean; has_secret: boolean;
}
export interface ChannelInput { name: string; kind: Channel['kind']; destination: string; enabled: boolean; secret?: string }
export interface AlertEvent { id: number; rule_id: number; name: string; state: string; message: string; created_at: number }
export interface Delivery { id: number; event_id: number; channel_id: number; status: string; attempts: number; last_error: string; next_attempt: number }

export function monitoringPermissions(membership: { role: string; account_status?: string; status?: string } | null) {
  const admin = membership?.role === 'admin';
  const writable = !!membership && membership.account_status !== 'suspended' && (!membership.status || membership.status === 'active');
  return { readChannels: admin, writeRules: admin && writable, writeDashboards: writable && (admin || membership?.role === 'operator') };
}
export function sourceId(source: Pick<WidgetSource, 'device_id' | 'key' | 'repeat'>) {
  return JSON.stringify([source.repeat || '', source.device_id, source.key]);
}
export function followsDashboard(source: Pick<WidgetSource, 'repeat'>) {
  return source.repeat === 'device';
}
export function hiddenByDeviceFilter(widget: Widget, deviceIds: number[]) {
  if (!deviceIds.length || widget.sources.some(source => followsDashboard(source) || (source.scope && source.scope.type && source.scope.type !== 'device'))) return false;
  return widget.sources.length > 0 && widget.sources.every(source => !deviceIds.includes(source.device_id));
}
export function monitoringQueryBody(widget: Widget, deviceIds: number[] = [], windowSeconds = 0, absolute?: { from: number; to: number }) {
  const ranged = absolute != null && absolute.from > 0 && absolute.to > absolute.from ? absolute : undefined;
  return JSON.stringify({
    widget,
    ...(deviceIds.length ? { device_ids: deviceIds.slice(0, MAX_FILTER_DEVICES) } : {}),
    ...(ranged ? { from: ranged.from, to: ranged.to } : windowSeconds ? { window_seconds: windowSeconds } : {}),
  });
}
export interface DashboardViewState { deviceIds: number[]; windowSeconds: number; from: number; to: number }
export const RANGE_TOKENS: Record<string, number> = { 'now-5m': 300, 'now-15m': 900, 'now-1h': 3600, 'now-6h': 21600, 'now-24h': 86400, 'now-7d': 604800 };
const RANGE_BY_SECONDS = Object.fromEntries(Object.entries(RANGE_TOKENS).map(([token, seconds]) => [seconds, token])) as Record<number, string>;
export function emptyDashboardView(): DashboardViewState {
  return { deviceIds: [], windowSeconds: 0, from: 0, to: 0 };
}
export function loadDashboardView(id: number): DashboardViewState {
  const empty = emptyDashboardView();
  try {
    const raw = globalThis.localStorage?.getItem(`monitoring-view:${id}`);
    if (!raw) return empty;
    const parsed = JSON.parse(raw) as Partial<DashboardViewState>;
    const deviceIds = Array.isArray(parsed.deviceIds)
      ? parsed.deviceIds.filter(deviceId => Number.isSafeInteger(deviceId) && deviceId > 0).slice(0, MAX_FILTER_DEVICES)
      : [];
    const windowSeconds = (WINDOWS as readonly number[]).includes(Number(parsed.windowSeconds)) ? Number(parsed.windowSeconds) : 0;
    const from = Number(parsed.from);
    const to = Number(parsed.to);
    return { deviceIds, windowSeconds, from: Number.isSafeInteger(from) && from > 0 ? from : 0, to: Number.isSafeInteger(to) && to > 0 ? to : 0 };
  } catch {
    return empty;
  }
}
export function saveDashboardView(id: number, state: DashboardViewState) {
  try { globalThis.localStorage?.setItem(`monitoring-view:${id}`, JSON.stringify({ deviceIds: state.deviceIds.slice(0, MAX_FILTER_DEVICES), windowSeconds: state.windowSeconds, from: state.from, to: state.to })); } catch { /* private mode */ }
}
export function rangeToken(seconds: number) {
  return RANGE_BY_SECONDS[seconds] || ((WINDOWS as readonly number[]).includes(seconds) ? String(seconds) : '');
}
export function parseDashboardSearch(params: URLSearchParams) {
  const dashboard = Number(params.get('dashboard'));
  const dashboardId = Number.isSafeInteger(dashboard) && dashboard > 0 ? dashboard : undefined;
  const hasView = params.has('devices') || params.has('range') || (params.has('from') && params.has('to'));
  if (!hasView) return { dashboardId };
  const deviceIds = (params.get('devices') || '').split(',').map(Number).filter(id => Number.isSafeInteger(id) && id > 0).slice(0, MAX_FILTER_DEVICES);
  const token = params.get('range') || '';
  const windowSeconds = RANGE_TOKENS[token] || ((WINDOWS as readonly number[]).includes(Number(token)) ? Number(token) : 0);
  const from = Number(params.get('from'));
  const to = Number(params.get('to'));
  const absolute = Number.isSafeInteger(from) && Number.isSafeInteger(to) && from > 0 && to > from && to - from <= 31 * 86400 * 1000;
  return { dashboardId, view: { deviceIds, windowSeconds: absolute ? 0 : windowSeconds, from: absolute ? from : 0, to: absolute ? to : 0 } satisfies DashboardViewState };
}
export function applyDashboardSearch(current: URLSearchParams, dashboardId: number, view: DashboardViewState) {
  const next = new URLSearchParams(current);
  next.set('dashboard', String(dashboardId));
  if (view.deviceIds.length) next.set('devices', view.deviceIds.join(','));
  else next.delete('devices');
  if (view.from > 0 && view.to > view.from) {
    next.set('from', String(view.from));
    next.set('to', String(view.to));
    next.delete('range');
  } else {
    next.delete('from');
    next.delete('to');
    const token = rangeToken(view.windowSeconds);
    if (token) next.set('range', token);
    else next.delete('range');
  }
  return next;
}
export function reorderWidgets(widgets: Widget[], fromId: string, toId: string) {
  const from = widgets.findIndex(widget => widget.id === fromId);
  const to = widgets.findIndex(widget => widget.id === toId);
  if (from < 0 || to < 0 || from === to) return widgets;
  const next = widgets.map(widget => ({ ...widget }));
  const [item] = next.splice(from, 1);
  item.section = next[to > from ? to - 1 : to]?.section || widgets[to].section;
  next.splice(to, 0, item);
  return next;
}
export function duplicateWidget(widgets: Widget[], id: string, copyLabel: string) {
  if (widgets.length >= MAX_WIDGETS) return widgets;
  const index = widgets.findIndex(widget => widget.id === id);
  if (index < 0) return widgets;
  const source = widgets[index];
  const title = `${source.title} ${copyLabel}`.trim().slice(0, 100);
  const copy: Widget = { ...source, id: newWidgetID(), title, sources: source.sources.map(item => ({ ...item })), thresholds: source.thresholds?.map(item => ({ ...item })) };
  const next = [...widgets];
  next.splice(index + 1, 0, copy);
  return next;
}
export function thresholdColor(value: number, thresholds: WidgetThreshold[] | undefined, fallback: string) {
  if (!Number.isFinite(value) || !thresholds?.length) return fallback;
  let color = fallback;
  for (const band of [...thresholds].sort((a, b) => a.value - b.value)) {
    if (value >= band.value) color = band.color;
  }
  return color;
}
export function newWidgetID(): string {
  return Array.from(crypto.getRandomValues(new Uint8Array(16)), byte => byte.toString(16).padStart(2, '0')).join('');
}
export interface BasicMetricPreset {
  id: string;
  labelKey: string;
  defaultKey: string;
  aliases: readonly string[];
  type: WidgetType;
  aggregation: typeof AGGREGATIONS[number];
  min: number;
  max: number;
  color: string;
}

export const BASIC_METRIC_PRESETS: readonly BasicMetricPreset[] = [
  { id: 'cpu', labelKey: 'monitoring.basic.cpu', defaultKey: 'cpu', aliases: ['cpu', 'cpu_usage', 'cpu_percent', 'cpu_pct', 'cpu_load', 'load1', 'load_1m', 'system.cpu', 'cpuusagepercent'], type: 'gauge', aggregation: 'last', min: 0, max: 100, color: '#3d9cf0' },
  { id: 'memory', labelKey: 'monitoring.basic.memory', defaultKey: 'memory', aliases: ['memory', 'mem', 'mem_usage', 'mem_percent', 'memory_percent', 'memory_usage', 'ram', 'ram_usage', 'ram_percent', 'heap_used_pct'], type: 'gauge', aggregation: 'last', min: 0, max: 100, color: '#3ecf8e' },
  { id: 'disk', labelKey: 'monitoring.basic.disk', defaultKey: 'disk', aliases: ['disk', 'disk_usage', 'disk_percent', 'storage', 'storage_percent', 'fs_usage'], type: 'gauge', aggregation: 'last', min: 0, max: 100, color: '#e6a23c' },
  { id: 'temperature', labelKey: 'monitoring.basic.temperature', defaultKey: 'temperature', aliases: ['temp', 'temperature', 'cpu_temp', 'soc_temp', 'board_temp', 'temp_c'], type: 'line', aggregation: 'avg', min: 0, max: 100, color: '#f07178' },
  { id: 'uptime', labelKey: 'monitoring.basic.uptime', defaultKey: 'uptime', aliases: ['uptime', 'uptime_s', 'uptime_sec', 'uptime_ms', 'uptimeseconds'], type: 'stat', aggregation: 'last', min: 0, max: 100, color: '#b69cff' },
  { id: 'network', labelKey: 'monitoring.basic.network', defaultKey: 'rssi', aliases: ['rssi', 'wifi_rssi', 'signal', 'net_rx', 'net_tx', 'rx_bytes', 'tx_bytes', 'wifirssi'], type: 'line', aggregation: 'avg', min: 0, max: 100, color: '#46c9d4' },
];

export function matchBasicMetric(preset: BasicMetricPreset, metrics: Metric[]): Metric | undefined {
  const byLower = new Map(metrics.map(m => [m.key.toLowerCase(), m]));
  for (const alias of preset.aliases) {
    const found = byLower.get(alias);
    if (found) return found;
  }
  return undefined;
}

export function createWidget(id: string): Widget {
  return { id, title: '', type: 'line', sources: [], window_seconds: 3600, aggregation: 'avg', width: 6, min: 0, max: 100 };
}

// The line color is the color stored on the metric. Several devices of that
// metric step along the palette. The query used to replace every series of one
// device with one shared color, which painted a whole ESP board the same.
export function seriesDisplayColors(widget: Widget, series: { key: string; color: string }[]): string[] {
  const seen = new Map<string, number>();
  return series.map(item => {
    const source = widget.sources.find(entry => entry.key === item.key);
    const base = source?.color || item.color || COLORS[0];
    const n = seen.get(item.key) || 0;
    seen.set(item.key, n + 1);
    if (n === 0) return base;
    const start = COLORS.findIndex(entry => entry.toLowerCase() === base.toLowerCase());
    const slot = start >= 0 ? start : Math.abs(base.split('').reduce((h, ch) => h * 31 + ch.charCodeAt(0), 0)) % COLORS.length;
    return COLORS[(slot + n) % COLORS.length];
  });
}

// First series keeps its color. Later series that repeat a color already used on
// the dashboard take the next free palette entry, so a board of single-metric
// charts is not one blue line after another. The input is not mutated.
export function spreadWidgetColors(widgets: Widget[]): Widget[] {
  const used = new Set<string>();
  return widgets.map(widget => ({
    ...widget,
    sources: widget.sources.map(source => {
      const color = source.color.toLowerCase();
      if (!used.has(color)) {
        used.add(color);
        return source;
      }
      const next = COLORS.find(item => !used.has(item.toLowerCase())) || COLORS[used.size % COLORS.length];
      used.add(next.toLowerCase());
      return { ...source, color: next };
    }),
  }));
}
export function acceptsMetric(type: WidgetType, aggregation: Widget['aggregation'], kind: Metric['kind']) {
  return kind === 'number' || (!WIDGET_TYPES[type].numericOnly && aggregation === 'last');
}
export function validateSources(sources: WidgetSource[]) {
  if (!sources.length || sources.length > MAX_SOURCES) return 'monitoring.validation.sources';
  if (new Set(sources.map(sourceId)).size !== sources.length) return 'monitoring.validation.duplicate';
  if (sources.some(s => !s.key || (s.repeat && s.repeat !== 'device') || (s.repeat === 'device' ? s.device_id !== 0 : !Number.isSafeInteger(s.device_id) || s.device_id <= 0))) return 'monitoring.validation.sources';
  return '';
}
export function validateWidget(widget: Widget, kinds?: Record<string, Metric['kind']>) {
  const sourcesError = validateSources(widget.sources);
  if (sourcesError) return sourcesError;
  if (!widget.title.trim()) return 'monitoring.validation.title';
  if (!WIDGET_TYPES[widget.type] || !AGGREGATIONS.includes(widget.aggregation)) return 'monitoring.validation.type';
  if (!Number.isSafeInteger(widget.window_seconds) || widget.window_seconds < 60 || widget.window_seconds > 31 * 86400) return 'monitoring.validation.window';
  if (widget.width !== 6 && widget.width !== 12) return 'monitoring.validation.width';
  if (!Number.isFinite(widget.min) || !Number.isFinite(widget.max) || (WIDGET_TYPES[widget.type].view === 'gauge' && widget.min >= widget.max)) return 'monitoring.validation.range';
  if (widget.sources.some(s => !/^#[0-9a-f]{6}$/i.test(s.color))) return 'monitoring.validation.color';
  if ((widget.unit || '').trim().length > 16) return 'monitoring.validation.unit';
  if ((widget.section || '').trim().length > 40) return 'monitoring.validation.section';
  if (widget.decimals != null && (!Number.isInteger(widget.decimals) || widget.decimals < 0 || widget.decimals > 6)) return 'monitoring.validation.decimals';
  if (widget.thresholds && (widget.thresholds.length > 4 || widget.thresholds.some(band => !Number.isFinite(band.value) || !/^#[0-9a-f]{6}$/i.test(band.color)) || new Set(widget.thresholds.map(band => band.value)).size !== widget.thresholds.length)) return 'monitoring.validation.thresholds';
  if (kinds && widget.sources.some(s => !kinds[sourceId(s)] || !acceptsMetric(widget.type, widget.aggregation, kinds[sourceId(s)]))) return 'monitoring.validation.numeric';
  return '';
}
export function moveWidget(widgets: Widget[], index: number, direction: -1 | 1) {
  const next = [...widgets];
  const target = index + direction;
  if (index >= 0 && index < next.length && target >= 0 && target < next.length) [next[index], next[target]] = [next[target], next[index]];
  return next;
}
export function validateRule(rule: RuleInput, kind?: Metric['kind']) {
  if (!rule.name.trim()) return 'monitoring.validation.title';
  if (!Number.isSafeInteger(rule.device_id) || rule.device_id <= 0) return 'monitoring.validation.device';
  if (rule.kind !== 'offline' && !rule.metric) return 'monitoring.validation.metric';
  if (rule.kind === 'threshold') {
    if (kind !== 'number') return 'monitoring.validation.numeric';
    if (!Number.isFinite(rule.threshold) || !Number.isFinite(rule.recovery) || !['gt', 'lt'].includes(rule.operator)) return 'monitoring.validation.threshold';
    if ((rule.operator === 'gt' && rule.recovery > rule.threshold) || (rule.operator === 'lt' && rule.recovery < rule.threshold)) return 'monitoring.validation.recovery';
  }
  if ([rule.for_seconds, rule.cooldown_seconds, rule.missing_seconds].some(n => !Number.isSafeInteger(n) || n < 0 || n > 604800) || rule.missing_seconds < 1 || rule.cooldown_seconds < 60) return 'monitoring.validation.duration';
  return '';
}
export function validateChannel(channel: ChannelInput, hasSecret = false) {
  if (!channel.name.trim()) return 'monitoring.validation.title';
  if (channel.kind === 'email' && !/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(channel.destination.trim())) return 'monitoring.validation.email';
  if (channel.kind === 'telegram' && !/^-?\d+$/.test(channel.destination.trim())) return 'monitoring.validation.chat';
  if (channel.kind === 'telegram' && !hasSecret && !channel.secret?.trim()) return 'monitoring.validation.secret';
  return '';
}
export function channelPayload(channel: ChannelInput): ChannelInput {
  return { name: channel.name.trim(), kind: channel.kind, destination: channel.destination.trim(), enabled: channel.enabled,
    ...(channel.kind === 'telegram' && channel.secret?.trim() ? { secret: channel.secret.trim() } : {}) };
}
export function numeric(value: Point['value'] | undefined): value is number {
  return typeof value === 'number' && Number.isFinite(value);
}
export function latestPoint(points: Point[]): Point | undefined {
  return points.reduce<Point | undefined>((latest, point) => !latest || point.ts >= latest.ts ? point : latest, undefined);
}
export function formatValue(value: Point['value'] | undefined, locale: string, noData: string, yes: string, no: string, options?: { unit?: string; decimals?: number }) {
  if (value == null || (typeof value === 'number' && !Number.isFinite(value))) return noData;
  if (typeof value === 'boolean') return value ? yes : no;
  if (typeof value === 'number') {
    const text = new Intl.NumberFormat(locale, options?.decimals == null ? { maximumFractionDigits: 3 } : { minimumFractionDigits: options.decimals, maximumFractionDigits: options.decimals }).format(value);
    return options?.unit ? `${text} ${options.unit}` : text;
  }
  return value;
}
export function gaugePercent(value: Point['value'] | undefined, min: number, max: number): number | null {
  if (!numeric(value) || !Number.isFinite(min) || !Number.isFinite(max) || min >= max) return null;
  return Math.max(0, Math.min(100, (value - min) / (max - min) * 100));
}
export function chartDomain(result: QueryResult, includeZero = false, extra: number[] = []) {
  const values = [...result.series.flatMap(s => s.points.filter(p => numeric(p.value)).map(p => p.value as number)), ...extra.filter(value => Number.isFinite(value))];
  if (!values.length) return null;
  let min = Math.min(...values, ...(includeZero ? [0] : []));
  let max = Math.max(...values, ...(includeZero ? [0] : []));
  if (min === max) { const pad = Math.max(Math.abs(min) * 0.05, 1); min -= pad; max += pad; }
  return { min, max, from: result.from, to: Math.max(result.to, result.from + 1) };
}
// Explicit null/text samples break the line instead of fabricating zeros or bridging gaps.
export function lineSegments(points: Point[]) {
  const segments: Point[][] = [];
  let segment: Point[] = [];
  for (const point of [...points].sort((a, b) => a.ts - b.ts)) {
    if (numeric(point.value)) segment.push(point);
    else if (segment.length) { segments.push(segment); segment = []; }
  }
  if (segment.length) segments.push(segment);
  return segments;
}

// Capture the account's token at mount, not after an asynchronous operation. Also check
// after completion: a response arriving during an account switch must never be applied.
export async function accountRequest<T>(request: () => Promise<T>, token: string, currentToken: () => string, signal: AbortSignal): Promise<T> {
  const check = () => { if (signal.aborted || !token || currentToken() !== token) throw new DOMException('Account request cancelled', 'AbortError'); };
  check();
  try {
    const result = await request();
    check();
    return result;
  } catch (error) {
    check();
    throw error;
  }
}
