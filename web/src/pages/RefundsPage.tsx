import { useCallback, useEffect, useState } from 'react'
import {
  App,
  Button,
  Form,
  Input,
  InputNumber,
  Modal,
  Popconfirm,
  Select,
  Space,
  Table,
  Tag,
} from 'antd'
import type { TableProps } from 'antd'
import dayjs from 'dayjs'
import { describeError, refundsApi } from '../api'
import { useAuth } from '../auth'
import type { Refund, RefundStatus } from '../types'

const yuan = (cents: number) => `¥${(cents / 100).toFixed(2)}`

const statusMeta: Record<RefundStatus, { color: string; text: string }> = {
  pending: { color: 'gold', text: '待审核' },
  approved: { color: 'green', text: '已通过' },
  rejected: { color: 'red', text: '已驳回' },
  cancelled: { color: 'default', text: '已撤销' },
}

const statusOptions = (Object.keys(statusMeta) as RefundStatus[]).map((s) => ({
  value: s,
  label: statusMeta[s].text,
}))

export default function RefundsPage() {
  const { message } = App.useApp()
  const { user } = useAuth()
  const isAdmin = user?.role === 'admin'

  const [rows, setRows] = useState<Refund[]>([])
  const [total, setTotal] = useState(0)
  const [loading, setLoading] = useState(false)
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(10)
  const [status, setStatus] = useState<RefundStatus | undefined>(undefined)
  const [orderIdInput, setOrderIdInput] = useState<number | null>(null)
  const [orderId, setOrderId] = useState<number | null>(null)

  const [rejectOpen, setRejectOpen] = useState(false)
  const [rejectTarget, setRejectTarget] = useState<Refund | null>(null)
  const [rejecting, setRejecting] = useState(false)
  const [rejectForm] = Form.useForm<{ note: string }>()
  const [workingId, setWorkingId] = useState<number | null>(null)

  const reload = useCallback(async () => {
    setLoading(true)
    try {
      const res = await refundsApi.list({
        status: status || undefined,
        // 普通用户的列表由后端强制限定为本人申请，只有管理员能按订单筛选
        order_id: isAdmin ? (orderId ?? undefined) : undefined,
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
  }, [isAdmin, orderId, page, pageSize, status, message])

  useEffect(() => {
    void reload()
  }, [reload])

  const approve = async (r: Refund) => {
    setWorkingId(r.id)
    try {
      await refundsApi.approve(r.id)
      message.success(`退款单 #${r.id} 已通过，订单已置为已退款，库存已回补`)
      await reload()
    } catch (e) {
      message.error(describeError(e))
      await reload()
    } finally {
      setWorkingId(null)
    }
  }

  const cancel = async (r: Refund) => {
    setWorkingId(r.id)
    try {
      await refundsApi.cancel(r.id)
      message.success('已撤销退款申请')
      await reload()
    } catch (e) {
      message.error(describeError(e))
      await reload()
    } finally {
      setWorkingId(null)
    }
  }

  const openReject = (r: Refund) => {
    setRejectTarget(r)
    rejectForm.resetFields()
    setRejectOpen(true)
  }

  const submitReject = async () => {
    if (!rejectTarget) return
    let values: { note: string }
    try {
      values = await rejectForm.validateFields()
    } catch {
      return
    }

    setRejecting(true)
    try {
      await refundsApi.reject(rejectTarget.id, values.note)
      message.success('已驳回退款申请')
      setRejectOpen(false)
      await reload()
    } catch (e) {
      message.error(describeError(e))
    } finally {
      setRejecting(false)
    }
  }

  const columns: TableProps<Refund>['columns'] = [
    { title: '退款单号', dataIndex: 'id', width: 90 },
    { title: '订单号', dataIndex: 'order_id', width: 90 },
    { title: '用户 ID', dataIndex: 'user_id', width: 90 },
    { title: '退款金额', dataIndex: 'amount_cents', width: 110, render: (v: number) => yuan(v) },
    { title: '申请原因', dataIndex: 'reason', ellipsis: true, width: 200 },
    {
      title: '状态',
      dataIndex: 'status',
      width: 100,
      render: (v: RefundStatus) => {
        const m = statusMeta[v] ?? { color: 'default', text: v }
        return <Tag color={m.color}>{m.text}</Tag>
      },
    },
    {
      title: '管理员备注',
      dataIndex: 'admin_note',
      ellipsis: true,
      width: 180,
      render: (v: string) => v || '—',
    },
    {
      title: '申请时间',
      dataIndex: 'created_at',
      width: 170,
      render: (v: string) => dayjs(v).format('YYYY-MM-DD HH:mm:ss'),
    },
    {
      title: '处理时间',
      dataIndex: 'handled_at',
      width: 170,
      render: (v: string | null) => (v ? dayjs(v).format('YYYY-MM-DD HH:mm:ss') : '—'),
    },
    {
      title: '操作',
      width: 150,
      render: (_, r) => {
        if (r.status !== 'pending') return <Tag variant='filled'>已处理</Tag>
        if (isAdmin) {
          return (
            <Space size={0}>
              <Popconfirm
                title={`通过退款申请 #${r.id}？`}
                description={`将整单退款 ${yuan(r.amount_cents)}，订单变为已退款并把商品库存加回。`}
                onConfirm={() => approve(r)}
              >
                <Button type="link" size="small" loading={workingId === r.id}>
                  通过
                </Button>
              </Popconfirm>
              <Button type="link" size="small" danger onClick={() => openReject(r)}>
                驳回
              </Button>
            </Space>
          )
        }
        return (
          <Popconfirm
            title={`撤销退款申请 #${r.id}？`}
            description="撤销后订单状态不变，可以重新申请"
            onConfirm={() => cancel(r)}
          >
            <Button type="link" size="small" danger loading={workingId === r.id}>
              撤销申请
            </Button>
          </Popconfirm>
        )
      },
    },
  ]

  return (
    <>
      <div className="page-toolbar">
        <div className="toolbar-group">
          <Select
            allowClear
            placeholder="退款状态"
            style={{ width: 150 }}
            value={status}
            options={statusOptions}
            onChange={(v) => {
              setStatus(v)
              setPage(1)
            }}
          />
          {isAdmin && (
            <>
              <InputNumber
                min={1}
                placeholder="订单 ID"
                style={{ width: 140 }}
                value={orderIdInput}
                onChange={(v) => setOrderIdInput(v ?? null)}
              />
              <Button
                onClick={() => {
                  setOrderId(orderIdInput)
                  setPage(1)
                }}
              >
                查询
              </Button>
            </>
          )}
        </div>
        <div className="toolbar-group" style={{ marginLeft: 'auto' }}>
          <Button onClick={() => void reload()}>刷新</Button>
        </div>
      </div>

      <Table<Refund>
        rowKey="id"
        size="middle"
        loading={loading}
        columns={columns}
        dataSource={rows}
        scroll={{ x: 1330 }}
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
        title={rejectTarget ? `驳回退款申请 #${rejectTarget.id}` : '驳回退款申请'}
        open={rejectOpen}
        onOk={submitReject}
        confirmLoading={rejecting}
        onCancel={() => setRejectOpen(false)}
        okText="确认驳回"
        destroyOnHidden
      >
        {rejectTarget && (
          <p style={{ marginBottom: 12 }}>
            订单 #{rejectTarget.order_id}，申请退款 {yuan(rejectTarget.amount_cents)}：
            {rejectTarget.reason}
          </p>
        )}
        <Form form={rejectForm} layout="vertical">
          <Form.Item
            name="note"
            label="驳回原因"
            rules={[
              { required: true, message: '请填写驳回原因' },
              { whitespace: true, message: '驳回原因不能为空白' },
              { max: 200, message: '最多 200 个字符' },
            ]}
          >
            <Input.TextArea
              rows={3}
              maxLength={200}
              showCount
              placeholder="例如：商品已发货，请先拒收并联系客服"
            />
          </Form.Item>
        </Form>
      </Modal>
    </>
  )
}
