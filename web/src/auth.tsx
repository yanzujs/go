import { createContext, useCallback, useContext, useState } from 'react'
import type { ReactNode } from 'react'
import { Navigate, useLocation } from 'react-router-dom'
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
