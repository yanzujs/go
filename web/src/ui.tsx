import { MoonOutlined, SunOutlined } from '@ant-design/icons'
import { useTheme } from './theme'

export function BrandMark({ size = 30 }: { size?: number }) {
  return (
    <span className="brand-mark" style={{ width: size, height: size }}>
      <svg
        viewBox="0 0 24 24"
        fill="none"
        stroke="currentColor"
        strokeWidth="2"
        strokeLinecap="round"
        strokeLinejoin="round"
        aria-hidden="true"
      >
        <path d="M12 3 4 7.5v9L12 21l8-4.5v-9L12 3Z" />
        <path d="M12 12 4 7.5M12 12l8-4.5M12 12v9" />
      </svg>
    </span>
  )
}

// 亮/暗切换按钮：AppLayout 顶栏和登录页右上角共用同一个。
export function ThemeToggle() {
  const { mode, toggle } = useTheme()
  const dark = mode === 'dark'
  const label = dark ? '切换到亮色主题' : '切换到暗色主题'

  return (
    <button type="button" className="theme-toggle" onClick={toggle} title={label} aria-label={label}>
      {dark ? <SunOutlined /> : <MoonOutlined />}
      <span>{dark ? '亮色' : '暗色'}</span>
    </button>
  )
}
