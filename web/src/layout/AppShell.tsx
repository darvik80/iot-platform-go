import { Link, NavLink, Outlet } from 'react-router-dom';
import { useAuth } from '../auth/AuthContext';
import { useCallback, useRef, useState, type ReactNode } from 'react';
import { useLang, useT } from '../i18n/I18nContext';
import { useTheme } from '../theme/ThemeContext';
import { UserAvatar } from '../components/UserAvatar';
import { api } from '../api/client';
import { errorMsg, useToast } from '../components/Toast';

type NavEntry = { to: string; label: string; adminOnly?: boolean };
type NavGroup = { heading?: string; icon?: ReactNode; items: NavEntry[] };

// Small inline icons for section headings (same stroke style as the mobile menu button).
const iconProps = {
  width: 14,
  height: 14,
  viewBox: '0 0 24 24',
  fill: 'none',
  stroke: 'currentColor',
  strokeWidth: 2,
  strokeLinecap: 'round' as const,
  strokeLinejoin: 'round' as const,
  'aria-hidden': true,
};
const DevicesIcon = () => (
  <svg {...iconProps}>
    <rect x="5" y="5" width="14" height="14" rx="2" />
    <path d="M9 1v4M15 1v4M9 19v4M15 19v4M1 9h4M1 15h4M19 9h4M19 15h4" />
  </svg>
);
const MonitoringIcon = () => (
  <svg {...iconProps}>
    <polyline points="3 12 7 12 10 5 14 19 17 12 21 12" />
  </svg>
);
const AdminIcon = () => (
  <svg {...iconProps}>
    <path d="M12 3l8 3v6c0 5-3.5 8-8 9-4.5-1-8-4-8-9V6z" />
  </svg>
);

// Sidebar sections. Empty groups (e.g. admin-only ones for viewers) are hidden.
const NAV_GROUPS: NavGroup[] = [
  { items: [{ to: '/', label: 'nav.overview' }] },
  {
    heading: 'nav.group.devices',
    icon: <DevicesIcon />,
    items: [
      { to: '/devices', label: 'nav.devices' },
      { to: '/device-groups', label: 'nav.deviceGroups' },
      { to: '/products', label: 'nav.products' },
      { to: '/ota', label: 'nav.ota' },
    ],
  },
  {
    heading: 'nav.group.monitoring',
    icon: <MonitoringIcon />,
    items: [
      { to: '/monitoring', label: 'nav.monitoring' },
      { to: '/automation', label: 'nav.automation' },
      { to: '/transport', label: 'nav.transport' },
      { to: '/events', label: 'nav.events' },
    ],
  },
  {
    heading: 'nav.group.administration',
    icon: <AdminIcon />,
    items: [
      { to: '/settings/account', label: 'nav.account', adminOnly: true },
      { to: '/audit', label: 'nav.auditLog', adminOnly: true },
    ],
  },
  { items: [{ to: '/settings', label: 'nav.settings' }] },
];

// Docs live in the top bar, next to the user menu, not in the section list.
function DocsLink() {
  const t = useT();
  return (
    <NavLink
      to="/docs"
      className={({ isActive }) => `btn btn-sm ${isActive ? 'btn-secondary' : 'btn-outline-secondary'}`}
    >
      {t('nav.docs')}
    </NavLink>
  );
}

function ThemeToggleButton() {
  const { effective, toggleTheme } = useTheme();
  const t = useT();
  return (
    <button
      type="button"
      className="btn btn-sm btn-outline-secondary d-inline-flex align-items-center justify-content-center"
      onClick={toggleTheme}
      title={t('widget.theme')}
      aria-label={t('widget.theme')}
      style={{ width: 31, height: 31, padding: 0 }}
    >
      {effective === 'dark' ? (
        <svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
          <circle cx="12" cy="12" r="4" />
          <path d="M12 2v2M12 20v2M4.93 4.93l1.41 1.41M17.66 17.66l1.41 1.41M2 12h2M20 12h2M6.34 17.66l-1.41 1.41M19.07 4.93l-1.41 1.41" />
        </svg>
      ) : (
        <svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
          <path d="M21 12.79A9 9 0 1 1 11.21 3 7 7 0 0 0 21 12.79z" />
        </svg>
      )}
    </button>
  );
}

function AccountSwitcher() {
  const { memberships, activeAccountId, switchAccount } = useAuth();
  const [open, setOpen] = useState(false);
  if (memberships.length <= 1) return null;
  const active = memberships.find((m) => m.account_id === activeAccountId);
  return (
    <div className="account-switcher position-relative">
      <button
        type="button"
        className="btn btn-sm btn-outline-secondary w-100 text-start d-flex justify-content-between align-items-center"
        onClick={() => setOpen(!open)}
      >
        <span className="text-truncate">{active?.account_name || active?.account_slug || 'No account'}</span>
        <span className={`ms-1 ${open ? 'rotate-180' : ''}`} style={{ transition: 'transform .15s' }}>&#9662;</span>
      </button>
      {open && (
        <div className="position-absolute bottom-100 start-0 end-0 mb-1 p-1 rounded surface-panel shadow" style={{ zIndex: 1050 }}>
          {memberships.map((m) => (
            <button
              key={m.account_id}
              type="button"
              className={`btn btn-sm w-100 text-start text-truncate ${m.account_id === activeAccountId ? 'active' : ''}`}
              onClick={() => {
                setOpen(false);
                if (m.account_id !== activeAccountId) void switchAccount(m.account_id);
              }}
            >
              {m.account_name} <span className="muted small">({String(m.role)})</span>
            </button>
          ))}
        </div>
      )}
    </div>
  );
}

