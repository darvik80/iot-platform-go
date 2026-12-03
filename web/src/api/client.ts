const API = '/api/v1';

type Listener = () => void;
const unauthorizedListeners = new Set<Listener>();

export function onUnauthorized(fn: Listener) {
  unauthorizedListeners.add(fn);
  return () => {
    unauthorizedListeners.delete(fn);
  };
}

function notifyUnauthorized() {
  unauthorizedListeners.forEach((fn) => fn());
}

export function getToken() {
  return localStorage.getItem('token') || '';
}

// Wi-Fi credentials remembered by the device provisioning dialog; wiped on sign-out.
export const WIFI_STORAGE_KEY = 'cogitor.wifi';

export function setToken(token: string) {
  if (token) localStorage.setItem('token', token);
  else localStorage.removeItem('token');
}

async function request(path: string, opts: RequestInit): Promise<Response> {
  const headers = new Headers(opts.headers || {});
  if (!headers.has('Content-Type') && opts.body && !(opts.body instanceof FormData)) {
    headers.set('Content-Type', 'application/json');
  }
  const token = getToken();
  if (token) headers.set('Authorization', `Bearer ${token}`);

  const res = await fetch(API + path, { ...opts, headers });
  if (res.status === 401) {
    setToken('');
    notifyUnauthorized();
    throw new Error('unauthorized');
  }
  return res;
}

export async function api<T = unknown>(path: string, opts: RequestInit = {}): Promise<T> {
  const res = await request(path, opts);
  if (res.status === 204) return null as T;
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error((data as { error?: string }).error || res.statusText);
  return data as T;
}

export interface Page<T> {
  items: T[];
  // Total number of matching rows, from the X-Total-Count header.
  total: number;
}

// apiList is api() for endpoints that page: it also returns the total count.
export async function apiList<T>(path: string, opts: RequestInit = {}): Promise<Page<T>> {
  const res = await request(path, opts);
  const data = await res.json().catch(() => ([]));
  if (!res.ok) throw new Error((data as { error?: string }).error || res.statusText);
  const total = Number(res.headers.get('X-Total-Count'));
  const items = Array.isArray(data) ? (data as T[]) : [];
  return { items, total: Number.isFinite(total) && res.headers.has('X-Total-Count') ? total : items.length };
}
