import { useCallback, useEffect, useRef, useState } from 'react'
import {
  App,
  Button,
  Form,
  Input,
  InputNumber,
  Modal,
  Popconfirm,
  Rate,
  Select,
  Space,
  Spin,
  Table,
  Tag,
  Timeline,
} from 'antd'
import type { TableProps } from 'antd'
import { DeleteOutlined, PlusOutlined } from '@ant-design/icons'
import dayjs from 'dayjs'
import { describeError, ordersApi, productsApi, refundsApi, reviewsApi } from '../api'
import { useAuth } from '../auth'
import type { Order, OrderItem, OrderStatus, Product } from '../types'

interface OrderFormValues {
  user_id: number
  items: { product_id: number; quantity: number }[]
}

const yuan = (cents: number) => `¥${(cents / 100).toFixed(2)}`

const statusMeta: Record<OrderStatus, { color: string; text: string }> = {
  created: { color: 'blue', text: '待支付' },
  paid: { color: 'gold', text: '已支付' },
  shipped: { color: 'cyan', text: '已发货' },
  completed: { color: 'green', text: '已完成' },
  cancelled: { color: 'default', text: '已取消' },
  refunded: { color: 'magenta', text: '已退款' },
}

const eventText: Record<string, string> = {
  created: '创建订单',
  paid: '支付成功',
  shipped: '已发货',
  completed: '确认收货',
  cancelled: '取消订单',
  refunded: '退款完成',
}

