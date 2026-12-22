import { useCallback, useEffect, useState } from 'react'
import { App, Button, Form, Input, Modal, Popconfirm, Space, Table } from 'antd'
import type { TableProps } from 'antd'
import { PlusOutlined } from '@ant-design/icons'
import dayjs from 'dayjs'
import { ApiError, describeError, usersApi } from '../api'
import type { User } from '../types'

interface FormValues {
  name: string
}

export default function UsersPage() {
  const { message } = App.useApp()

  const [rows, setRows] = useState<User[]>([])
  const [total, setTotal] = useState(0)
  const [loading, setLoading] = useState(false)
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(10)
  const [keyword, setKeyword] = useState('')
  const [sort, setSort] = useState<{ by?: string; order?: 'asc' | 'desc' }>({})

  const [editing, setEditing] = useState<User | null>(null)
  const [open, setOpen] = useState(false)
  const [saving, setSaving] = useState(false)
  const [form] = Form.useForm<FormValues>()

  const reload = useCallback(async () => {
    setLoading(true)
    try {
      const res = await usersApi.list({
        q: keyword || undefined,
        sort: sort.by,
        order: sort.order,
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
  }, [keyword, sort, page, pageSize, message])

  useEffect(() => {
    void reload()
  }, [reload])

  const onTableChange: TableProps<User>['onChange'] = (pag, _filters, sorter) => {
    const s = Array.isArray(sorter) ? sorter[0] : sorter
    setPage(pag.current ?? 1)
    setPageSize(pag.pageSize ?? 10)
    setSort(s?.order ? { by: String(s.field), order: s.order === 'ascend' ? 'asc' : 'desc' } : {})
  }

  const openCreate = () => {
    setEditing(null)
    form.resetFields()
    setOpen(true)
  }

  const openEdit = (u: User) => {
    setEditing(u)
    form.setFieldsValue({ name: u.name })
    setOpen(true)
  }

  // 409 = 乐观锁冲突：别人先改了，刷新列表拿到最新 version 再改
  const submit = async () => {
    let values: FormValues
    try {
      values = await form.validateFields()
    } catch {
      return
    }

    setSaving(true)
    try {
      if (editing) {
        await usersApi.update(editing.id, values.name, editing.version)
        message.success('已更新')
      } else {
        await usersApi.create(values.name)
        message.success('已创建')
      }
      setOpen(false)
      await reload()
    } catch (e) {
      if (e instanceof ApiError && e.status === 409) {
        message.warning(`数据已被他人修改（当前版本 ${e.currentVersion}），已刷新列表`)
        setOpen(false)
        await reload()
      } else {
        message.error(describeError(e))
      }
    } finally {
      setSaving(false)
    }
  }

  const remove = async (u: User) => {
    try {
      await usersApi.remove(u.id)
      message.success('已删除')
      await reload()
    } catch (e) {
      message.error(describeError(e))
    }
  }

  const columns: TableProps<User>['columns'] = [
    { title: 'ID', dataIndex: 'id', width: 80, sorter: true },
    { title: '姓名', dataIndex: 'name', sorter: true },
    { title: '版本', dataIndex: 'version', width: 80 },
    {
      title: '创建时间',
      dataIndex: 'created_at',
      width: 180,
      sorter: true,
      render: (v: string) => dayjs(v).format('YYYY-MM-DD HH:mm:ss'),
    },
    {
      title: '更新时间',
      dataIndex: 'updated_at',
      width: 180,
      render: (v: string) => dayjs(v).format('YYYY-MM-DD HH:mm:ss'),
    },
    {
      title: '操作',
      width: 150,
      render: (_, u) => (
        <Space>
          <Button type="link" size="small" onClick={() => openEdit(u)}>
            编辑
          </Button>
          <Popconfirm title={`删除用户「${u.name}」？`} onConfirm={() => remove(u)}>
            <Button type="link" size="small" danger>
              删除
            </Button>
          </Popconfirm>
        </Space>
      ),
    },
  ]

  return (
    <>
      <div className="page-toolbar">
        <div className="toolbar-group">
          <Input.Search
            allowClear
            placeholder="按姓名搜索"
            style={{ width: 240 }}
            onSearch={(v) => {
              setKeyword(v)
              setPage(1)
            }}
          />
        </div>
        <div className="toolbar-group">
          <Button type="primary" icon={<PlusOutlined />} onClick={openCreate}>
            新建用户
          </Button>
        </div>
      </div>

      <Table<User>
        rowKey="id"
        size="middle"
        loading={loading}
        columns={columns}
        dataSource={rows}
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
        title={editing ? `编辑用户 #${editing.id}` : '新建用户'}
        open={open}
        onOk={submit}
        confirmLoading={saving}
        onCancel={() => setOpen(false)}
        destroyOnHidden
      >
        <Form form={form} layout="vertical">
          <Form.Item
            name="name"
            label="姓名"
            rules={[
              { required: true, message: '请输入姓名' },
              { max: 50, message: '最多 50 个字符' },
            ]}
          >
            <Input placeholder="例如：张三" />
          </Form.Item>
        </Form>
      </Modal>
    </>
  )
}
