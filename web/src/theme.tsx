import { createContext, useCallback, useContext, useEffect, useMemo, useState } from 'react'
import type { ReactNode } from 'react'
import { theme as antdTheme } from 'antd'
import type { ThemeConfig } from 'antd'

// 两套主题共用一套布局，只切颜色/阴影/圆角：亮色 = 云白轻氧，暗色 = 暗夜极光。
export type ThemeMode = 'light' | 'dark'

const STORAGE_KEY = 'gindemo.theme'
const FONT_FAMILY =
  '"PingFang SC", "Microsoft YaHei", "Segoe UI", system-ui, -apple-system, sans-serif'

const lightConfig: ThemeConfig = {
  algorithm: antdTheme.defaultAlgorithm,
  token: {
    colorPrimary: '#5b5bf0',
    colorInfo: '#5b5bf0',
    colorSuccess: '#12a66b',
    colorError: '#e5484d',
    colorWarning: '#e8930c',
    colorText: '#1c2237',
    colorTextSecondary: '#7a84a0',
    colorTextTertiary: '#98a1b8',
    colorBorder: '#dfe4f0',
    colorBorderSecondary: '#e8ecf6',
    colorBgContainer: '#ffffff',
    colorBgElevated: '#ffffff',
    colorBgMask: 'rgba(20, 26, 48, 0.45)',
    borderRadius: 10,
    borderRadiusLG: 16,
    controlHeight: 36,
    fontFamily: FONT_FAMILY,
  },
  components: {
    Table: {
      headerBg: '#f8f9fe',
      headerColor: '#7a84a0',
      headerSplitColor: 'transparent',
      rowHoverBg: '#f8f9ff',
      borderColor: '#eef0f8',
      cellPaddingBlockMD: 12,
      cellPaddingInlineMD: 17,
    },
    Button: {
      fontWeight: 600,
      primaryShadow: '0 8px 18px -8px rgba(91, 91, 240, .65)',
      defaultShadow: 'none',
    },
    Input: {
      activeShadow: '0 0 0 3px rgba(91, 91, 240, .14)',
    },
    InputNumber: {
      activeShadow: '0 0 0 3px rgba(91, 91, 240, .14)',
    },
    Select: {
      optionSelectedBg: '#ebecfe',
    },
    Modal: {
      contentBg: '#ffffff',
      headerBg: '#ffffff',
      titleFontSize: 16,
    },
  },
}

const darkConfig: ThemeConfig = {
  algorithm: antdTheme.darkAlgorithm,
  token: {
    colorPrimary: '#38d9f5',
    colorInfo: '#38d9f5',
    colorSuccess: '#34e2a4',
    colorError: '#ff6b81',
    colorWarning: '#fcd34d',
    colorText: '#e8edff',
    colorTextSecondary: '#8792b4',
    colorTextTertiary: '#6f7a9c',
    colorBorder: 'rgba(255, 255, 255, 0.16)',
    colorBorderSecondary: 'rgba(255, 255, 255, 0.09)',
    colorBgContainer: '#111a33',
    colorBgElevated: '#172244',
    colorBgMask: 'rgba(4, 8, 18, 0.65)',
    colorTextLightSolid: '#04131a',
    borderRadius: 10,
    borderRadiusLG: 16,
    controlHeight: 36,
    fontFamily: FONT_FAMILY,
  },
  components: {
    Table: {
      headerBg: 'rgba(255, 255, 255, 0.025)',
      headerColor: '#8792b4',
      headerSplitColor: 'transparent',
      rowHoverBg: 'rgba(255, 255, 255, 0.035)',
      borderColor: 'rgba(255, 255, 255, 0.08)',
      cellPaddingBlockMD: 12,
      cellPaddingInlineMD: 17,
    },
    Button: {
      fontWeight: 600,
      primaryShadow: '0 0 22px -4px rgba(56, 217, 245, .55)',
      defaultShadow: 'none',
    },
    Input: {
      activeShadow: '0 0 0 3px rgba(56, 217, 245, .18)',
    },
    InputNumber: {
      activeShadow: '0 0 0 3px rgba(56, 217, 245, .18)',
    },
    Select: {
      optionSelectedBg: 'rgba(56, 217, 245, 0.16)',
    },
    Modal: {
      contentBg: '#141d3a',
      headerBg: '#141d3a',
      titleFontSize: 16,
    },
  },
}

interface ThemeContextValue {
  mode: ThemeMode
  config: ThemeConfig
  toggle: () => void
}

const ThemeContext = createContext<ThemeContextValue | null>(null)

function readInitialMode(): ThemeMode {
  const saved = localStorage.getItem(STORAGE_KEY)
  if (saved === 'light' || saved === 'dark') return saved
  return window.matchMedia?.('(prefers-color-scheme: dark)').matches ? 'dark' : 'light'
}

export function ThemeProvider({ children }: { children: ReactNode }) {
  const [mode, setMode] = useState<ThemeMode>(readInitialMode)

  useEffect(() => {
    document.documentElement.dataset.theme = mode
    document.documentElement.style.colorScheme = mode
    localStorage.setItem(STORAGE_KEY, mode)
  }, [mode])

  const toggle = useCallback(() => {
    setMode((m) => (m === 'dark' ? 'light' : 'dark'))
  }, [])

  const value = useMemo<ThemeContextValue>(
    () => ({
      mode,
      config: mode === 'dark' ? darkConfig : lightConfig,
      toggle,
    }),
    [mode, toggle],
  )

  return <ThemeContext.Provider value={value}>{children}</ThemeContext.Provider>
}

export function useTheme(): ThemeContextValue {
  const ctx = useContext(ThemeContext)
  if (!ctx) throw new Error('useTheme 必须在 ThemeProvider 里使用')
  return ctx
}
