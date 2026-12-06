export type Role = 'admin' | 'operator' | 'viewer';

export interface User {
  id: number;
  login: string;
  email: string;
  display_name?: string;
  role: Role;
  disabled?: boolean;
  email_verified?: boolean;
  auth_provider?: string;
  avatar_url?: string;
  updated_at?: number;
}

export interface AccountMembership {
  user_id: number;
  account_id: number;
  account_slug: string;
  account_name: string;
  account_status?: string;
  role: Role;
  status: string;
  joined_at: number;
  invited_by?: number | null;
}

export interface MeResponse {
  user: User;
  memberships: AccountMembership[];
  active_account_id: number;
  is_platform_admin?: boolean;
}

export interface APIToken {
  id: number;
  user_id: number;
  name: string;
  token?: string;
  token_prefix: string;
  created_at: number;
  last_used_at?: number | null;
}

export interface ProductMethodParam {
  name: string;
  label?: string;
  type?: string;
  default?: unknown;
  required?: boolean;
}

export interface ProductMethod {
  name: string;
  label?: string;
  description?: string;
  params?: ProductMethodParam[];
}

export interface ProductMetric {
  key: string;
  label?: string;
  group?: string;
  format?: string;
  unit?: string;
  description?: string;
  precision?: number;
}

export interface ProductAttribute {
  key: string;
  label?: string;
  scope?: string;
  type?: string;
  unit?: string;
  writable?: boolean;
  description?: string;
}

export interface Product {
  id: number;
  product_id: string;
  name: string;
  description?: string;
  topic_style_default: string;
  auto_ota?: boolean;
  methods?: ProductMethod[];
  metrics?: ProductMetric[];
  attributes?: ProductAttribute[];
}

export interface Device {
  id: number;
  product_id: string;
  device_id: string;
  name: string;
  description?: string;
  tags?: string[];
  status: string;
  token_prefix?: string;
  topic_style: string;
  fw_version?: string;
  auto_ota?: boolean;
  collect_logs?: boolean;
  log_level?: string;
  last_seen_at?: number | null;
  enabled?: boolean;
  // A separate DTLS-PSK key is issued for this device (embed firmware).
  dtls_psk_enabled?: boolean;
  // Live sessions on this device: "mqtt" and/or "coap". Only the list endpoint fills it.
  transports?: ('mqtt' | 'coap')[];
}

export interface DeviceProvision {
  wifi: {
    ssid: string;
    password: string;
  };
  cogitor: {
    product: string;
    device: string;
    host: string;
    port: number;
    ws_url?: string;
    ws_port?: number;
    token: string;
    tls: boolean;
    topic_short: boolean;
  };
}

export interface DeviceCredentials {
  product_id: string;
  device_id: string;
  access_token: string;
  device_secret?: string;
  username?: string;
  client_id: string;
  broker_host: string;
  broker_port: number;
  broker_ws_url?: string;
  broker_ws_port?: number;
  topic_style: string;
  snippet?: string;
  provision?: DeviceProvision;
  // CoAP over DTLS (PSK) identity; present only when CoAP is enabled on the server.
  dtls?: DTLSCredentials;
}

export interface DTLSCredentials {
  host: string;
  identity: string;
  psk: string;
  udp_port: number;
  dtls_port: number;
  uri: string;
}

export interface DeviceDetail {
  device: Device;
  product?: Product;
  reported?: Record<string, unknown>;
  desired?: Record<string, unknown>;
  latest_telemetry?: Record<string, TelemetrySample>;
  recent_events?: EventRow[];
  connection: {
    client_id: string;
    username?: string;
    broker_host: string;
    broker_port: number;
    broker_ws_url?: string;
    broker_ws_port?: number;
    coap_enabled?: boolean;
    coap_port?: number;
    coap_dtls_port?: number;
    topic_style: string;
    token_prefix?: string;
    note?: string;
    mqtt_session?: MQTTClient | null;
    coap_session?: CoAPClient | null;
  };
}

export interface TelemetrySample {
  key?: string;
  value_num?: number | null;
  value_text?: string | null;
  value_bool?: boolean | null;
  ts: number;
}

export interface EventRow {
  id?: number;
  device_pk?: number;
  ts: number;
  product_id: string;
  device_id: string;
  type?: string;
  severity: string;
  code: string;
  message?: string;
  data_json?: string | null;
}

export interface LogRow {
  id: number;
  device_pk?: number;
  ts: number;
  level: string;
  product_id: string;
  device_id: string;
  module: string;
  code?: string;
  message: string;
}

export interface PluginFormOption {
  value: string;
  label: string;
}

export interface PluginFormField {
  key: string;
  type: 'number' | 'string' | 'select' | 'checkbox' | 'time' | 'timezone' | 'json' | 'weekdays' | 'object' | 'array' | 'break';
  label?: string;
  help?: string;
  min?: number;
  max?: number;
  options?: PluginFormOption[];
  options_from?: 'effects';
  disabled_when?: Record<string, unknown>;
  fields?: PluginFormField[];
  add?: unknown;
  add_label?: string;
  remove_label?: string;
  placeholder?: string;
  suggest?: number[];
  wide?: boolean;
}

