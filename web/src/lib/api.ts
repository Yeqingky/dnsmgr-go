export interface User {
  id: number
  username: string
  role: number
  status: number
  created_at: string
  last_login_at: string | null
}

export interface CurrentUser extends User {
  api_key: string
}

export interface ProviderField {
  key: string
  label: string
  type: string
  placeholder?: string
  help?: string
  required: boolean
  secret: boolean
}

export interface ProviderMeta {
  type: string
  name: string
  fields: ProviderField[]
}

export interface Account {
  id: number
  type: string
  name: string
  config: Record<string, string>
  remark: string
  created_at: string
}

export interface Domain {
  id: number
  account_id: number
  account_name: string
  account_type: string
  name: string
  remote_id: string
  remark: string
  created_at: string
  access_sub?: string
}

export interface Permission {
  id: number
  user_id: number
  domain: string
  sub: string
}

export interface LogEntry {
  id: number
  user_id: number
  username: string
  action: string
  domain: string
  detail: string
  ip: string
  created_at: string
}

export interface DNSRecord {
  id: string
  type: string
  name: string
  value: string
  ttl: number
  proxied: boolean
  priority?: number
  comment?: string
}

export interface Page<T> {
  items: T[]
  total: number
  page: number
  page_size: number
}

export interface DashboardStats {
  role: number
  domains: number
  accounts: number
  users: number
  logs_today: number
}

export interface Settings {
  site_name: string
  session_ttl_days: string
  secure_cookie: string
  client_ip_source: string
}

export interface ClientIPSource {
  source: string
  ip: string
}

export interface RemoteDomain {
  id: string
  name: string
  added: boolean
}

export class ApiError extends Error {
  status: number

  constructor(message: string, status: number) {
    super(message)
    this.status = status
  }
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const headers = new Headers(init?.headers)
  if (init?.body) headers.set('Content-Type', 'application/json')
  const response = await fetch(`/api${path}`, {
    credentials: 'same-origin',
    ...init,
    headers,
  })
  if (response.status === 401) {
    window.dispatchEvent(new Event('dnsmgr:unauthorized'))
  }
  if (!response.ok) {
    const data = (await response.json().catch(() => null)) as { error?: string } | null
    throw new ApiError(data?.error ?? `请求失败 (${response.status})`, response.status)
  }
  if (response.status === 204) return undefined as T
  return (await response.json()) as T
}

function query(params: ListParams): string {
  const search = new URLSearchParams()
  for (const [key, value] of Object.entries(params)) {
    if (value !== undefined && value !== '') search.set(key, String(value))
  }
  const encoded = search.toString()
  return encoded ? `?${encoded}` : ''
}

export interface ListParams {
  page?: number
  page_size?: number
  keyword?: string
}

export const api = {
  config: () => request<{ site_name: string }>('/config'),

  setupStatus: () => request<{ required: boolean }>('/auth/setup'),
  setup: (token: string, username: string, password: string) =>
    request<CurrentUser>('/auth/setup', {
      method: 'POST',
      body: JSON.stringify({ token, username, password }),
    }),
  login: (username: string, password: string) =>
    request<CurrentUser>('/auth/login', {
      method: 'POST',
      body: JSON.stringify({ username, password }),
    }),
  logout: () => request<{ ok: boolean }>('/auth/logout', { method: 'POST' }),
  me: () => request<CurrentUser>('/auth/me'),
  changePassword: (oldPassword: string, newPassword: string) =>
    request<{ ok: boolean }>('/auth/password', {
      method: 'PUT',
      body: JSON.stringify({ old_password: oldPassword, new_password: newPassword }),
    }),
  rotateOwnAPIKey: () => request<{ api_key: string }>('/auth/apikey', { method: 'POST' }),

  dashboard: () => request<DashboardStats>('/dashboard'),
  providers: () => request<ProviderMeta[]>('/providers'),

  accounts: (params: ListParams) => request<Page<Account>>(`/accounts${query(params)}`),
  createAccount: (body: {
    type: string
    name: string
    config: Record<string, string>
    remark: string
  }) => request<Account>('/accounts', { method: 'POST', body: JSON.stringify(body) }),
  updateAccount: (
    id: number,
    body: { name: string; config: Record<string, string>; remark: string },
  ) => request<Account>(`/accounts/${id}`, { method: 'PUT', body: JSON.stringify(body) }),
  deleteAccount: (id: number) =>
    request<{ ok: boolean }>(`/accounts/${id}`, { method: 'DELETE' }),
  remoteDomains: (id: number) => request<RemoteDomain[]>(`/accounts/${id}/remote-domains`),

  domains: (params: ListParams) => request<Page<Domain>>(`/domains${query(params)}`),
  domainOptions: () =>
    request<{ id: number; name: string; account_name: string }[]>('/domains/options'),
  getDomain: (id: number) => request<Domain>(`/domains/${id}`),
  createDomain: (body: { account_id: number; name: string; remote_id: string; remark: string }) =>
    request<Domain>('/domains', { method: 'POST', body: JSON.stringify(body) }),
  deleteDomain: (id: number) =>
    request<{ ok: boolean }>(`/domains/${id}`, { method: 'DELETE' }),

  records: (domainId: number) => request<DNSRecord[]>(`/domains/${domainId}/records`),
  createRecord: (domainId: number, body: Record<string, unknown>) =>
    request<DNSRecord>(`/domains/${domainId}/records`, {
      method: 'POST',
      body: JSON.stringify(body),
    }),
  updateRecord: (domainId: number, recordId: string, body: Record<string, unknown>) =>
    request<DNSRecord>(`/domains/${domainId}/records/${encodeURIComponent(recordId)}`, {
      method: 'PUT',
      body: JSON.stringify(body),
    }),
  deleteRecord: (domainId: number, recordId: string) =>
    request<{ ok: boolean }>(
      `/domains/${domainId}/records/${encodeURIComponent(recordId)}`,
      { method: 'DELETE' },
    ),

  users: (params: ListParams) => request<Page<User>>(`/users${query(params)}`),
  createUser: (body: { username: string; password: string; role: number }) =>
    request<User>('/users', { method: 'POST', body: JSON.stringify(body) }),
  updateUser: (id: number, body: { role: number; status: number }) =>
    request<User>(`/users/${id}`, { method: 'PUT', body: JSON.stringify(body) }),
  deleteUser: (id: number) => request<{ ok: boolean }>(`/users/${id}`, { method: 'DELETE' }),
  rotateAPIKey: (id: number) =>
    request<{ api_key: string }>(`/users/${id}/apikey`, { method: 'POST' }),
  permissions: (id: number) =>
    request<{ user: User; permissions: Permission[] }>(`/users/${id}/permissions`),
  setPermissions: (id: number, permissions: { domain: string; sub: string }[]) =>
    request<{ permissions: Permission[] }>(`/users/${id}/permissions`, {
      method: 'PUT',
      body: JSON.stringify({ permissions }),
    }),

  logs: (params: ListParams) => request<Page<LogEntry>>(`/logs${query(params)}`),

  settings: () => request<Settings>('/settings'),
  clientIPSources: () => request<ClientIPSource[]>('/settings/client-ip-sources'),
  updateSettings: (body: Partial<Settings>) =>
    request<Settings>('/settings', { method: 'PUT', body: JSON.stringify(body) }),
}
