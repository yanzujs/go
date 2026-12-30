import { clearSession, getToken, saveAuthNotice } from './session'
import type {
  Category,
  LoginResult,
  Order,
  Page,
  Product,
  ProductReviewPage,
  ProductStatus,
  Refund,
  Review,
  ReviewStatus,
  User,
} from './types'

export interface ListParams {
  q?: string
  sort?: string
  order?: 'asc' | 'desc'
  limit?: number
  offset?: number
  category_id?: number
}

export interface ProductPatch {
  name?: string
  price_cents?: number
  stock?: number
  status?: ProductStatus
  category_id?: number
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

const LOGIN_PATH = '/api/auth/login'

// 后端设置 API_KEY 后，/api 下所有请求（含登录）都必须带 X-API-Key。
// 在 web/.env.local 写 VITE_API_KEY=<同一个值>，Vite 会在启动/构建时注入。
// 注意：这个值会被打进浏览器产物，只能当网关级的粗粒度门禁，不能当应用层机密。
const API_KEY = (import.meta.env.VITE_API_KEY as string | undefined)?.trim()

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const headers = new Headers(init?.headers)
  if (init?.body) headers.set('Content-Type', 'application/json')
  if (API_KEY) headers.set('X-API-Key', API_KEY)

  // 除了登录本身，所有请求都自动带上 token
  const token = getToken()
  if (token) headers.set('Authorization', `Bearer ${token}`)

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

  if (!res.ok) {
    // 401 = token 过期、没登录，或同一账号在别处登录后被顶下线。清掉本地状态回登录页；
    // 登录接口自己的 401 是"密码错了"，交给页面提示，不跳转。
    if (res.status === 401 && path !== LOGIN_PATH) {
      clearSession()
      const reason = (body as { error?: string } | null)?.error
      saveAuthNotice(reason ?? '登录状态已失效，请重新登录')
      window.location.replace('/login')
    }
    throw new ApiError(res.status, body)
  }
  return body as T
}

export const authApi = {
  login: (username: string, password: string) =>
    request<LoginResult>(LOGIN_PATH, {
      method: 'POST',
      body: JSON.stringify({ username, password }),
    }),
  register: (username: string, password: string) =>
    request<{ user: User }>('/api/auth/register', {
      method: 'POST',
      body: JSON.stringify({ username, password }),
    }),
  // 用 token 换"当前是谁"：刷新页面时用它覆盖 localStorage 里的旧资料
  me: () => request<User>('/api/users/me'),
}

export interface CreateUserInput {
  name: string
  username: string
  password: string
  role: User['role']
}

export const usersApi = {
  list: (p: ListParams) => request<Page<User>>(`/api/users${buildQuery({ ...p })}`),
  get: (id: number) => request<User>(`/api/users/${id}`),
  create: (input: CreateUserInput) =>
    request<User>('/api/users', { method: 'POST', body: JSON.stringify(input) }),
  update: (id: number, name: string, version: number) =>
    request<User>(`/api/users/${id}`, {
      method: 'PATCH',
      body: JSON.stringify({ name, version }),
    }),
  updateRole: (id: number, role: User['role'], version: number) =>
    request<User>(`/api/users/${id}/role`, {
      method: 'PATCH',
      body: JSON.stringify({ role, version }),
    }),
  remove: (id: number) =>
    request<{ deleted: number }>(`/api/users/${id}`, { method: 'DELETE' }),
}

export const productsApi = {
  list: (p: ListParams) => request<Page<Product>>(`/api/products${buildQuery({ ...p })}`),
  create: (name: string, priceCents: number, stock: number, categoryId?: number) =>
    request<Product>('/api/products', {
      method: 'POST',
      body: JSON.stringify({ name, price_cents: priceCents, stock, category_id: categoryId ?? 0 }),
    }),
  update: (id: number, patch: ProductPatch) =>
    request<Product>(`/api/products/${id}`, {
      method: 'PATCH',
      body: JSON.stringify(patch),
    }),
  remove: (id: number) =>
    request<{ deleted: number }>(`/api/products/${id}`, { method: 'DELETE' }),
}