export default function OrdersPage() {
  const { message } = App.useApp()
  const { user } = useAuth()
  const isAdmin = user?.role === 'admin'

  const [rows, setRows] = useState<Order[]>([])
  const [total, setTotal] = useState(0)
  const [loading, setLoading] = useState(false)
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(10)
  const [userIdInput, setUserIdInput] = useState<number | null>(null)
  const [userId, setUserId] = useState<number | null>(null)

  // 明细不在列表接口里，展开时单独 GET /api/orders/:id
  const [details, setDetails] = useState<Record<number, Order | 'loading'>>({})

  const [open, setOpen] = useState(false)
  const [saving, setSaving] = useState(false)
  const [products, setProducts] = useState<Product[]>([])
  const [form] = Form.useForm<OrderFormValues>()

  const [shipOpen, setShipOpen] = useState(false)
  const [shipTarget, setShipTarget] = useState<Order | null>(null)
  const [shipping, setShipping] = useState(false)
  const [shipForm] = Form.useForm<{ tracking_no: string }>()

  const [refundOpen, setRefundOpen] = useState(false)
  const [refundTarget, setRefundTarget] = useState<Order | null>(null)
  const [refunding, setRefunding] = useState(false)
  const [refundForm] = Form.useForm<{ reason: string }>()

  const [reviewOpen, setReviewOpen] = useState(false)
  const [reviewTarget, setReviewTarget] = useState<Order | null>(null)
  const [reviewLoading, setReviewLoading] = useState(false)
  const [reviewSaving, setReviewSaving] = useState(false)
  const [reviewItems, setReviewItems] = useState<OrderItem[]>([])
  const [reviewedIds, setReviewedIds] = useState<number[]>([])
  const [reviewForm] = Form.useForm<{
    product_id: number
    rating: number
    content: string
  }>()

  // 幂等键：打开弹窗时生成一次，提交失败重试沿用同一个，
  // 成功后换新的。这样双击/网络重试在服务端只会落一张单。
  const idemKey = useRef('')

  const reload = useCallback(async () => {
    setLoading(true)
    try {
      const res = await ordersApi.list({
        // 普通用户的列表由后端强制限定为本人订单，只有管理员能按 user_id 过滤
        user_id: isAdmin ? (userId ?? undefined) : undefined,
        limit: pageSize,
        offset: (page - 1) * pageSize,
      })
      setRows(res.data)
      setTotal(res.total)
    } catch (e) {
      message.error(describeError(e))
    } finally {
      setLoading(false)
    }
  }, [isAdmin, userId, page, pageSize, message])

  useEffect(() => {
    void reload()
  }, [reload])

  const dropDetail = (id: number) =>
    setDetails((prev) => {
      const next = { ...prev }
      delete next[id]
      return next
    })

  const loadDetail = async (id: number) => {
    setDetails((prev) => ({ ...prev, [id]: 'loading' }))
    try {
      const o = await ordersApi.get(id)
      setDetails((prev) => ({ ...prev, [id]: o }))
    } catch (e) {
      message.error(describeError(e))
      dropDetail(id)
    }
  }

  const openCreate = async () => {
    form.resetFields()
    idemKey.current = crypto.randomUUID()
    setOpen(true)
    try {
      const res = await productsApi.list({ limit: 100, sort: 'id', order: 'asc' })
      setProducts(res.data)
    } catch (e) {
      message.error(describeError(e))
    }
  }

  const submit = async () => {
    let values: OrderFormValues
    try {
      values = await form.validateFields()
    } catch {
      return
    }

    setSaving(true)
    try {
      // 普通用户只能给自己下单（后端也会用 token 身份覆盖），管理员可替指定用户建单
      const buyerId = isAdmin ? values.user_id : user?.id
      if (!buyerId) {
        message.error('登录状态已失效，请重新登录')
        return
      }
      const o = await ordersApi.create(buyerId, values.items, idemKey.current)
      message.success(`下单成功，金额 ${yuan(o.total_cents)}`)
      idemKey.current = crypto.randomUUID() // 下一单用新 key
      setOpen(false)
      await reload()
    } catch (e) {
      // 失败不换 key：用户点重试时服务端认得出这是同一次请求
      message.error(describeError(e))
    } finally {
      setSaving(false)
    }
  }

  // 支付/取消成功后，列表和该行缓存的明细都要刷新
  const changeStatus = async (id: number, action: (id: number) => Promise<Order>, done: string) => {
    try {
      await action(id)
      message.success(done)
      dropDetail(id)
      await reload()
    } catch (e) {
      message.error(describeError(e))
    }
  }

  const openShip = (o: Order) => {
    setShipTarget(o)
    shipForm.resetFields()
    setShipOpen(true)
  }

  const submitShip = async () => {
    if (!shipTarget) return
    let values: { tracking_no: string }
    try {
      values = await shipForm.validateFields()
    } catch {
      return
    }

    setShipping(true)
    try {
      await ordersApi.ship(shipTarget.id, values.tracking_no)
      message.success('已发货')
      setShipOpen(false)
      dropDetail(shipTarget.id)
      await reload()
    } catch (e) {
      message.error(describeError(e))
    } finally {
      setShipping(false)
    }
  }

  const openRefund = (o: Order) => {
    setRefundTarget(o)
    refundForm.resetFields()
    setRefundOpen(true)
  }

  const submitRefund = async () => {
    if (!refundTarget) return
    let values: { reason: string }
    try {
      values = await refundForm.validateFields()
    } catch {
      return
    }

    setRefunding(true)
    try {
      await refundsApi.apply(refundTarget.id, values.reason)
      message.success('退款申请已提交，可在“售后退款”页查看审核进度')
      setRefundOpen(false)
      await reload()
    } catch (e) {
      message.error(describeError(e))
    } finally {
      setRefunding(false)
    }
  }

  const openReview = async (o: Order) => {
    setReviewTarget(o)
    setReviewItems([])
    setReviewedIds([])
    reviewForm.resetFields()
    reviewForm.setFieldsValue({ rating: 5 })
    setReviewOpen(true)
    setReviewLoading(true)
    try {
      const [detail, existing] = await Promise.all([
        ordersApi.get(o.id),
        reviewsApi.list({ order_id: o.id, limit: 100 }),
      ])
      const items = detail.items ?? []
      const reviewed = existing.data.map((r) => r.product_id)
      setReviewItems(items)
      setReviewedIds(reviewed)
      const first = items.find((it) => !reviewed.includes(it.product_id))
      reviewForm.setFieldsValue({ product_id: first?.product_id, rating: 5 })
    } catch (e) {
      message.error(describeError(e))
      setReviewOpen(false)
    } finally {
      setReviewLoading(false)
    }
  }

  const submitReview = async () => {
    if (!reviewTarget) return
    let values: { product_id: number; rating: number; content: string }
    try {
      values = await reviewForm.validateFields()
    } catch {
      return
    }

    setReviewSaving(true)
    try {
      await reviewsApi.create(reviewTarget.id, values)
      message.success('评价已提交')
      setReviewOpen(false)
      await reload()
    } catch (e) {
      message.error(describeError(e))
    } finally {
      setReviewSaving(false)
    }
  }

  const reviewProductOptions = reviewItems.map((it) => {
    const reviewed = reviewedIds.includes(it.product_id)
    return {
      value: it.product_id,
      label: `${it.product_name} ×${it.quantity}${reviewed ? ' · 已评价' : ''}`,
      disabled: reviewed,
    }
  })
  const allReviewed =
    reviewItems.length > 0 && reviewItems.every((it) => reviewedIds.includes(it.product_id))

  const productOptions = products.map((p) => ({
    value: p.id,
    label: `${p.name}  ${yuan(p.price_cents)}  库存 ${p.stock}`,
    disabled: p.status !== 'on_sale' || p.stock <= 0,
  }))

  const itemColumns: TableProps<OrderItem>['columns'] = [
    { title: '商品 ID', dataIndex: 'product_id', width: 90 },
    { title: '商品名', dataIndex: 'product_name' },
    { title: '单价', dataIndex: 'unit_price_cents', width: 110, render: (v: number) => yuan(v) },
    { title: '数量', dataIndex: 'quantity', width: 80 },
    {
      title: '小计',
      width: 120,
      render: (_: unknown, it: OrderItem) => yuan(it.unit_price_cents * it.quantity),
    },
  ]

  const columns: TableProps<Order>['columns'] = [
    { title: '订单号', dataIndex: 'id', width: 100 },
    { title: '用户 ID', dataIndex: 'user_id', width: 100 },
    {
      title: '金额',
      dataIndex: 'total_cents',
      width: 120,
      render: (v: number) => yuan(v),
    },
    {
      title: '状态',
      dataIndex: 'status',
      width: 110,
      render: (v: OrderStatus) => {
        const m = statusMeta[v] ?? { color: 'default', text: v }
        return <Tag color={m.color}>{m.text}</Tag>
      },
    },
    {
      title: '物流单号',
      dataIndex: 'tracking_no',
      width: 160,
      render: (v: string | null) => v || '—',
    },
    {
      title: '创建时间',
      dataIndex: 'created_at',
      render: (v: string) => dayjs(v).format('YYYY-MM-DD HH:mm:ss'),
    },
    {
      title: '操作',
      width: 200,
      render: (_, o) => {
        if (o.status === 'created') {
          return (
            <Space size={0}>
              <Button
                type="link"
                size="small"
                onClick={() => changeStatus(o.id, ordersApi.pay, '已支付')}
              >
                支付
              </Button>
              <Popconfirm
                title={`取消订单 #${o.id}？`}
                description="取消后商品库存会退回"
                onConfirm={() => changeStatus(o.id, ordersApi.cancel, '已取消')}
              >
                <Button type="link" size="small" danger>
                  取消
                </Button>
              </Popconfirm>
            </Space>
          )
        }
        if (o.status === 'paid') {
          return (
            <Space size={0}>
              {isAdmin ? (
                <Button type="link" size="small" onClick={() => openShip(o)}>
                  发货
                </Button>
              ) : (
                <Tag bordered={false}>待发货</Tag>
              )}
              <Button type="link" size="small" onClick={() => openRefund(o)}>
                申请退款
              </Button>
            </Space>
          )
        }
        if (o.status === 'shipped') {
          return (
            <Space size={0}>
              <Popconfirm
                title={`确认已收到订单 #${o.id} 的商品？`}
                onConfirm={() => changeStatus(o.id, ordersApi.confirm, '已确认收货')}
              >
                <Button type="link" size="small">
                  确认收货
                </Button>
              </Popconfirm>
              <Button type="link" size="small" onClick={() => openRefund(o)}>
                申请退款
              </Button>
            </Space>
          )
        }
        if (o.status === 'completed') {
          return (
            <Space size={0}>
              <Button type="link" size="small" onClick={() => openRefund(o)}>
                申请退款
              </Button>
              {o.user_id === user?.id && (
                <Button type="link" size="small" onClick={() => void openReview(o)}>
                  评价
                </Button>
              )}
            </Space>
          )
        }
        return <Tag bordered={false}>不可操作</Tag>
      },
    },
  ]

  return (
    <>
      <div className="page-toolbar">
        {isAdmin && (
          <div className="toolbar-group">
            <InputNumber
              min={1}
              placeholder="用户 ID"
              style={{ width: 140 }}
              value={userIdInput}
              onChange={(v) => setUserIdInput(v ?? null)}
            />
            <Button
              onClick={() => {
                setUserId(userIdInput)
                setPage(1)
              }}
            >
              查询
            </Button>
          </div>
        )}
        <div className="toolbar-group" style={isAdmin ? undefined : { marginLeft: 'auto' }}>
          <Button type="primary" icon={<PlusOutlined />} onClick={() => void openCreate()}>
            创建订单
          </Button>
        </div>
      </div>

      <Table<Order>
        rowKey="id"
        size="middle"
        loading={loading}
        columns={columns}
        dataSource={rows}
        onChange={(pag) => {
          setPage(pag.current ?? 1)
          setPageSize(pag.pageSize ?? 10)
        }}
        expandable={{
          expandedRowRender: (o) => {
            const d = details[o.id]
            if (!d || d === 'loading') return <Spin size="small" />
            return (
              <>
                <Table<OrderItem>
                  rowKey="product_id"
                  size="small"
                  pagination={false}
                  columns={itemColumns}
                  dataSource={d.items ?? []}
                />
                {d.events && d.events.length > 0 && (
                  <div style={{ marginTop: 14 }}>
                    <strong>订单轨迹</strong>
                    <Timeline
                      style={{ marginTop: 10 }}
                      items={d.events.map((e) => ({
                        children: `${dayjs(e.created_at).format('YYYY-MM-DD HH:mm:ss')} · ${
                          eventText[e.action] ?? e.action
                        }${e.note ? ` · ${e.note}` : ''}`,
                      }))}
                    />
                  </div>
                )}
              </>
            )
          },
          onExpand: (expanded, o) => {
            if (expanded) void loadDetail(o.id)
          },
        }}
        pagination={{
          current: page,
          pageSize,
          total,
          showSizeChanger: true,
          showTotal: (t) => `共 ${t} 条`,
        }}
      />

      <Modal
        title="创建订单"
        open={open}
        onOk={submit}
        confirmLoading={saving}
        onCancel={() => setOpen(false)}
        width={680}
        destroyOnHidden
      >
        <Form form={form} layout="vertical">
          {isAdmin ? (
            <Form.Item
              name="user_id"
              label="用户 ID"
              rules={[{ required: true, message: '请输入用户 ID' }]}
            >
              <InputNumber min={1} style={{ width: '100%' }} placeholder="例如：1" />
            </Form.Item>
          ) : (
            <Form.Item label="下单用户">
              <span>
                {user?.name}（ID：{user?.id}）
              </span>
            </Form.Item>
          )}

          <Form.List
            name="items"
            rules={[
              {
                validator: async (_rule, value: unknown[]) => {
                  if (!value || value.length === 0) throw new Error('至少添加一件商品')
                },
              },
            ]}
          >
            {(fields, { add, remove }, { errors }) => (
              <>
                {fields.map((field) => (
                  <Space
                    key={field.key}
                    align="baseline"
                    style={{ display: 'flex', marginBottom: 8 }}
                  >
                    <Form.Item
                      name={[field.name, 'product_id']}
                      rules={[{ required: true, message: '选择商品' }]}
                      style={{ marginBottom: 0 }}
                    >
                      <Select
                        showSearch
                        optionFilterProp="label"
                        style={{ width: 360 }}
                        placeholder="选择商品"
                        options={productOptions}
                      />
                    </Form.Item>
                    <Form.Item
                      name={[field.name, 'quantity']}
                      rules={[{ required: true, message: '数量' }]}
                      style={{ marginBottom: 0 }}
                    >
                      <InputNumber min={1} max={99} placeholder="数量" />
                    </Form.Item>
                    <Button
                      type="text"
                      danger
                      icon={<DeleteOutlined />}
                      onClick={() => remove(field.name)}
                    />
                  </Space>
                ))}
                <Button type="dashed" block icon={<PlusOutlined />} onClick={() => add()}>
                  添加商品
                </Button>
                <Form.ErrorList errors={errors} />
              </>
            )}
          </Form.List>
        </Form>
      </Modal>

      <Modal
        title={shipTarget ? `订单 #${shipTarget.id} 发货` : '发货'}
        open={shipOpen}
        onOk={submitShip}
        confirmLoading={shipping}
        onCancel={() => setShipOpen(false)}
        destroyOnHidden
      >
        <Form form={shipForm} layout="vertical">
          <Form.Item
            name="tracking_no"
            label="物流单号"
            rules={[
              { required: true, message: '请输入物流单号' },
              { whitespace: true, message: '物流单号不能为空白' },
              { max: 64, message: '最多 64 个字符' },
            ]}
          >
            <Input placeholder="例如：SF1234567890" />
          </Form.Item>
        </Form>
      </Modal>

      <Modal
        title={refundTarget ? `订单 #${refundTarget.id} 申请退款` : '申请退款'}
        open={refundOpen}
        onOk={submitRefund}
        confirmLoading={refunding}
        onCancel={() => setRefundOpen(false)}
        okText="提交申请"
        destroyOnHidden
      >
        {refundTarget && (
          <p style={{ marginBottom: 12 }}>
            订单金额 {yuan(refundTarget.total_cents)}，本次为<strong>整单退款</strong>。
            管理员审核通过后，订单会变为“已退款”，商品库存自动回补；被驳回或撤销后可以重新申请。
          </p>
        )}
        <Form form={refundForm} layout="vertical">
          <Form.Item
            name="reason"
            label="退款原因"
            rules={[
              { required: true, message: '请填写退款原因' },
              { whitespace: true, message: '退款原因不能为空白' },
              { max: 200, message: '最多 200 个字符' },
            ]}
          >
            <Input.TextArea
              rows={3}
              maxLength={200}
              showCount
              placeholder="例如：商品与描述不符，不想要了"
            />
          </Form.Item>
        </Form>
      </Modal>

      <Modal
        title={reviewTarget ? `订单 #${reviewTarget.id} 评价商品` : '评价商品'}
        open={reviewOpen}
        onOk={submitReview}
        confirmLoading={reviewSaving}
        onCancel={() => setReviewOpen(false)}
        okText="提交评价"
        okButtonProps={{ disabled: reviewLoading || allReviewed }}
        destroyOnHidden
      >
        {reviewLoading ? (
          <div style={{ textAlign: 'center', padding: '24px 0' }}>
            <Spin />
          </div>
        ) : allReviewed ? (
          <p>这个订单里的商品都已经评价过了，可在“商品评价”页查看。</p>
        ) : (
          <Form form={reviewForm} layout="vertical">
            <Form.Item
              name="product_id"
              label="评价商品"
              rules={[{ required: true, message: '请选择要评价的商品' }]}
            >
              <Select placeholder="选择订单里的商品" options={reviewProductOptions} />
            </Form.Item>
            <Form.Item
              name="rating"
              label="评分"
              rules={[{ required: true, message: '请选择评分' }]}
            >
              <Rate />
            </Form.Item>
            <Form.Item
              name="content"
              label="评价内容"
              rules={[
                { required: true, message: '请填写评价内容' },
                { whitespace: true, message: '评价内容不能为空白' },
                { max: 500, message: '最多 500 个字符' },
              ]}
            >
              <Input.TextArea
                rows={3}
                maxLength={500}
                showCount
                placeholder="说说这个商品的使用感受"
              />
            </Form.Item>
            <p style={{ color: 'rgba(128,128,128,0.9)', fontSize: 12, marginBottom: 0 }}>
              每个订单里的每种商品只能评价一次，提交后暂不支持修改。
            </p>
          </Form>
        )}
      </Modal>
    </>
  )
}
