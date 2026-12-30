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
  Table,
  Tag,
} from 'antd'
import type { TableProps } from 'antd'
import dayjs from 'dayjs'
import { describeError, reviewsApi } from '../api'
import { useAuth } from '../auth'
import type { Review, ReviewStatus } from '../types'

const statusMeta: Record<ReviewStatus, { color: string; text: string }> = {
  published: { color: 'green', text: '展示中' },
  hidden: { color: 'default', text: '已隐藏' },
}

const statusOptions = (Object.keys(statusMeta) as ReviewStatus[]).map((s) => ({
  value: s,
  label: statusMeta[s].text,
}))

const fmt = (v: string) => dayjs(v).format('YYYY-MM-DD HH:mm:ss')

export default function ReviewsPage() {
  const { message } = App.useApp()
  const { user } = useAuth()
  const isAdmin = user?.role === 'admin'

  const [rows, setRows] = useState<Review[]>([])
  const [total, setTotal] = useState(0)
  const [loading, setLoading] = useState(false)
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(10)
  const [status, setStatus] = useState<ReviewStatus | undefined>(undefined)
  const [productIdInput, setProductIdInput] = useState<number | null>(null)
  const [productId, setProductId] = useState<number | null>(null)
  const [userIdInput, setUserIdInput] = useState<number | null>(null)
  const [userId, setUserId] = useState<number | null>(null)

  const [replyOpen, setReplyOpen] = useState(false)
  const [replyTarget, setReplyTarget] = useState<Review | null>(null)
  const [replying, setReplying] = useState(false)
  const [replyForm] = Form.useForm<{ reply: string }>()
  const [workingId, setWorkingId] = useState<number | null>(null)

  const reload = useCallback(async () => {
    setLoading(true)
    try {
      const res = await reviewsApi.list({
        status: status || undefined,
        product_id: productId ?? undefined,
        // 普通用户的列表由后端强制限定为本人评价，只有管理员能按用户筛选
        user_id: isAdmin ? (userId ?? undefined) : undefined,
        sort: 'id',
        order: 'desc',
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
  }, [isAdmin, userId, productId, page, pageSize, status, message])

  useEffect(() => {
    void reload()
  }, [reload])

  const toggleStatus = async (r: Review) => {
    const next: ReviewStatus = r.status === 'published' ? 'hidden' : 'published'
    setWorkingId(r.id)
    try {
      await reviewsApi.setStatus(r.id, next)
      message.success(next === 'hidden' ? '已隐藏该评价' : '已恢复展示')
      await reload()
    } catch (e) {
      message.error(describeError(e))
    } finally {
      setWorkingId(null)
    }
  }

  const openReply = (r: Review) => {
    setReplyTarget(r)
    replyForm.resetFields()
    replyForm.setFieldsValue({ reply: r.admin_reply })
    setReplyOpen(true)
  }

  const submitReply = async () => {
    if (!replyTarget) return
    let values: { reply: string }
    try {
      values = await replyForm.validateFields()
    } catch {
      return
    }

    setReplying(true)
    try {
      await reviewsApi.reply(replyTarget.id, values.reply)
      message.success('回复已保存')
      setReplyOpen(false)
      await reload()
    } catch (e) {
      message.error(describeError(e))
    } finally {
      setReplying(false)
    }
  }

  const columns: TableProps<Review>['columns'] = [
    { title: '评价 ID', dataIndex: 'id', width: 80 },
    { title: '订单号', dataIndex: 'order_id', width: 80 },
    {
      title: '商品',
      dataIndex: 'product_name',
      width: 170,
      render: (v: string | undefined, r: Review) => v || `商品 #${r.product_id}`,
    },
    {
      title: '买家',
      dataIndex: 'user_name',
      width: 130,
      render: (v: string | undefined, r: Review) => v || `用户 #${r.user_id}`,
    },
    {
      title: '评分',
      dataIndex: 'rating',
      width: 150,
      render: (v: number) => <Rate disabled value={v} style={{ fontSize: 14 }} />,
    },
    { title: '评价内容', dataIndex: 'content', ellipsis: true, width: 240 },
    {
      title: '状态',
      dataIndex: 'status',
      width: 90,
      render: (v: ReviewStatus) => {
        const m = statusMeta[v] ?? { color: 'default', text: v }
        return <Tag color={m.color}>{m.text}</Tag>
      },
    },
    {
      title: '管理员回复',
      dataIndex: 'admin_reply',
      ellipsis: true,
      width: 190,
      render: (v: string) => v || '—',
    },
    {
      title: '提交时间',
      dataIndex: 'created_at',
      width: 170,
      render: (v: string) => fmt(v),
    },
    ...(isAdmin
      ? [
          {
            title: '操作',
            width: 140,
            render: (_: unknown, r: Review) => (
              <Space size={0}>
                <Button type="link" size="small" onClick={() => openReply(r)}>
                  {r.admin_reply ? '改回复' : '回复'}
                </Button>
                <Popconfirm
                  title={
                    r.status === 'published'
                      ? `隐藏评价 #${r.id}？`
                      : `恢复展示评价 #${r.id}？`
                  }
                  description={
                    r.status === 'published'
                      ? '隐藏后不会出现在商品评价和评分汇总里'
                      : '恢复后会重新出现在商品评价和评分汇总里'
                  }
                  onConfirm={() => toggleStatus(r)}
                >
                  <Button
                    type="link"
                    size="small"
                    danger={r.status === 'published'}
                    loading={workingId === r.id}
                  >
                    {r.status === 'published' ? '隐藏' : '显示'}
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
          <Select
            allowClear
            placeholder="评价状态"
            style={{ width: 130 }}
            value={status}
            options={statusOptions}
            onChange={(v) => {
              setStatus(v)
              setPage(1)
            }}
          />
          <InputNumber
            min={1}
            placeholder="商品 ID"
            style={{ width: 120 }}
            value={productIdInput}
            onChange={(v) => setProductIdInput(v ?? null)}
          />
          {isAdmin && (
            <InputNumber
              min={1}
              placeholder="用户 ID"
              style={{ width: 120 }}
              value={userIdInput}
              onChange={(v) => setUserIdInput(v ?? null)}
            />
          )}
          <Button
            onClick={() => {
              setProductId(productIdInput)
              setUserId(isAdmin ? userIdInput : null)
              setPage(1)
            }}
          >
            查询
          </Button>
        </div>
        <div className="toolbar-group" style={{ marginLeft: 'auto' }}>
          <Button onClick={() => void reload()}>刷新</Button>
        </div>
      </div>

      <Table<Review>
        rowKey="id"
        size="middle"
        loading={loading}
        columns={columns}
        dataSource={rows}
        scroll={{ x: 1250 }}
        onChange={(pag) => {
          setPage(pag.current ?? 1)
          setPageSize(pag.pageSize ?? 10)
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
        title={replyTarget ? `回复评价 #${replyTarget.id}` : '回复评价'}
        open={replyOpen}
        onOk={submitReply}
        confirmLoading={replying}
        onCancel={() => setReplyOpen(false)}
        okText="保存回复"
        destroyOnHidden
      >
        {replyTarget && (
          <p style={{ marginBottom: 12 }}>
            {replyTarget.user_name || `用户 #${replyTarget.user_id}`} 的评价：
            {replyTarget.content}
          </p>
        )}
        <Form form={replyForm} layout="vertical">
          <Form.Item
            name="reply"
            label="管理员回复"
            rules={[
              { required: true, message: '请填写回复内容' },
              { whitespace: true, message: '回复内容不能为空白' },
              { max: 200, message: '最多 200 个字符' },
            ]}
          >
            <Input.TextArea rows={3} maxLength={200} showCount placeholder="例如：感谢反馈，我们会尽快处理" />
          </Form.Item>
        </Form>
      </Modal>
    </>
  )
}
