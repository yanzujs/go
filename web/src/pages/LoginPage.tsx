import { useEffect, useState } from 'react'
import { App, Button, Card, Form, Input, Typography } from 'antd'
import { LockOutlined, UserOutlined } from '@ant-design/icons'
import { useLocation, useNavigate } from 'react-router-dom'
import { authApi, describeError } from '../api'
import { useAuth } from '../auth'
import { takeAuthNotice } from '../session'

interface FormValues {
  username: string
  password: string
}

export default function LoginPage() {
  const { message } = App.useApp()
  const { signIn } = useAuth()
  const navigate = useNavigate()
  const location = useLocation()
  const [loading, setLoading] = useState(false)

  // 从受保护页面被 401 踢回来时，把原因（token 过期 / 账号在别处登录）提示一次
  useEffect(() => {
    const notice = takeAuthNotice()
    if (notice) message.warning(notice)
  }, [message])

  // 被守卫拦下来时会带上想去的地址，登录完直接送回去
  const from = (location.state as { from?: string } | null)?.from ?? '/users'

  const submit = async (values: FormValues) => {
    setLoading(true)
    try {
      const res = await authApi.login(values.username, values.password)
      signIn(res.token, res.user)
      navigate(from, { replace: true })
    } catch (e) {
      message.error(describeError(e))
    } finally {
      setLoading(false)
    }
  }

  return (
    <div
      style={{
        minHeight: '100vh',
        display: 'flex',
        alignItems: 'center',
        justifyContent: 'center',
        background: '#f5f5f5',
      }}
    >
      <Card style={{ width: 360 }}>
        <Typography.Title level={4} style={{ textAlign: 'center', marginTop: 0 }}>
          gin-demo 后台
        </Typography.Title>

        <Form<FormValues> layout="vertical" requiredMark={false} onFinish={submit}>
          <Form.Item
            name="username"
            label="用户名"
            rules={[{ required: true, message: '请输入用户名' }]}
          >
            <Input prefix={<UserOutlined />} autoComplete="username" placeholder="admin" />
          </Form.Item>

          <Form.Item
            name="password"
            label="密码"
            rules={[{ required: true, message: '请输入密码' }]}
          >
            <Input.Password
              prefix={<LockOutlined />}
              autoComplete="current-password"
              placeholder="密码"
            />
          </Form.Item>

          <Button type="primary" htmlType="submit" block loading={loading}>
            登录
          </Button>
        </Form>
      </Card>
    </div>
  )
}
