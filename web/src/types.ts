// 与 Go 端 model.go 的 json tag 一一对应

export interface Page<T> {
  data: T[]
  count: number
  total: number
  limit: number
  offset: number
}

export interface User {
  id: number
  name: string
  /** 登录名；没有登录名的普通用户为空串 */
  username?: string
  /** RBAC 角色：user 普通用户，admin 管理员 */
  role: 'user' | 'admin'
  version: number
  created_at: string
  updated_at: string
}

/** POST /api/auth/login 的返回体 */
export interface LoginResult {
  token: string
  expires_at: string
  user: User
}

export type ProductStatus = 'on_sale' | 'off_shelf'

export interface Category {
  id: number
  name: string
  version: number
  created_at: string
  updated_at: string
}

export interface Product {
  id: number
  name: string
  price_cents: number
  stock: number
  status: ProductStatus
  /** nil/缺失表示未分类 */
  category_id: number | null
  version: number
  created_at: string
  updated_at: string
}

export interface OrderItem {
  product_id: number
  product_name: string
  unit_price_cents: number
  quantity: number
}

/** 订单状态机：created → paid / cancelled */
export type OrderStatus = 'created' | 'paid' | 'cancelled'

export interface Order {
  id: number
  user_id: number
  total_cents: number
  status: OrderStatus
  items?: OrderItem[]
  created_at: string
  updated_at: string
}
