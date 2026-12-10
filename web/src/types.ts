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
  version: number
  created_at: string
  updated_at: string
}

export type ProductStatus = 'on_sale' | 'off_shelf'

export interface Product {
  id: number
  name: string
  price_cents: number
  stock: number
  status: ProductStatus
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

export interface Order {
  id: number
  user_id: number
  total_cents: number
  status: string
  items?: OrderItem[]
  created_at: string
  updated_at: string
}
