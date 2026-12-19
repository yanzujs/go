import { Button, Layout, Menu, Space, Typography } from 'antd'
import {
  LogoutOutlined,
  ProfileOutlined,
  ShoppingOutlined,
  UserOutlined,
} from '@ant-design/icons'
import { Link, Outlet, useLocation, useNavigate } from 'react-router-dom'
import { useAuth } from './auth'

const { Sider, Header, Content } = Layout

const menuItems = [
  {
    key: '/users',
    icon: <UserOutlined />,
    label: <Link to="/users">用户</Link>,
    adminOnly: true,
  },
  {
    key: '/products',
    icon: <ShoppingOutlined />,
    label: <Link to="/products">商品</Link>,
    adminOnly: false,
  },
  {
    key: '/orders',
    icon: <ProfileOutlined />,
    label: <Link to="/orders">订单</Link>,
    adminOnly: false,
  },
]

const titles: Record<string, string> = {
  '/users': '用户管理',
  '/products': '商品管理',
  '/orders': '订单管理',
}

export default function AppLayout() {
  const { pathname } = useLocation()
  const selected = `/${pathname.split('/')[1] ?? ''}`
  const { user, signOut } = useAuth()
  const navigate = useNavigate()
  const isAdmin = user?.role === 'admin'
  const visibleMenuItems = menuItems.filter((item) => isAdmin || !item.adminOnly)

  const logout = () => {
    signOut()
    navigate('/login', { replace: true })
  }

  return (
    <Layout style={{ minHeight: '100vh' }}>
      <Sider theme="light" width={200}>
        <div
          style={{
            height: 56,
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'center',
            fontWeight: 600,
          }}
        >
          gin-demo 后台
        </div>
        <Menu mode="inline" items={visibleMenuItems} selectedKeys={[selected]} />
      </Sider>

      <Layout>
        <Header
          style={{
            background: '#fff',
            paddingInline: 24,
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
          }}
        >
          <Typography.Text strong>{titles[selected] ?? ''}</Typography.Text>
          <Space>
            <Typography.Text type="secondary">
              {user?.name}
              {user?.username ? `（${user.username}）` : ''} ·{' '}
              {isAdmin ? '管理员' : '普通用户'}
            </Typography.Text>
            <Button size="small" icon={<LogoutOutlined />} onClick={logout}>
              退出登录
            </Button>
          </Space>
        </Header>
        <Content style={{ margin: 16 }}>
          <div style={{ background: '#fff', padding: 16, borderRadius: 8, minHeight: '100%' }}>
            <Outlet />
          </div>
        </Content>
      </Layout>
    </Layout>
  )
}
