import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { BrowserRouter, Navigate, Route, Routes } from 'react-router-dom'
import { App as AntdApp, ConfigProvider } from 'antd'
import zhCN from 'antd/locale/zh_CN'
import 'antd/dist/reset.css'
import './index.css'
import AppLayout from './App'
import { AuthProvider, RequireAdmin, RequireAuth } from './auth'
import { ThemeProvider, useTheme } from './theme'
import LoginPage from './pages/LoginPage'
import RegisterPage from './pages/RegisterPage'
import UsersPage from './pages/UsersPage'
import ProductsPage from './pages/ProductsPage'
import CategoriesPage from './pages/CategoriesPage'
import OrdersPage from './pages/OrdersPage'
import RefundsPage from './pages/RefundsPage'
import ReviewsPage from './pages/ReviewsPage'

// 主题色板要通过 ConfigProvider 传给 antd，所以拆一层组件在 ThemeProvider 内部读 mode。
function ThemedRoot() {
  const { config } = useTheme()

  return (
    <ConfigProvider locale={zhCN} theme={config}>
      <AntdApp>
        <BrowserRouter>
          <AuthProvider>
            <Routes>
              <Route path="/login" element={<LoginPage />} />
              <Route path="/register" element={<RegisterPage />} />
              <Route
                element={
                  <RequireAuth>
                    <AppLayout />
                  </RequireAuth>
                }
              >
                <Route index element={<Navigate to="/users" replace />} />
                <Route
                  path="/users"
                  element={
                    <RequireAdmin>
                      <UsersPage />
                    </RequireAdmin>
                  }
                />
                <Route
                  path="/categories"
                  element={
                    <RequireAdmin>
                      <CategoriesPage />
                    </RequireAdmin>
                  }
                />
                <Route path="/products" element={<ProductsPage />} />
                <Route path="/orders" element={<OrdersPage />} />
                <Route path="/refunds" element={<RefundsPage />} />
                <Route path="/reviews" element={<ReviewsPage />} />
                <Route path="*" element={<Navigate to="/users" replace />} />
              </Route>
            </Routes>
          </AuthProvider>
        </BrowserRouter>
      </AntdApp>
    </ConfigProvider>
  )
}

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <ThemeProvider>
      <ThemedRoot />
    </ThemeProvider>
  </StrictMode>,
)
