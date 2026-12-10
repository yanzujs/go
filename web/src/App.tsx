import { Layout, Menu, Typography } from 'antd'
import {
  ProfileOutlined,
  ShoppingOutlined,
  UserOutlined,
} from '@ant-design/icons'
import { Link, Outlet, useLocation } from 'react-router-dom'

const { Sider, Header, Content } = Layout

const menuItems = [
  { key: '/users', icon: <UserOutlined />, label: <Link to="/users">用户</Link> },
  { key: '/products', icon: <ShoppingOutlined />, label: <Link to="/products">商品</Link> },
  { key: '/orders', icon: <ProfileOutlined />, label: <Link to="/orders">订单</Link> },
]

const titles: Record<string, string> = {
  '/users': '用户管理',
  '/products': '商品管理',
  '/orders': '订单管理',
}

export default function AppLayout() {
  const { pathname } = useLocation()
  const selected = `/${pathname.split('/')[1] ?? ''}`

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
        <Menu mode="inline" items={menuItems} selectedKeys={[selected]} />
      </Sider>

      <Layout>
        <Header style={{ background: '#fff', paddingInline: 24 }}>
          <Typography.Text strong>{titles[selected] ?? ''}</Typography.Text>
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
