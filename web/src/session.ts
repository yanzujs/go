// 登录态存在 localStorage：刷新页面还在，关掉浏览器也还在。
// 代价是 XSS 能读走 token；生产环境更稳的是 httpOnly Cookie。
// 这个后台是学习项目，先选最直白的一种。
import type { User } from './types'

const TOKEN_KEY = 'gindemo.token'
const USER_KEY = 'gindemo.user'

export interface Session {
  token: string
  user: User
}

export function getToken(): string | null {
  return localStorage.getItem(TOKEN_KEY)
}

export function getSession(): Session | null {
  const token = getToken()
  if (!token) return null
  try {
    const user = JSON.parse(localStorage.getItem(USER_KEY) ?? '') as User
    return user ? { token, user } : null
  } catch {
    // 存的内容坏了就当没登录
    return null
  }
}

export function saveSession(token: string, user: User): void {
  localStorage.setItem(TOKEN_KEY, token)
  localStorage.setItem(USER_KEY, JSON.stringify(user))
}

export function clearSession(): void {
  localStorage.removeItem(TOKEN_KEY)
  localStorage.removeItem(USER_KEY)
}
