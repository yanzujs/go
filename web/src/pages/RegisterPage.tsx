import { useState } from 'react'
import { App, Button, Form, Input } from 'antd'
import { LockOutlined, UserOutlined } from '@ant-design/icons'
import { Link, useNavigate } from 'react-router-dom'
import { authApi, describeError } from '../api'
import { useAuth } from '../auth'
import { BrandMark, ThemeToggle } from '../ui'

interface FormValues {
  username: string
  password: string
  confirm: string
}

export default function RegisterPage() {
  const { message } = App.useApp()
  const { signIn } = useAuth()
  const navigate = useNavigate()
  const [loading, setLoading] = useState(false)

  const submit = async (values: FormValues) => {
    setLoading(true)
    try {
      await authApi.register(values.username, values.password)
      // 注册成功直接登录，省得再输一遍密码
      const res = await authApi.login(values.username, values.password)
      signIn(res.token, res.user)
      message.success('注册成功，已自动登录')
      navigate('/products', { replace: true })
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

        <h1>创建账号</h1>
        <p className="login-sub">注册后即可浏览商品、创建和管理自己的订单。</p>

        <Form<FormValues> layout="vertical" requiredMark={false} onFinish={submit}>
          <Form.Item
            name="username"
            label="用户名"
            rules={[
              { required: true, message: '请输入用户名' },
              { min: 3, max: 32, message: '用户名长度为 3–32 个字符' },
              { whitespace: true, message: '用户名不能为空白' },
            ]}
          >
            <Input
              size="large"
              prefix={<UserOutlined />}
              autoComplete="username"
              placeholder="3–32 个字符"
            />
          </Form.Item>

          <Form.Item
            name="password"
            label="密码"
            rules={[
              { required: true, message: '请输入密码' },
              { min: 8, message: '密码至少 8 位' },
              { max: 72, message: '密码最长 72 个字符' },
            ]}
          >
            <Input.Password
              size="large"
              prefix={<LockOutlined />}
              autoComplete="new-password"
              placeholder="至少 8 位"
            />
          </Form.Item>

          <Form.Item
            name="confirm"
            label="确认密码"
            dependencies={['password']}
            rules={[
              { required: true, message: '请再次输入密码' },
              ({ getFieldValue }) => ({
                validator(_, value) {
                  if (!value || getFieldValue('password') === value) return Promise.resolve()
                  return Promise.reject(new Error('两次输入的密码不一致'))
                },
              }),
            ]}
          >
            <Input.Password
              size="large"
              prefix={<LockOutlined />}
              autoComplete="new-password"
              placeholder="再次输入密码"
            />
          </Form.Item>

          <Button type="primary" htmlType="submit" size="large" block loading={loading}>
            注册并登录
          </Button>
        </Form>

        <div className="login-foot">
          已有账号？<Link to="/login">返回登录</Link>
        </div>
      </div>
    </div>
  )
}