export interface PluginInfo {
  id: string;
  name: string;
  description: string;
  default_config?: Record<string, unknown>;
  effects?: string[];
  form?: PluginFormField[];
}

export interface ExternalPlugin {
  id: string;
  name: string;
  description: string;
  status: string; // online | offline | unknown
  mqtt_user: string;
  auto: boolean;
  interval_ms: number;
  last_heartbeat_at?: number;
  created_at: number;
  updated_at: number;
}

export interface ExternalPluginRegistration {
  ok: boolean;
  id: string;
  mqtt_user: string;
  mqtt_pass: string;
  mqtt_host: string;
  mqtt_port: number;
  rules_bus: string;
}

export interface DevicePluginBinding {
  id: number;
  device_pk: number;
  plugin_id: string;
  enabled: boolean;
  config: Record<string, unknown>;
  name?: string;
  description?: string;
  effects?: string[];
  form?: PluginFormField[];
  running?: boolean;
  last_error?: string;
  updated_at?: number;
}

export interface Firmware {
  id: number;
  product_id: string;
  module: string;
  version: string;
  size: number;
  url: string;
  sha256?: string;
  download_token?: string;
  hosted?: boolean;
  created_at?: number;
}

export interface OTAJob {
  id: number;
  device_pk: number;
  product_id?: string;
  device_id?: string;
  firmware_id: number;
  firmware_version?: string;
  module?: string;
  status: string;
  step: number;
  description: string;
  created_at: number;
  updated_at: number;
}

export interface OTANotifyResult {
  firmware_id: number;
  started: number;
  skipped: number;
  failed: number;
  jobs: OTAJob[];
  errors?: string[];
}

export interface MQTTClient {
  client_id: string;
  username: string;
  remote: string;
  listener?: string;
  kind: string;
  device_pk?: number;
  protocol?: number;
  clean?: boolean;
  subscriptions?: string[];
  connected_at?: number;
  last_seen_at?: number;
}

export interface MQTTEvent {
  ts: number;
  level: string;
  kind: string;
  client_id?: string;
  username?: string;
  remote?: string;
  topic?: string;
  message?: string;
  bytes?: number;
}

export interface MQTTStatus {
  listening: boolean;
  addr?: string;
  ws_addr?: string;
  tls_addr?: string;
  client_count: number;
  clients: MQTTClient[];
  events: MQTTEvent[];
}

export interface CoAPClient {
  device_pk: number;
  product_id: string;
  device_id: string;
  remote?: string;
  observers?: string[];
  queued: number;
  last_seen_at: number;
}

export interface CoAPEvent {
  ts: number;
  level: string;
  kind: string;
  device?: string;
  remote?: string;
  resource?: string;
  message?: string;
  bytes?: number;
}

export interface CoAPStatus {
  listening: boolean;
  udp_addr?: string;
  dtls_addr?: string;
  client_count: number;
  clients: CoAPClient[];
  events: CoAPEvent[];
}

export interface Overview {
  online_devices: number;
  offline_devices: number;
  unknown_devices?: number;
  total_devices: number;
  recent_events_24h: number;
  mqtt_connected: boolean;
  mqtt_clients?: number;
  platform_name?: string;
}

export interface Settings {
  platform_name: string;
  telemetry_retention_days: number;
  rpc_default_timeout_ms: number;
  broker_host: string;
  mqtt_port?: number;
  mqtt_ws_url?: string;
  mqtt_ws_port?: number;
  coap_enabled?: boolean;
  coap_port?: number;
  coap_dtls_port?: number;
  rules_bus_enabled: boolean;
  rules_bus_prefix?: string;
  public_base_url?: string;
  timezone?: string;
  register_enabled?: boolean;
  require_email_verify?: boolean;
  google_enabled?: boolean;
  version?: string;
  commit?: string;
}

export interface AuthConfig {
  register_enabled?: boolean;
  google_enabled?: boolean;
  require_email_verify?: boolean;
}

export interface AccountInvitation {
  id: number;
  account_id: number;
  email: string;
  role: Role;
  status: string; // pending | accepted | revoked | expired
  delivery_method: string;
  invited_by: number;
  expires_at: number;
  created_at: number;
  updated_at: number;
}

export interface InvitationInfo {
  account_name: string;
  account_slug: string;
  email: string;
  role: Role;
  status: string;
  expires_at: number;
}

export interface MemberInfo {
  user_id: number;
  login: string;
  email: string;
  display_name: string;
  role: Role;
  status: string;
  joined_at: number;
}

export interface PluginPolicy {
  id: string;
  name: string;
  description: string;
  enabled: boolean;
  settings_json: string;
  form?: PluginFormField[];
  default_config?: Record<string, unknown>;
  updated_at?: number;
}

export interface AuditEntry {
  id: number;
  user_id: number | null;
  user_login: string;
  actor_kind: string;
  action: string;
  entity_type: string;
  entity_id: string;
  detail_json: string | null;
  created_at: number;
}

export interface DashboardPanel {
  id: string;
  type: 'telemetry_chart' | 'telemetry_gauge' | 'rpc_table' | 'online_timeline' | 'events_count';
  title: string;
  data: unknown;
}

export interface DashboardResponse {
  panels: DashboardPanel[];
}
