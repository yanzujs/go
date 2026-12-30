import { useCallback, useEffect, useState } from 'react'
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
} from 'antd'
import type { TableProps } from 'antd'
import { PlusOutlined } from '@ant-design/icons'
import dayjs from 'dayjs'
import { ApiError, categoriesApi, describeError, productsApi, reviewsApi } from '../api'
import { useAuth } from '../auth'
import type { Category, Product, ProductReviewPage, ProductStatus } from '../types'

interface FormValues {
  name: string
  price: number
  stock: number
  status: ProductStatus
  category_id?: number
}

const yuan = (cents: number) => `¥${(cents / 100).toFixed(2)}`

export default function ProductsPage() {
  const { message } = App.useApp()
  const { user } = useAuth()
  const isAdmin = user?.role === 'admin'

  const [rows, setRows] = useState<Product[]>([])
  const [total, setTotal] = useState(0)
  const [loading, setLoading] = useState(false)
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(10)
  const [keyword, setKeyword] = useState('')
  const [sort, setSort] = useState<{ by?: string; order?: 'asc' | 'desc' }>({})
  const [categoryFilter, setCategoryFilter] = useState<number | undefined>(undefined)
  const [categories, setCategories] = useState<Category[]>([])

  const [editing, setEditing] = useState<Product | null>(null)
  const [open, setOpen] = useState(false)
  const [saving, setSaving] = useState(false)
  const [form] = Form.useForm<FormValues>()

  const [expandedReviews, setExpandedReviews] = useState<
    Record<number, ProductReviewPage | 'loading'>
  >({})

  const reload = useCallback(async () => {
    setLoading(true)
    try {
      const res = await productsApi.list({
        q: keyword || undefined,
        sort: sort.by,
        order: sort.order,
        category_id: categoryFilter,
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
  }, [keyword, sort, categoryFilter, page, pageSize, message])

  useEffect(() => {
    void reload()
  }, [reload])

  // 分类下拉/表格展示用完整分类列表（最多 100 个）
  useEffect(() => {
    categoriesApi
      .list({ limit: 100, sort: 'id', order: 'asc' })
      .then((res) => setCategories(res.data))
      .catch((e) => message.error(describeError(e)))
  }, [message])

  const categoryName = (id: number | null | undefined) =>
    id == null ? '未分类' : (categories.find((c) => c.id === id)?.name ?? `#${id}`)

  const onTableChange: TableProps<Product>['onChange'] = (pag, _filters, sorter) => {
    const s = Array.isArray(sorter) ? sorter[0] : sorter
    setPage(pag.current ?? 1)
    setPageSize(pag.pageSize ?? 10)
    setSort(s?.order ? { by: String(s.field), order: s.order === 'ascend' ? 'asc' : 'desc' } : {})
  }

  const openCreate = () => {
    setEditing(null)
    form.resetFields()
    form.setFieldsValue({ stock: 0, status: 'on_sale' })
    setOpen(true)
  }

  const openEdit = (p: Product) => {
    setEditing(p)
    form.setFieldsValue({
      name: p.name,
      price: p.price_cents / 100,
      stock: p.stock,
      status: p.status,
      category_id: p.category_id ?? undefined,
    })
    setOpen(true)
  }

  const handleConflict = async (e: unknown) => {
    if (e instanceof ApiError && e.status === 409) {
      message.warning(`数据已被他人修改（当前版本 ${e.currentVersion}），已刷新列表`)
      await reload()
    } else {
      message.error(describeError(e))
    }
  }

  const submit = async () => {
    let values: FormValues
    try {
      values = await form.validateFields()
    } catch {
      return
    }

    setSaving(true)
    try {
      const priceCents = Math.round(values.price * 100)
      const categoryId = values.category_id ?? 0
      if (editing) {
        await productsApi.update(editing.id, {
          name: values.name,
          price_cents: priceCents,
          stock: values.stock,
          status: values.status,
          category_id: categoryId,
          version: editing.version,
        })
        message.success('已更新')
      } else {
        await productsApi.create(values.name, priceCents, values.stock, categoryId)
        message.success('已创建')
      }
      setOpen(false)
      await reload()
    } catch (e) {
      if (e instanceof ApiError && e.status === 409) setOpen(false)
      await handleConflict(e)
    } finally {
      setSaving(false)
    }
  }

  const toggleStatus = async (p: Product) => {
    const next: ProductStatus = p.status === 'on_sale' ? 'off_shelf' : 'on_sale'
    try {
      await productsApi.update(p.id, { status: next, version: p.version })
      message.success(next === 'on_sale' ? '已上架' : '已下架')
      await reload()
    } catch (e) {
      await handleConflict(e)
    }
  }

  const remove = async (p: Product) => {
    try {
      await productsApi.remove(p.id)
      message.success('已删除')
      await reload()
    } catch (e) {
      message.error(describeError(e))
    }
  }

  const loadProductReviews = async (productId: number) => {
    setExpandedReviews((prev) => ({ ...prev, [productId]: 'loading' }))
    try {
      const res = await reviewsApi.listByProduct(productId, { limit: 5, offset: 0 })
      setExpandedReviews((prev) => ({ ...prev, [productId]: res }))
    } catch (e) {
      message.error(describeError(e))
      setExpandedReviews((prev) => {
        const next = { ...prev }
        delete next[productId]
        return next
      })
    }
  }

  const renderProductReviews = (p: Product) => {
    const d = expandedReviews[p.id]
    if (!d || d === 'loading') return <Spin size="small" />
    if (d.review_count === 0) {
      return <span style={{ color: 'rgba(128,128,128,0.9)' }}>暂无评价</span>
    }
    return (
      <div style={{ padding: '4px 8px' }}>
        <div style={{ marginBottom: 8 }}>
          <Rate disabled allowHalf value={d.average_rating} style={{ fontSize: 15 }} />
          <span style={{ marginLeft: 8 }}>
            {d.average_rating.toFixed(1)} 分 · 共 {d.review_count} 条评价
          </span>
        </div>
        {d.data.map((r) => (
          <div
            key={r.id}
            style={{ padding: '8px 0', borderTop: '1px solid rgba(128,128,128,0.18)' }}
          >
            <div>
              <strong>{r.user_name || `用户 #${r.user_id}`}</strong>{' '}
              <Rate disabled value={r.rating} style={{ fontSize: 12 }} />{' '}
              <span style={{ color: 'rgba(128,128,128,0.9)', fontSize: 12 }}>
                {dayjs(r.created_at).format('YYYY-MM-DD HH:mm')}
              </span>
            </div>
            <div style={{ marginTop: 4, whiteSpace: 'pre-wrap' }}>{r.content}</div>
            {r.admin_reply && <div style={{ marginTop: 4 }}>商家回复：{r.admin_reply}</div>}
          </div>
        ))}
        {d.review_count > d.data.length && (
          <div style={{ marginTop: 6, color: 'rgba(128,128,128,0.9)', fontSize: 12 }}>
            仅显示最新 {d.data.length} 条，共 {d.review_count} 条
          </div>
        )}
      </div>
    )
  }

  const columns: TableProps<Product>['columns'] = [
    { title: 'ID', dataIndex: 'id', width: 80, sorter: true },
    { title: '名称', dataIndex: 'name', sorter: true },
    {
      title: '分类',
      dataIndex: 'category_id',
      width: 120,
      render: (v: number | null) =>
        v == null ? <Tag>未分类</Tag> : <Tag color="blue">{categoryName(v)}</Tag>,
    },
    {
      title: '价格',
      dataIndex: 'price_cents',
      width: 110,
      sorter: true,
      render: (v: number) => yuan(v),
    },
    { title: '库存', dataIndex: 'stock', width: 90, sorter: true },
    {
      title: '状态',
      dataIndex: 'status',
      width: 100,
      render: (v: ProductStatus) =>
        v === 'on_sale' ? <Tag color="green">上架</Tag> : <Tag>下架</Tag>,
    },
    { title: '版本', dataIndex: 'version', width: 80 },
    {
      title: '更新时间',
      dataIndex: 'updated_at',
      width: 180,
      render: (v: string) => dayjs(v).format('YYYY-MM-DD HH:mm:ss'),
    },
    ...(isAdmin
      ? [
          {
            title: '操作',
            width: 200,
            render: (_: unknown, p: Product) => (
              <Space size={0}>
                <Button type="link" size="small" onClick={() => openEdit(p)}>
                  编辑
                </Button>
                <Button type="link" size="small" onClick={() => toggleStatus(p)}>
                  {p.status === 'on_sale' ? '下架' : '上架'}
                </Button>
                <Popconfirm title={`删除商品「${p.name}」？`} onConfirm={() => remove(p)}>
                  <Button type="link" size="small" danger>
                    删除
                  </Button>
                </Popconfirm>
              </Space>
            ),
          },
        ]
      : []),
  ]

  return (
    <>
      <div className="page-toolbar">
        <div className="toolbar-group">
          <Input.Search
            allowClear
            placeholder="按名称搜索"
            style={{ width: 240 }}
            onSearch={(v) => {
              setKeyword(v)
              setPage(1)
            }}
          />
          <Select
            allowClear
            placeholder="按分类筛选"
            style={{ width: 170 }}
            value={categoryFilter}
            onChange={(v: number | undefined) => {
              setCategoryFilter(v ?? undefined)
              setPage(1)
            }}
            options={categories.map((c) => ({ value: c.id, label: c.name }))}
          />
        </div>
        {isAdmin && (
          <div className="toolbar-group">
            <Button type="primary" icon={<PlusOutlined />} onClick={openCreate}>
              新建商品
            </Button>
          </div>
        )}
      </div>

      <Table<Product>
        rowKey="id"
        size="middle"
        loading={loading}
        columns={columns}
        dataSource={rows}
        expandable={{
          expandedRowRender: (p) => renderProductReviews(p),
          onExpand: (expanded, p) => {
            if (expanded) void loadProductReviews(p.id)
          },
        }}
        onChange={onTableChange}
        pagination={{
          current: page,
          pageSize,
          total,
          showSizeChanger: true,
          showTotal: (t) => `共 ${t} 条`,
        }}
      />

      <Modal
        title={editing ? `编辑商品 #${editing.id}` : '新建商品'}
        open={open}
        onOk={submit}
        confirmLoading={saving}
        onCancel={() => setOpen(false)}
        destroyOnHidden
      >
        <Form form={form} layout="vertical">
          <Form.Item
            name="name"
            label="名称"
            rules={[
              { required: true, message: '请输入名称' },
              { max: 80, message: '最多 80 个字符' },
            ]}
          >
            <Input placeholder="例如：机械键盘" />
          </Form.Item>

          <Form.Item
            name="price"
            label="价格（元）"
            rules={[{ required: true, message: '请输入价格' }]}
          >
            <InputNumber min={0.01} step={1} precision={2} style={{ width: '100%' }} />
          </Form.Item>

          <Form.Item name="category_id" label="分类">
            <Select
              allowClear
              placeholder="未分类"
              options={categories.map((c) => ({ value: c.id, label: c.name }))}
            />
          </Form.Item>

          <Form.Item
            name="stock"
            label="库存"
            rules={[{ required: true, message: '请输入库存' }]}
          >
            <InputNumber min={0} precision={0} style={{ width: '100%' }} />
          </Form.Item>

          {editing && (
            <Form.Item name="status" label="状态">
              <Select
                options={[
                  { value: 'on_sale', label: '上架' },
                  { value: 'off_shelf', label: '下架' },
                ]}
              />
            </Form.Item>
          )}
        </Form>
      </Modal>
    </>
  )
}
