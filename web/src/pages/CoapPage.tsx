import { useCallback, useState } from 'react';
import { Link } from 'react-router-dom';
import { api } from '../api/client';
import { useLiveReload } from '../api/live';
import { SeverityBadge } from '../components/StatusBadge';
import { formatAge } from '../utils/format';
import { useT } from '../i18n/I18nContext';
import type { CoAPStatus } from '../types';

const COAP_LIVE_EVENTS = ['device.status', 'telemetry'];

// CoapPanel is the CoAP tab of the Transport page (see TransportPage).
// It stays mounted while hidden (active=false) so switching tabs does not
// reset it; it only polls while active.
export function CoapPanel({ active }: { active: boolean }) {
  const t = useT();
  const [st, setSt] = useState<CoAPStatus | null>(null);
  const [error, setError] = useState('');

  const load = useCallback(async () => {
    try {
      setSt(await api<CoAPStatus>('/coap'));
      setError('');
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  }, []);

  useLiveReload(load, COAP_LIVE_EVENTS, 5000, 300, active);

  // Until the first response, show placeholders instead of "down" / zeros.
  const loaded = st !== null;
  const s = st || ({ listening: false, client_count: 0, clients: [], events: [] } as CoAPStatus);

  return (
    <div>
      {error && <div className="alert alert-danger py-2">{error}</div>}
      <div className="row g-3 mb-4">
        <div className="col-6 col-md-3">
          <div className="stat-card">
            <div className="label">{t('common.status')}</div>
            <div className="value" style={{ fontSize: '1.1rem', color: !loaded ? 'var(--muted)' : s.listening ? 'var(--ok)' : 'var(--crit)' }}>
              {!loaded ? '\u2014' : s.listening ? t('mqtt.listening') : t('common.down')}
            </div>
          </div>
        </div>
        <div className="col-6 col-md-3">
          <div className="stat-card">
            <div className="label">{t('coap.activeDevices')}</div>
            <div className="value">{loaded ? s.client_count : '\u2014'}</div>
          </div>
        </div>
        <div className="col-6 col-md-3">
          <div className="stat-card">
            <div className="label">UDP</div>
            <div className="value mono" style={{ fontSize: '0.9rem' }}>
              {!loaded ? '\u2014' : s.udp_addr || <span className="muted">off</span>}
            </div>
          </div>
        </div>
        <div className="col-6 col-md-3">
          <div className="stat-card">
            <div className="label">DTLS (PSK)</div>
            <div className="value mono" style={{ fontSize: '0.9rem' }}>
              {!loaded ? '\u2014' : s.dtls_addr || <span className="muted">off</span>}
            </div>
          </div>
        </div>
      </div>

      <div className="panel mb-4">
        <h2 className="h6 text-uppercase muted">{t('coap.activeDevices')}</h2>
        <div className="table-responsive">
          <table className="table table-sm align-middle">
            <thead>
              <tr>
                <th>{t('common.device')}</th>
                <th>{t('overview.remote')}</th>
                <th>{t('coap.observers')}</th>
                <th>{t('coap.queued')}</th>
                <th>{t('mqtt.lastSeen')}</th>
              </tr>
            </thead>
            <tbody>
              {s.clients.length ? (
                s.clients.map((c) => (
                  <tr key={c.device_pk}>
                    <td className="mono">
                      <Link to={`/devices/${c.device_pk}`}>
                        {c.product_id}.{c.device_id}
                      </Link>
                    </td>
                    <td className="mono small">{c.remote || '—'}</td>
                    <td className="mono small">{(c.observers || []).join(', ') || '—'}</td>
                    <td className="mono small">{c.queued}</td>
                    <td className="muted small">{formatAge(c.last_seen_at)}</td>
                  </tr>
                ))
              ) : (
                <tr>
                  <td colSpan={5} className="muted">
                    {loaded ? t('coap.noClients') : t('common.loading')}
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
      </div>

      <div className="panel">
        <h2 className="h6 text-uppercase muted">{t('coap.events')}</h2>
        <p className="muted small">{t('coap.eventsDescription')}</p>
        <div className="table-responsive">
          <table className="table table-sm align-middle">
            <thead>
              <tr>
                <th>{t('common.time')}</th>
                <th>{t('overview.severity')}</th>
                <th>{t('overview.kind')}</th>
                <th>{t('common.device')}</th>
                <th>{t('overview.remote')}</th>
                <th>{t('coap.resource')}</th>
                <th>{t('common.details')}</th>
              </tr>
            </thead>
            <tbody>
              {s.events.length ? (
                s.events.map((e, i) => (
                  <tr key={`${e.ts}-${i}`}>
                    <td className="mono small">{new Date(e.ts).toLocaleTimeString()}</td>
                    <td>
                      <SeverityBadge value={e.level} />
                    </td>
                    <td className="mono small">{e.kind}</td>
                    <td className="mono small">{e.device || '—'}</td>
                    <td className="mono small">{e.remote || '—'}</td>
                    <td className="mono small">{e.resource || '—'}</td>
                    <td className="small">
                      {e.message || ''}
                      {e.bytes ? <span className="muted ms-1">({e.bytes} B)</span> : null}
                    </td>
                  </tr>
                ))
              ) : (
                <tr>
                  <td colSpan={7} className="muted">
                    {loaded ? t('coap.noEvents') : t('common.loading')}
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
      </div>
    </div>
  );
}
