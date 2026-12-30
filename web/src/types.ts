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

/** 订单状态机：created → paid → shipped → completed；created 也可直接 → cancelled；退款审核通过后 → refunded */
export type OrderStatus =
  | 'created'
  | 'paid'
  | 'shipped'
  | 'completed'
  | 'cancelled'
  | 'refunded'

/** 订单轨迹事件，action 与订单状态同名 */
export interface OrderEvent {
  id: number
  action: string
  actor_user_id: number | null
  note: string
  created_at: string
}

export interface Order {
  id: number
  user_id: number
  total_cents: number
  status: OrderStatus
  tracking_no: string | null
  shipped_at: string | null
  completed_at: string | null
  items?: OrderItem[]
  events?: OrderEvent[]
  created_at: string
  updated_at: string
}

/** 整单退款申请状态：pending → approved / rejected / cancelled；后三者为终态 */
export type RefundStatus = 'pending' | 'approved' | 'rejected' | 'cancelled'

export interface Refund {
  id: number
  order_id: number
  user_id: number
  amount_cents: number
  reason: string
  status: RefundStatus
  admin_note: string
  handled_by: number | null
  handled_at: string | null
  created_at: string
  updated_at: string
}

/** 商品评价状态：published 展示中（计入评分），hidden 被管理员隐藏 */
export type ReviewStatus = 'published' | 'hidden'

export interface Review {
  id: number
  order_id: number
  product_id: number
  /** 列表查询 join 出来的商品名 */
  product_name?: string
  user_id: number
  /** 列表查询 join 出来的买家显示名 */
  user_name?: string
  /** 1–5 星 */
  rating: number
  content: string
  status: ReviewStatus
  admin_reply: string
  replied_by: number | null
  replied_at: string | null
  created_at: string
  updated_at: string
}

/** 某个商品已发布评价的分页 + 评分汇总 */
export interface ProductReviewPage extends Page<Review> {
  average_rating: number
  review_count: number
}
