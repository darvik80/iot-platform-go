import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
  type ReactNode,
} from 'react';
import { api, getToken, onUnauthorized, setToken, WIFI_STORAGE_KEY } from '../api/client';
import { platformWS } from '../api/ws';
import type { AccountMembership, AuthConfig, MeResponse, Settings, User } from '../types';

interface AuthState {
  token: string;
  user: User | null;
  settings: Settings | null;
  authConfig: AuthConfig | null;
  ready: boolean;
  memberships: AccountMembership[];
  activeAccountId: number;
  activeMembership: AccountMembership | null;
  isPlatformAdmin: boolean;
  setupNeeded: boolean;
  login: (identity: string, password: string) => Promise<void>;
  logout: () => void;
  refreshMe: () => Promise<void>;
  setSession: (token: string) => Promise<void>;
  switchAccount: (accountId: number) => Promise<void>;
  markSetupComplete: () => void;
}

const AuthContext = createContext<AuthState | null>(null);

export function AuthProvider({ children }: { children: ReactNode }) {
  const [token, setTok] = useState(getToken());
  const [user, setUser] = useState<User | null>(null);
  const [settings, setSettings] = useState<Settings | null>(null);
  const [authConfig, setAuthConfig] = useState<AuthConfig | null>(null);
  const [ready, setReady] = useState(false);
  const [memberships, setMemberships] = useState<AccountMembership[]>([]);
  const [activeAccountId, setActiveAccountId] = useState(0);
  const [setupNeeded, setSetupNeeded] = useState(false);
  const [isPlatformAdmin, setIsPlatformAdmin] = useState(false);

  const clearSession = useCallback(() => {
    setToken('');
    localStorage.removeItem(WIFI_STORAGE_KEY);
    setTok('');
    setUser(null);
    setSettings(null);
    setMemberships([]);
    setActiveAccountId(0);
    setIsPlatformAdmin(false);
    platformWS.close();
  }, []);

  const logout = useCallback(() => {
    const current = getToken();
    if (current) {
      void fetch('/api/v1/auth/logout', {
        method: 'POST',
        headers: { Authorization: `Bearer ${current}` },
      }).catch(() => {});
    }
    clearSession();
  }, [clearSession]);

  const refreshMe = useCallback(async () => {
    const me = await api<MeResponse>('/me');
    setUser(me.user);
    setMemberships(me.memberships || []);
    setActiveAccountId(me.active_account_id || 0);
    setIsPlatformAdmin(me.is_platform_admin === true);
    try {
      setSettings(await api<Settings>('/settings'));
    } catch {
      /* ignore */
    }
  }, []);

  const setSession = useCallback(
    async (t: string) => {
      setToken(t);
      setTok(t);
      platformWS.connect(t);
      await refreshMe();
    },
    [refreshMe],
  );

  const switchAccount = useCallback(
    async (accountId: number) => {
      const data = await api<{ token: string }>('/auth/switch-account', {
        method: 'POST',
        body: JSON.stringify({ account_id: accountId }),
      });
      await setSession(data.token);
    },
    [setSession],
  );

  const markSetupComplete = useCallback(() => {
    setSetupNeeded(false);
  }, []);

  const login = useCallback(
    async (identity: string, password: string) => {
      const data = await api<{ token: string; user: User }>('/auth/login', {
        method: 'POST',
        body: JSON.stringify({ email: identity, password }),
      });
      await setSession(data.token);
    },
    [setSession],
  );

  useEffect(() => {
    return onUnauthorized(() => clearSession());
  }, [clearSession]);

  // The token lives in localStorage shared by all tabs: follow sign-in, sign-out and
  // account switches made in another tab instead of showing the old account's data.
  useEffect(() => {
    const onStorage = (e: StorageEvent) => {
      if (e.key !== 'token' || e.newValue === e.oldValue) return;
      if (!e.newValue) {
        clearSession();
        return;
      }
      setTok(e.newValue);
      platformWS.connect(e.newValue);
      void refreshMe().catch(() => clearSession());
    };
    window.addEventListener('storage', onStorage);
    return () => window.removeEventListener('storage', onStorage);
  }, [clearSession, refreshMe]);

  useEffect(() => {
    (async () => {
      try {
        setAuthConfig(await fetch('/api/v1/auth/config').then((r) => r.json()));
      } catch {
        setAuthConfig({});
      }
      
      // Check if setup wizard is needed
      try {
        const setupState = await fetch('/api/v1/setup/state').then((r) => r.json());
        if (!setupState.completed) {
          setSetupNeeded(true);
          setReady(true);
          return;
        }
      } catch {
        // Setup endpoint not available, continue normally
      }
      
      const hash = location.hash || '';
      if (hash.startsWith('#auth=')) {
        const t = decodeURIComponent(hash.slice(6));
        history.replaceState(null, '', location.pathname);
        try {
          await setSession(t);
        } catch {
          logout();
        }
        setReady(true);
        return;
      }
      if (token) {
        try {
          platformWS.connect(token);
          await refreshMe();
        } catch {
          logout();
        }
      }
      setReady(true);
    })();
  }, []); // eslint-disable-line react-hooks/exhaustive-deps

  const activeMembership = useMemo(
    () => memberships.find((m) => m.account_id === activeAccountId) ?? null,
    [memberships, activeAccountId],
  );

  const value = useMemo(
    () => ({ token, user, settings, authConfig, ready, memberships, activeAccountId, activeMembership, isPlatformAdmin, setupNeeded, login, logout, refreshMe, setSession, switchAccount, markSetupComplete }),
    [token, user, settings, authConfig, ready, memberships, activeAccountId, activeMembership, isPlatformAdmin, setupNeeded, login, logout, refreshMe, setSession, switchAccount, markSetupComplete],
  );

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

export function useAuth() {
  const ctx = useContext(AuthContext);
  if (!ctx) throw new Error('useAuth outside provider');
  return ctx;
}
