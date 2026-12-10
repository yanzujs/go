import type { Order, Page, Product, ProductStatus, User } from './types'

export interface ListParams {
  q?: string
  sort?: string
  order?: 'asc' | 'desc'
  limit?: number
  offset?: number
}

export interface ProductPatch {
  name?: string
  price_cents?: number
  stock?: number
  status?: ProductStatus
  version: number
}

// 后端统一错误体：{ error, field?, current_version? }
export class ApiError extends Error {
  readonly status: number
  readonly field?: string
  readonly currentVersion?: number

  constructor(status: number, body: unknown) {
    const b = (body ?? {}) as { error?: string; field?: string; current_version?: number }
    super(b.error ?? `请求失败（HTTP ${status}）`)
    this.name = 'ApiError'
    this.status = status
    this.field = b.field
    this.currentVersion = b.current_version
  }
}

export function describeError(e: unknown): string {
  if (e instanceof ApiError) return e.field ? `${e.message}（${e.field}）` : e.message
  return e instanceof Error ? e.message : String(e)
}

function buildQuery(params: Record<string, string | number | undefined>): string {
  const sp = new URLSearchParams()
  for (const [k, v] of Object.entries(params)) {
    if (v !== undefined && v !== '') sp.set(k, String(v))
  }
  const s = sp.toString()
  return s ? `?${s}` : ''
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const headers = new Headers(init?.headers)
  if (init?.body) headers.set('Content-Type', 'application/json')

  const res = await fetch(path, { ...init, headers })
  const text = await res.text()
  let body: unknown = null
  if (text) {
    try {
      body = JSON.parse(text)
    } catch {
      body = { error: text }
    }
  }
  if (!res.ok) throw new ApiError(res.status, body)
  return body as T
}

export const usersApi = {
  list: (p: ListParams) => request<Page<User>>(`/api/users${buildQuery({ ...p })}`),
  get: (id: number) => request<User>(`/api/users/${id}`),
  create: (name: string) =>
    request<User>('/api/users', { method: 'POST', body: JSON.stringify({ name }) }),
  update: (id: number, name: string, version: number) =>
    request<User>(`/api/users/${id}`, {
      method: 'PATCH',
      body: JSON.stringify({ name, version }),
    }),
  remove: (id: number) =>
    request<{ deleted: number }>(`/api/users/${id}`, { method: 'DELETE' }),
}

export const productsApi = {
  list: (p: ListParams) => request<Page<Product>>(`/api/products${buildQuery({ ...p })}`),
  create: (name: string, priceCents: number, stock: number) =>
    request<Product>('/api/products', {
      method: 'POST',
      body: JSON.stringify({ name, price_cents: priceCents, stock }),
    }),
  update: (id: number, patch: ProductPatch) =>
    request<Product>(`/api/products/${id}`, {
      method: 'PATCH',
      body: JSON.stringify(patch),
    }),
  remove: (id: number) =>
    request<{ deleted: number }>(`/api/products/${id}`, { method: 'DELETE' }),
}

export const ordersApi = {
  list: (p: ListParams & { user_id?: number }) =>
    request<Page<Order>>(`/api/orders${buildQuery({ ...p })}`),
  get: (id: number) => request<Order>(`/api/orders/${id}`),
  create: (userId: number, items: { product_id: number; quantity: number }[]) =>
    request<Order>('/api/orders', {
      method: 'POST',
      body: JSON.stringify({ user_id: userId, items }),
    }),
}
