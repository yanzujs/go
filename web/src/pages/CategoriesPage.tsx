import { useCallback, useEffect, useState } from 'react'
import { App, Button, Form, Input, Modal, Popconfirm, Space, Table } from 'antd'
import type { TableProps } from 'antd'
import { PlusOutlined } from '@ant-design/icons'
import dayjs from 'dayjs'
import { ApiError, categoriesApi, describeError } from '../api'
import type { Category } from '../types'

interface FormValues {
  name: string
}

export default function CategoriesPage() {
  const { message } = App.useApp()

  const [rows, setRows] = useState<Category[]>([])
  const [total, setTotal] = useState(0)
  const [loading, setLoading] = useState(false)
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(10)
  const [keyword, setKeyword] = useState('')
  const [sort, setSort] = useState<{ by?: string; order?: 'asc' | 'desc' }>({})

  const [editing, setEditing] = useState<Category | null>(null)
  const [open, setOpen] = useState(false)
  const [saving, setSaving] = useState(false)
  const [form] = Form.useForm<FormValues>()

  const reload = useCallback(async () => {
    setLoading(true)
    try {
      const res = await categoriesApi.list({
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

  const onTableChange: TableProps<Category>['onChange'] = (pag, _filters, sorter) => {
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

  const openEdit = (c: Category) => {
    setEditing(c)
    form.setFieldsValue({ name: c.name })
    setOpen(true)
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
      if (editing) {
        await categoriesApi.update(editing.id, values.name, editing.version)
        message.success('已更新')
      } else {
        await categoriesApi.create(values.name)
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

  const remove = async (c: Category) => {
    try {
      await categoriesApi.remove(c.id)
      message.success('已删除')
      await reload()
    } catch (e) {
      message.error(describeError(e))
    }
  }

  const columns: TableProps<Category>['columns'] = [
    { title: 'ID', dataIndex: 'id', width: 80, sorter: true },
    { title: '分类名称', dataIndex: 'name', sorter: true },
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
      sorter: true,
      render: (v: string) => dayjs(v).format('YYYY-MM-DD HH:mm:ss'),
    },
    {
      title: '操作',
      width: 150,
      render: (_, c) => (
        <Space>
          <Button type="link" size="small" onClick={() => openEdit(c)}>
            编辑
          </Button>
          <Popconfirm
            title={`删除分类「${c.name}」？`}
            description="分类下还有商品时不能删除"
            onConfirm={() => remove(c)}
          >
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
            placeholder="按名称搜索"
            style={{ width: 240 }}
            onSearch={(v) => {
              setKeyword(v)
              setPage(1)
            }}
          />
        </div>
        <div className="toolbar-group">
          <Button type="primary" icon={<PlusOutlined />} onClick={openCreate}>
            新建分类
          </Button>
        </div>
      </div>

      <Table<Category>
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
        title={editing ? `编辑分类 #${editing.id}` : '新建分类'}
        open={open}
        onOk={submit}
        confirmLoading={saving}
        onCancel={() => setOpen(false)}
        destroyOnHidden
      >
        <Form form={form} layout="vertical">
          <Form.Item
            name="name"
            label="分类名称"
            rules={[
              { required: true, message: '请输入分类名称' },
              { whitespace: true, message: '分类名称不能为空白' },
              { max: 30, message: '最多 30 个字符' },
            ]}
          >
            <Input placeholder="例如：键盘鼠标" />
          </Form.Item>
        </Form>
      </Modal>
    </>
  )
}
