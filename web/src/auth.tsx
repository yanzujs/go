import { createContext, useCallback, useContext, useEffect, useState } from 'react'
import type { ReactNode } from 'react'
import { Navigate, useLocation } from 'react-router-dom'
import { authApi } from './api'
import { clearSession, getSession, saveSession } from './session'
import type { Session } from './session'
import type { User } from './types'

interface AuthValue {
  user: User | null
  signIn: (token: string, user: User) => void
  signOut: () => void
}

const AuthContext = createContext<AuthValue | null>(null)

// AuthProvider 让"当前用户"在整个应用里可读：
// 登录页写入、布局页展示、守卫页判断，都读同一份状态。
export function AuthProvider({ children }: { children: ReactNode }) {
  const [session, setSessionState] = useState<Session | null>(() => getSession())

  const signIn = useCallback((token: string, user: User) => {
    saveSession(token, user)
    setSessionState({ token, user })
  }, [])

  const signOut = useCallback(() => {
    clearSession()
    setSessionState(null)
  }, [])

  // 启动时拿 token 换一次最新身份：库里改了名字，刷新页面就能看到。
  // token 过期由 api.ts 的 401 拦截器统一跳登录页，这里不用管。
  useEffect(() => {
    const current = getSession()
    if (!current) return

    let alive = true
    authApi
      .me()
      .then((user) => {
        if (!alive) return
        saveSession(current.token, user)
        setSessionState({ token: current.token, user })
      })
      .catch(() => {
        // 401 已在 api.ts 里跳走；其他错误保留 localStorage 的旧资料，不打扰用户
      })
    return () => {
      alive = false
    }
  }, [])

  return (
    <AuthContext.Provider value={{ user: session?.user ?? null, signIn, signOut }}>
      {children}
    </AuthContext.Provider>
  )
}

export function useAuth(): AuthValue {
  const ctx = useContext(AuthContext)
  if (!ctx) throw new Error('useAuth 必须在 AuthProvider 里使用')
  return ctx
}

// RequireAuth 是路由守卫：没登录就跳登录页，并记下原来想去哪。
export function RequireAuth({ children }: { children: ReactNode }) {
  const { user } = useAuth()
  const location = useLocation()

  if (!user) {
    return <Navigate to="/login" state={{ from: location.pathname }} replace />
  }
  return <>{children}</>
}

// RequireAdmin 只让管理员进入；普通用户访问管理页时送回商品页。
// 前端隐藏只是体验，真正的权限由后端 RequireRole 拦截。
export function RequireAdmin({ children }: { children: ReactNode }) {
  const { user } = useAuth()

  if (!user) {
    return <Navigate to="/login" replace />
  }
  if (user.role !== 'admin') {
    return <Navigate to="/products" replace />
  }
  return <>{children}</>
}