function NavItems({ onNavigate }: { onNavigate?: () => void }) {
  const t = useT();
  const { activeMembership } = useAuth();
  const isAdmin = activeMembership?.role === 'admin';
  const groups = NAV_GROUPS
    .map((g) => ({ ...g, items: g.items.filter((i) => !i.adminOnly || isAdmin) }))
    .filter((g) => g.items.length > 0);
  const isSuspended = activeMembership?.account_status === 'suspended';
  return (
    <>
      {isSuspended && (
        <div className="alert alert-warning py-1 px-2 small mb-2" style={{ fontSize: '0.75rem' }}>
          {t('widget.accountSuspended')}
        </div>
      )}
      <AccountSwitcher />
      <nav className="flex-grow-1 mt-2">
        {groups.map((group, index) => (
          <div key={index} className={`nav-group mb-2${group.heading ? ' border-top border-secondary pt-2 mt-3' : ''}`}>
            {group.heading && (
              <div
                className="fw-semibold text-uppercase text-light px-2 mb-1"
                style={{ fontSize: '0.72rem', letterSpacing: '.1em', opacity: 0.7, cursor: 'default', userSelect: 'none' }}
              >
                <span className="d-inline-flex align-items-center gap-2">
                  {group.icon}
                  {t(group.heading)}
                </span>
              </div>
            )}
            <div className="nav flex-column gap-1">
              {group.items.map(({ to, label }) => (
                <NavLink
                  key={to}
                  to={to}
                  end={to === '/'}
                  className={({ isActive }) => `nav-link${isActive ? ' active' : ''}`}
                  onClick={onNavigate}
                >
                  {t(label)}
                </NavLink>
              ))}
            </div>
          </div>
        ))}
      </nav>
    </>
  );
}

function SuspendedBanner() {
  const t = useT();
  const { activeMembership } = useAuth();
  if (activeMembership?.account_status !== 'suspended') return null;
  return (
    <div className="alert alert-warning mb-0 text-center py-1 small" style={{ borderRadius: 0 }}>
      {t('widget.accountSuspended')}
    </div>
  );
}

function UserWidget() {
  const t = useT();
  const { lang, setLang } = useLang();
  const { theme, setTheme } = useTheme();
  const { user, logout, activeMembership, refreshMe } = useAuth();
  const toast = useToast();
  const [open, setOpen] = useState(false);
  const fileRef = useRef<HTMLInputElement>(null);

  const handleUpload = useCallback(async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (!file) return;
    e.target.value = '';
    const fd = new FormData();
    fd.append('file', file);
    try {
      await api('/me/avatar', { method: 'POST', body: fd });
      await refreshMe();
      toast.success(t('widget.uploadAvatar'));
    } catch (err) {
      toast.error(errorMsg(err));
    }
  }, [refreshMe, toast, t]);

  const handleRemove = useCallback(async () => {
    try {
      await api('/me/avatar', { method: 'DELETE' });
      await refreshMe();
    } catch (err) {
      toast.error(errorMsg(err));
    }
  }, [refreshMe, toast]);

  if (!user) return null;

  return (
    <div className="user-widget position-relative">
      <button
        type="button"
        className="user-widget-btn d-flex align-items-center gap-2"
        onClick={() => setOpen(!open)}
        aria-label="User menu"
      >
        <UserAvatar user={user} size={30} />
        <span className="user-widget-name d-none d-lg-inline">{user.display_name || user.login || user.email}</span>
      </button>

      {open && (
        <>
          <div className="user-widget-backdrop" onClick={() => setOpen(false)} />
          <div className="user-widget-dropdown">
            {/* User info */}
            <div className="d-flex align-items-center gap-2 px-3 py-2 border-bottom border-secondary">
              <UserAvatar user={user} size={38} />
              <div className="text-truncate">
                <div className="fw-semibold text-truncate" style={{ fontSize: '0.9rem' }}>
                  {user.display_name || user.login || user.email}
                </div>
                <div className="small muted text-truncate">
                  {String(user.email)} · {String(activeMembership?.role || '')}
                </div>
              </div>
            </div>

            {/* Account switcher */}
            <div className="px-2 py-2 border-bottom border-secondary">
              <AccountSwitcher />
            </div>

            {activeMembership?.role === 'admin' && (
              <div className="px-3 py-2 border-bottom border-secondary">
                <Link
                  to="/settings/account"
                  className="btn btn-sm btn-outline-secondary w-100 text-start"
                  onClick={() => setOpen(false)}
                >
                  {t('nav.account')}
                </Link>
              </div>
            )}

            {/* Language */}
            <div className="px-3 py-2 border-bottom border-secondary">
              <div className="small muted mb-1">{t('widget.language')}</div>
              <div className="btn-group btn-group-sm w-100">
                <button
                  type="button"
                  className={`btn ${lang === 'en' ? 'btn-primary' : 'btn-outline-secondary'}`}
                  onClick={() => setLang('en')}
                >
                  EN
                </button>
                <button
                  type="button"
                  className={`btn ${lang === 'ru' ? 'btn-primary' : 'btn-outline-secondary'}`}
                  onClick={() => setLang('ru')}
                >
                  RU
                </button>
              </div>
            </div>

            {/* Theme */}
            <div className="px-3 py-2 border-bottom border-secondary">
              <div className="small muted mb-1">{t('widget.theme')}</div>
              <div className="btn-group btn-group-sm w-100">
                {(['dark', 'light', 'system'] as const).map((mode) => (
                  <button
                    key={mode}
                    type="button"
                    className={`btn ${theme === mode ? 'btn-primary' : 'btn-outline-secondary'}`}
                    onClick={() => setTheme(mode)}
                  >
                    {t(mode === 'dark' ? 'widget.themeDark' : mode === 'light' ? 'widget.themeLight' : 'widget.themeSystem')}
                  </button>
                ))}
              </div>
            </div>

            {/* Avatar */}
            <div className="px-3 py-2 border-bottom border-secondary">
              <button
                type="button"
                className="btn btn-sm btn-outline-secondary w-100 text-start mb-1"
                onClick={() => fileRef.current?.click()}
              >
                {t('widget.uploadAvatar')}
              </button>
              <input ref={fileRef} type="file" accept="image/jpeg,image/png,image/webp" hidden onChange={handleUpload} />
              {user.avatar_url && (
                <button
                  type="button"
                  className="btn btn-sm btn-outline-danger w-100 text-start"
                  onClick={handleRemove}
                >
                  {t('widget.removeAvatar')}
                </button>
              )}
            </div>

            {/* Sign out */}
            <div className="px-3 py-2">
              <button
                type="button"
                className="btn btn-sm btn-outline-danger w-100"
                onClick={() => {
                  setOpen(false);
                  logout();
                }}
              >
                {t('common.signOut')}
              </button>
            </div>
          </div>
        </>
      )}
    </div>
  );
}

