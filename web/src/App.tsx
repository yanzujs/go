import {
  AppstoreOutlined,
  LogoutOutlined,
  ProfileOutlined,
  RollbackOutlined,
  ShoppingOutlined,
  StarOutlined,
  UserOutlined,
} from '@ant-design/icons'
import { NavLink, Outlet, useLocation, useNavigate } from 'react-router-dom'
import { useAuth } from './auth'
import { BrandMark, ThemeToggle } from './ui'

const menuItems = [
  {
    key: '/users',
    icon: <UserOutlined />,
    label: '用户管理',
    adminOnly: true,
  },
  {
    key: '/products',
    icon: <ShoppingOutlined />,
    label: '商品管理',
    adminOnly: false,
  },
  {
    key: '/categories',
    icon: <AppstoreOutlined />,
    label: '分类管理',
    adminOnly: true,
  },
  {
    key: '/orders',
    icon: <ProfileOutlined />,
    label: '订单管理',
    adminOnly: false,
  },
  {
    key: '/refunds',
    icon: <RollbackOutlined />,
    label: '售后退款',
    adminOnly: false,
  },
  {
    key: '/reviews',
    icon: <StarOutlined />,
    label: '商品评价',
    adminOnly: false,
  },
]

const pageMeta: Record<string, { title: string; desc: string }> = {
  '/users': { title: '用户管理', desc: '查看、创建与维护系统账号与角色权限。' },
  '/products': { title: '商品管理', desc: '维护商品信息、价格、库存与上下架状态。' },
  '/categories': { title: '分类管理', desc: '维护商品分类，商品可按分类归类与筛选。' },
  '/orders': { title: '订单管理', desc: '查看订单、处理支付与取消、发货与确认收货，申请退款并跟踪商品明细。' },
  '/refunds': { title: '售后退款', desc: '买家查看并撤销自己的退款申请；管理员审核通过或驳回，通过后自动回补库存。' },
  '/reviews': { title: '商品评价', desc: '买家在已完成订单中评价商品；管理员可回复、隐藏或恢复展示评价。' },
}

export default function AppLayout() {
  const { pathname } = useLocation()
  const selected = `/${pathname.split('/')[1] ?? ''}`
  const { user, signOut } = useAuth()
  const navigate = useNavigate()
  const isAdmin = user?.role === 'admin'
  const visibleMenuItems = menuItems.filter((item) => isAdmin || !item.adminOnly)
  const meta = pageMeta[selected] ?? { title: '', desc: '' }
  const initial = user?.name?.trim().charAt(0).toUpperCase() || 'U'

  const logout = () => {
    signOut()
    navigate('/login', { replace: true })
  }

  return (
    <div className="app-shell">
      <aside className="app-side">
        <div className="brand">
          <BrandMark />
          <div className="brand-text">
            gin-demo
            <small>ADMIN CONSOLE</small>
          </div>
        </div>

        <div className="nav-label">工作台</div>
        <nav className="nav">
          {visibleMenuItems.map((item) => (
            <NavLink
              key={item.key}
              to={item.key}
              className={({ isActive }) => `nav-item${isActive ? ' active' : ''}`}
            >
              {item.icon}
              <span>{item.label}</span>
            </NavLink>
          ))}
        </nav>

        <div className="side-foot">
          <span className="side-avatar">{initial}</span>
          <div className="side-user">
            {user?.name}
            <small>{isAdmin ? '超级管理员' : '普通用户'}</small>
          </div>
          <button type="button" className="side-logout" onClick={logout} title="退出登录" aria-label="退出登录">
            <LogoutOutlined />
          </button>
        </div>
      </aside>

      <div className="app-main">
        <header className="app-top">
          <div className="crumb">
            工作台 <span className="crumb-sep">/</span> <b>{meta.title}</b>
          </div>
          <div className="top-right">
            <ThemeToggle />
            <span className="top-user">
              <span className="top-dot">{initial}</span>
              {user?.name}
              {user?.username ? `（${user.username}）` : ''} · {isAdmin ? '管理员' : '普通用户'}
            </span>
            <button type="button" className="top-btn" onClick={logout}>
              <LogoutOutlined />
              退出
            </button>
          </div>
        </header>

        <main className="app-content">
          <div className="page-head">
            <div>
              <h1>{meta.title}</h1>
              <p>{meta.desc}</p>
            </div>
          </div>
          <section className="page-panel">
            <Outlet />
          </section>
        </main>
      </div>
    </div>
  )
}