export const categoriesApi = {
  list: (p: ListParams) => request<Page<Category>>(`/api/categories${buildQuery({ ...p })}`),
  get: (id: number) => request<Category>(`/api/categories/${id}`),
  create: (name: string) =>
    request<Category>('/api/categories', { method: 'POST', body: JSON.stringify({ name }) }),
  update: (id: number, name: string, version: number) =>
    request<Category>(`/api/categories/${id}`, {
      method: 'PATCH',
      body: JSON.stringify({ name, version }),
    }),
  remove: (id: number) =>
    request<{ deleted: number }>(`/api/categories/${id}`, { method: 'DELETE' }),
}

export const ordersApi = {
  list: (p: ListParams & { user_id?: number }) =>
    request<Page<Order>>(`/api/orders${buildQuery({ ...p })}`),
  get: (id: number) => request<Order>(`/api/orders/${id}`),
  // Idempotency-Key 让"重试/双击"不会变成两张单：同一个 key 只会真正创建一次。
  create: (userId: number, items: { product_id: number; quantity: number }[], idempotencyKey?: string) =>
    request<Order>('/api/orders', {
      method: 'POST',
      headers: idempotencyKey ? { 'Idempotency-Key': idempotencyKey } : undefined,
      body: JSON.stringify({ user_id: userId, items }),
    }),
  pay: (id: number) => request<Order>(`/api/orders/${id}/pay`, { method: 'POST' }),
  cancel: (id: number) => request<Order>(`/api/orders/${id}/cancel`, { method: 'POST' }),
  // 管理员发货，必须带物流单号
  ship: (id: number, trackingNo: string) =>
    request<Order>(`/api/orders/${id}/ship`, {
      method: 'POST',
      body: JSON.stringify({ tracking_no: trackingNo }),
    }),
  // 买家确认收货（管理员也可代为确认）
  confirm: (id: number) => request<Order>(`/api/orders/${id}/confirm`, { method: 'POST' }),
}

export const refundsApi = {
  // 普通用户只会拿到自己的申请；管理员可按订单、用户、状态筛选
  list: (p: ListParams & { status?: string; order_id?: number }) =>
    request<Page<Refund>>(`/api/refunds${buildQuery({ ...p })}`),
  get: (id: number) => request<Refund>(`/api/refunds/${id}`),
  // 为订单发起整单退款申请
  apply: (orderId: number, reason: string) =>
    request<Refund>(`/api/orders/${orderId}/refunds`, {
      method: 'POST',
      body: JSON.stringify({ reason }),
    }),
  // 买家撤销自己待审核的申请（管理员也可调用）
  cancel: (id: number) => request<Refund>(`/api/refunds/${id}/cancel`, { method: 'POST' }),
  // 管理员审核：通过时订单变为已退款并回补库存；驳回必须填写原因
  approve: (id: number) => request<Refund>(`/api/refunds/${id}/approve`, { method: 'POST' }),
  reject: (id: number, note: string) =>
    request<Refund>(`/api/refunds/${id}/reject`, {
      method: 'POST',
      body: JSON.stringify({ note }),
    }),
}

export const reviewsApi = {
  // 普通用户只会拿到自己的评价；管理员会拿到全部，并可筛选
  list: (
    p: ListParams & {
      user_id?: number
      product_id?: number
      order_id?: number
      rating?: number
      status?: string
    },
  ) => request<Page<Review>>(`/api/reviews${buildQuery({ ...p })}`),
  get: (id: number) => request<Review>(`/api/reviews/${id}`),
  // 买家对已完成订单里的商品提交评价（同一订单同一商品只能评价一次）
  create: (
    orderId: number,
    input: { product_id: number; rating: number; content: string },
  ) =>
    request<Review>(`/api/orders/${orderId}/reviews`, {
      method: 'POST',
      body: JSON.stringify(input),
    }),
  // 某商品已发布的评价 + 平均分/评价数
  listByProduct: (productId: number, p: { limit?: number; offset?: number }) =>
    request<ProductReviewPage>(`/api/products/${productId}/reviews${buildQuery({ ...p })}`),
  // 管理员：隐藏 / 恢复展示
  setStatus: (id: number, status: ReviewStatus) =>
    request<Review>(`/api/reviews/${id}/status`, {
      method: 'PATCH',
      body: JSON.stringify({ status }),
    }),
  // 管理员：回复评价
  reply: (id: number, reply: string) =>
    request<Review>(`/api/reviews/${id}/reply`, {
      method: 'PATCH',
      body: JSON.stringify({ reply }),
    }),
}