export function AppShell() {
  const { activeAccountId } = useAuth();
  return (
    <div className="app-shell d-flex">
      <aside className="sidebar d-none d-md-flex flex-column p-3">
        <div className="brand mb-3">
          <img className="brand-mark" src="/favicon.svg" alt="" />
          Cogitor <span>IoT</span>
        </div>
        <NavItems />
      </aside>

      <div className="flex-grow-1 d-flex flex-column min-vh-100" style={{ minWidth: 0 }}>
        {/* Desktop top bar */}
        <header className="top-bar d-none d-md-flex align-items-center justify-content-end gap-2 px-3 py-2 border-bottom border-secondary">
          <DocsLink />
          <ThemeToggleButton />
          <UserWidget />
        </header>

        {/* Mobile header */}
        <header className="d-md-none border-bottom border-secondary px-3 py-2 d-flex align-items-center gap-2">
          <button
            className="btn btn-outline-secondary btn-sm p-1"
            type="button"
            data-bs-toggle="offcanvas"
            data-bs-target="#mobileNav"
            aria-controls="mobileNav"
            aria-label="Open navigation"
          >
            <svg width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round">
              <line x1="3" y1="6" x2="21" y2="6" />
              <line x1="3" y1="12" x2="21" y2="12" />
              <line x1="3" y1="18" x2="21" y2="18" />
            </svg>
          </button>
          <div className="brand flex-grow-1 text-truncate">
            <img className="brand-mark" src="/favicon.svg" alt="" />
            Cogitor <span>IoT</span>
          </div>
          <DocsLink />
          <ThemeToggleButton />
          <UserWidget />
        </header>

        <SuspendedBanner />

        <main className="main-pad flex-grow-1 p-3 p-md-4">
          {/* Pages load data on mount: remount them when the active account changes. */}
          <Outlet key={activeAccountId} />
        </main>
      </div>

      <div className="offcanvas offcanvas-start surface-panel border-0 border-end" tabIndex={-1} id="mobileNav">
        <div className="offcanvas-header border-bottom border-secondary">
          <h5 className="offcanvas-title brand">
            <img className="brand-mark" src="/favicon.svg" alt="" />
            Cogitor <span>IoT</span>
          </h5>
          <button type="button" className="btn-close" data-bs-dismiss="offcanvas" aria-label="Close" />
        </div>
        <div className="offcanvas-body d-flex flex-column">
          <NavItems onNavigate={() => {
            const el = document.getElementById('mobileNav');
            const btn = el?.querySelector('[data-bs-dismiss="offcanvas"]') as HTMLButtonElement | null;
            btn?.click();
          }} />
        </div>
      </div>
    </div>
  );
}
