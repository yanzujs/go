import { useCallback, useEffect, useRef, useState } from 'react'
import {
  App,
  Button,
  Form,
  InputNumber,
  Modal,
  Popconfirm,
  Select,
  Space,
  Spin,
  Table,
  Tag,
} from 'antd'
import type { TableProps } from 'antd'
import { DeleteOutlined, PlusOutlined } from '@ant-design/icons'
import dayjs from 'dayjs'
import { describeError, ordersApi, productsApi } from '../api'
import { useAuth } from '../auth'
import type { Order, OrderItem, OrderStatus, Product } from '../types'

interface OrderFormValues {
  user_id: number
  items: { product_id: number; quantity: number }[]
}

const yuan = (cents: number) => `¥${(cents / 100).toFixed(2)}`

const statusMeta: Record<OrderStatus, { color: string; text: string }> = {
  created: { color: 'blue', text: '待支付' },
  paid: { color: 'green', text: '已支付' },
  cancelled: { color: 'default', text: '已取消' },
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

  const loadDetail = async (id: number) => {
    setDetails((prev) => ({ ...prev, [id]: 'loading' }))
    try {
      const o = await ordersApi.get(id)
      setDetails((prev) => ({ ...prev, [id]: o }))
    } catch (e) {
      message.error(describeError(e))
      setDetails((prev) => {
        const next = { ...prev }
        delete next[id]
        return next
      })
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
      setDetails((prev) => {
        const next = { ...prev }
        delete next[id]
        return next
      })
      await reload()
    } catch (e) {
      message.error(describeError(e))
    }
  }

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
      title: '创建时间',
      dataIndex: 'created_at',
      render: (v: string) => dayjs(v).format('YYYY-MM-DD HH:mm:ss'),
    },
    {
      title: '操作',
      width: 160,
      render: (_, o) =>
        o.status === 'created' ? (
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
        ) : (
          <Tag bordered={false}>不可操作</Tag>
        ),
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
              <Table<OrderItem>
                rowKey="product_id"
                size="small"
                pagination={false}
                columns={itemColumns}
                dataSource={d.items ?? []}
              />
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
    </>
  )
}
