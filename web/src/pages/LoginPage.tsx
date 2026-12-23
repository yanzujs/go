import { useEffect, useState } from 'react'
import { App, Button, Form, Input } from 'antd'
import { LockOutlined, UserOutlined } from '@ant-design/icons'
import { Link, useLocation, useNavigate } from 'react-router-dom'
import { authApi, describeError } from '../api'
import { useAuth } from '../auth'
import { takeAuthNotice } from '../session'
import { BrandMark, ThemeToggle } from '../ui'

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
    <div className="login-screen">
      <div className="login-top">
        <ThemeToggle />
      </div>

      <div className="login-card">
        <div className="login-brand">
          <BrandMark />
          <span>gin-demo 后台</span>
        </div>

        <h1>欢迎回来</h1>
        <p className="login-sub">登录后管理用户、商品与订单。</p>

        <Form<FormValues> layout="vertical" requiredMark={false} onFinish={submit}>
          <Form.Item
            name="username"
            label="用户名"
            rules={[{ required: true, message: '请输入用户名' }]}
          >
            <Input size="large" prefix={<UserOutlined />} autoComplete="username" placeholder="admin" />
          </Form.Item>

          <Form.Item
            name="password"
            label="密码"
            rules={[{ required: true, message: '请输入密码' }]}
          >
            <Input.Password
              size="large"
              prefix={<LockOutlined />}
              autoComplete="current-password"
              placeholder="密码"
            />
          </Form.Item>

          <Button type="primary" htmlType="submit" size="large" block loading={loading}>
            登录
          </Button>
        </Form>

        <div className="login-foot">
          还没有账号？<Link to="/register">注册一个</Link>
        </div>
      </div>
    </div>
  )
}
