import { useEffect, useState } from 'react';
import { Navigate, useSearchParams } from 'react-router-dom';
import { api } from '../api/client';
import { useAuth } from '../auth/AuthContext';
import { errorMsg, useToast } from '../components/Toast';
import { useT } from '../i18n/I18nContext';
import type { AccountInvitation, PluginPolicy } from '../types';
import { InvitationsPanel, MembersPanel } from './UsersPage';

const TABS = ['members', 'invitations', 'integrations'] as const;
type Tab = (typeof TABS)[number];

function parseTab(value: string | null): Tab {
  return (TABS as readonly string[]).includes(value ?? '') ? (value as Tab) : 'members';
}

export function AccountSettingsPage() {
  const { activeMembership } = useAuth();
  const toast = useToast();
  const t = useT();
  const [params, setParams] = useSearchParams();
  const tab = parseTab(params.get('tab'));
  const selectTab = (next: Tab) => setParams({ tab: next }, { replace: true });
  const [busy, setBusy] = useState(false);

  // Integrations & Invitations
  const [policies, setPolicies] = useState<PluginPolicy[]>([]);
  const [invitations, setInvitations] = useState<AccountInvitation[]>([]);
  const [settingsPlugin, setSettingsPlugin] = useState<PluginPolicy | null>(null);
  const [settingsJSON, setSettingsJSON] = useState('');

  if (activeMembership?.role !== 'admin') return <Navigate to="/" replace />;

  const loadPolicies = () => api<PluginPolicy[]>('/plugins/policies').then(setPolicies).catch(console.error);
  const loadInvitations = () => api<AccountInvitation[]>('/invitations').then(setInvitations).catch(console.error);

  useEffect(() => {
    loadPolicies();
    loadInvitations();
  }, []);

  const handleTogglePolicy = async (pluginId: string, enabled: boolean) => {
    try {
      await api(`/plugins/policies/${pluginId}`, {
        method: 'PATCH',
        body: JSON.stringify({ enabled }),
      });
      await loadPolicies();
    } catch (err) {
      toast.error(errorMsg(err));
    }
  };

  const handleOpenSettings = (p: PluginPolicy) => {
    setSettingsPlugin(p);
    try {
      const parsed = JSON.parse(p.settings_json || '{}');
      setSettingsJSON(JSON.stringify(parsed, null, 2));
    } catch {
      setSettingsJSON('{}');
    }
  };

  const handleSaveSettings = async () => {
    if (!settingsPlugin) return;
    setBusy(true);
    try {
      let parsed: Record<string, unknown>;
      try {
        parsed = JSON.parse(settingsJSON);
      } catch {
        toast.warning('Invalid JSON');
        setBusy(false);
        return;
      }
      await api(`/plugins/policies/${settingsPlugin.id}`, {
        method: 'PATCH',
        body: JSON.stringify({ settings: parsed }),
      });
      setSettingsPlugin(null);
      await loadPolicies();
    } catch (err) {
      toast.error(errorMsg(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div>
      <h1 className="h3 mb-3">{t('nav.account')}</h1>

      <div className="row g-3 mb-4">
        <div className="col-12 col-sm-6 col-xl-3">
          <div className="panel h-100 mb-0">
            <div className="muted small">{t('account.name')}</div>
            <div className="fw-semibold">{activeMembership?.account_name || '—'}</div>
          </div>
        </div>
        <div className="col-12 col-sm-6 col-xl-3">
          <div className="panel h-100 mb-0">
            <div className="muted small">{t('account.slug')}</div>
            <div className="mono">{activeMembership?.account_slug || '—'}</div>
          </div>
        </div>
        <div className="col-12 col-sm-6 col-xl-3">
          <div className="panel h-100 mb-0">
            <div className="muted small">{t('common.status')}</div>
            <span className={`badge ${activeMembership?.account_status === 'active' ? 'badge-online' : 'badge-offline'}`}>
              {activeMembership?.account_status || '—'}
            </span>
          </div>
        </div>
        <div className="col-12 col-sm-6 col-xl-3">
          <div className="panel h-100 mb-0">
            <div className="muted small">{t('account.yourRole')}</div>
            <div className="fw-semibold">{activeMembership?.role || '—'}</div>
          </div>
        </div>
      </div>

      <ul className="nav nav-tabs mb-3">
        {TABS.map((tabKey) => {
          const pendingInvites = invitations.filter((i) => i.status === 'pending').length;
          const label =
            tabKey === 'members'
              ? t('users.members')
              : tabKey === 'invitations'
                ? t('users.invitations')
                : t('account.integrations');
          return (
            <li key={tabKey} className="nav-item">
              <button
                type="button"
                className={`nav-link${tab === tabKey ? ' active' : ''}`}
                onClick={() => selectTab(tabKey)}
              >
                {label}
                {tabKey === 'invitations' && pendingInvites > 0 && (
                  <span className="badge badge-info ms-1">{pendingInvites}</span>
                )}
              </button>
            </li>
          );
        })}
      </ul>

      {/* ── Members tab ─────────────────────────────────────────────────── */}
      {tab === 'members' && <MembersPanel />}

      {/* ── Invitations tab ─────────────────────────────────────────────── */}
      {tab === 'invitations' && <InvitationsPanel invitations={invitations} onReload={loadInvitations} />}

      {/* ── Integrations tab ────────────────────────────────────────────── */}
      {tab === 'integrations' && (
        <div>
          <div className="d-flex align-items-center gap-2 mb-3">
            <p className="muted small mb-0">
              Manage catalog plugins for this account. Disabled plugins stop running for all devices in this account.
            </p>
            <span
              className="help-icon"
              title="Catalog plugins are built-in plugins that can be enabled/disabled per account. Each plugin may have its own settings."
            >
              i
            </span>
          </div>
          <div className="d-flex flex-column gap-2">
            {policies.map((p) => (
              <div key={p.id} className="panel d-flex flex-wrap justify-content-between align-items-center gap-2">
                <div className="flex-grow-1">
                  <div className="d-flex align-items-center gap-2">
                    <strong>{p.name}</strong>
                    <span className={`badge ${p.enabled ? 'badge-online' : 'badge-offline'}`}>
                      {p.enabled ? 'enabled' : 'disabled'}
                    </span>
                  </div>
                  <div className="muted small mt-1">{p.description}</div>
                </div>
                <div className="d-flex gap-2 ms-3">
                  <button
                    type="button"
                    className="btn btn-outline-secondary btn-sm"
                    title="Edit plugin-specific configuration settings"
                    onClick={() => handleOpenSettings(p)}
                  >
                    Settings
                  </button>
                  <div className="form-check form-switch d-flex align-items-center">
                    <input
                      className="form-check-input"
                      type="checkbox"
                      checked={p.enabled}
                      onChange={(e) => handleTogglePolicy(p.id, e.target.checked)}
                      title={p.enabled ? 'Disable this plugin for your account' : 'Enable this plugin for your account'}
                    />
                  </div>
                </div>
              </div>
            ))}
            {policies.length === 0 && <div className="muted small">No catalog plugins registered.</div>}
          </div>
        </div>
      )}

      {/* ── Settings modal ──────────────────────────────────────────────── */}
      {settingsPlugin && (
        <>
          <div className="modal-backdrop fade show" />
          <div className="modal fade show d-block" tabIndex={-1} role="dialog" style={{ zIndex: 1050 }}>
            <div className="modal-dialog modal-dialog-centered modal-lg">
              <div className="modal-content">
                <div className="modal-header">
                  <h5 className="modal-title">Settings: {settingsPlugin.name}</h5>
                  <button type="button" className="btn-close btn-close-white" onClick={() => setSettingsPlugin(null)} />
                </div>
                <div className="modal-body">
                  <p className="muted small mb-2">Edit the JSON configuration for this plugin.</p>
                  <textarea
                    className="form-control mono small"
                    rows={12}
                    value={settingsJSON}
                    onChange={(e) => setSettingsJSON(e.target.value)}
                  />
                </div>
                <div className="modal-footer">
                  <button type="button" className="btn btn-outline-secondary btn-sm" onClick={() => setSettingsPlugin(null)}>
                    {t('common.cancel')}
                  </button>
                  <button type="button" className="btn btn-primary btn-sm" disabled={busy} onClick={handleSaveSettings}>
                    {t('common.save')}
                  </button>
                </div>
              </div>
            </div>
          </div>
        </>
      )}
    </div>
  );
}
