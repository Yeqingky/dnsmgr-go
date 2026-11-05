import { useQuery } from '@tanstack/react-query'
import { useLocation, useNavigate } from 'react-router-dom'
import {
  Cloud,
  Globe,
  LayoutDashboard,
  LogOut,
  Menu,
  Monitor,
  Moon,
  Palette,
  ScrollText,
  Settings,
  Sun,
  Users,
  X,
} from 'lucide-react'
import { useEffect, useState, type ReactNode } from 'react'
import { api } from '@/lib/api'
import { useAuth } from '@/lib/auth'
import { roleLabel } from '@/lib/format'
import { useTheme } from '@/lib/theme'
import { cn } from '@/lib/utils'
import { Button } from '@/components/ui/button'

const NAV_ITEMS = [
  { to: '/', label: '仪表盘', icon: LayoutDashboard, adminOnly: false },
  { to: '/domains', label: '域名管理', icon: Globe, adminOnly: false },
  { to: '/accounts', label: '平台账号', icon: Cloud, adminOnly: true },
  { to: '/users', label: '用户管理', icon: Users, adminOnly: true },
  { to: '/logs', label: '操作日志', icon: ScrollText, adminOnly: false },
  { to: '/settings', label: '系统设置', icon: Settings, adminOnly: true },
]

function useSiteName() {
  const { data } = useQuery({ queryKey: ['config'], queryFn: api.config, staleTime: Infinity })
  return data?.site_name ?? 'DNSMgr'
}

function ThemeSwitch() {
  const { mode, setMode } = useTheme()
  const options = [
    { value: 'system', label: '跟随系统', icon: Monitor },
    { value: 'dark', label: '暗色', icon: Moon },
    { value: 'light', label: '亮色', icon: Sun },
  ] as const

  return (
    <div className="flex flex-1 items-center justify-between gap-2">
      <span className="flex items-center gap-2 text-sm text-muted-foreground">
        <Palette className="size-4" />
        <span>外观</span>
      </span>
      <div role="group" aria-label="外观" className="flex items-center gap-0.5 rounded-full bg-muted p-0.5">
        {options.map((option) => (
          <button
            key={option.value}
            type="button"
            aria-label={option.label}
            aria-pressed={mode === option.value}
            onClick={() => setMode(option.value)}
            className={cn(
              'flex size-7 items-center justify-center rounded-full transition-colors',
              mode === option.value
                ? 'bg-background text-foreground shadow-sm'
                : 'text-muted-foreground hover:text-foreground',
            )}
          >
            <option.icon className="size-4" />
          </button>
        ))}
      </div>
    </div>
  )
}

function SidebarContent({ onNavigate }: { onNavigate?: () => void }) {
  const { user, logout } = useAuth()
  const siteName = useSiteName()
  const navigate = useNavigate()
  const { pathname } = useLocation()

  if (!user) return null

  const items = NAV_ITEMS.filter((item) => !item.adminOnly || user.role === 0)

  return (
    <div className="flex h-full flex-col">
      <div className="flex h-14 items-center gap-2 px-5">
        <div className="flex size-7 items-center justify-center rounded-md bg-primary text-primary-foreground">
          <Globe className="size-4" />
        </div>
        <span className="truncate font-semibold">{siteName}</span>
      </div>

      <nav className="flex-1 space-y-1 px-3 py-3">
        {items.map((item) => {
          const active =
            item.to === '/' ? pathname === '/' : pathname === item.to || pathname.startsWith(`${item.to}/`)
          return (
            <Button
              key={item.to}
              asChild
              variant="ghost"
              className={cn(
                'w-full justify-start gap-3 font-normal',
                active && 'bg-sidebar-accent font-medium text-sidebar-accent-foreground',
              )}
            >
              <button
                type="button"
                onClick={() => {
                  onNavigate?.()
                  navigate(item.to)
                }}
              >
                <item.icon className="size-4" />
                {item.label}
              </button>
            </Button>
          )
        })}
      </nav>

      <div className="space-y-1 border-t p-3">
        <Button
          asChild
          variant="ghost"
          className="w-full justify-start gap-3 px-2 font-normal"
        >
          <button
            type="button"
            onClick={() => {
              onNavigate?.()
              navigate('/profile')
            }}
          >
            <span className="flex size-7 items-center justify-center rounded-full bg-primary text-xs font-medium text-primary-foreground">
              {user.username.slice(0, 1).toUpperCase()}
            </span>
            <span className="min-w-0 flex-1 text-left">
              <span className="block truncate text-sm font-medium">{user.username}</span>
              <span className="block text-xs text-muted-foreground">{roleLabel(user.role)}</span>
            </span>
          </button>
        </Button>
        <div className="flex items-center justify-between gap-1">
          <ThemeSwitch />
          <Button
            variant="ghost"
            size="icon"
            className="text-muted-foreground"
            title="退出登录"
            onClick={() => void logout()}
          >
            <LogOut className="size-4" />
          </Button>
        </div>
      </div>
    </div>
  )
}

export function AppShell({ children }: { children: ReactNode }) {
  const [drawer, setDrawer] = useState(false)
  const { pathname } = useLocation()
  const siteName = useSiteName()

  useEffect(() => setDrawer(false), [pathname])

  return (
    <div className="min-h-screen bg-background">
      <aside className="fixed inset-y-0 left-0 z-30 hidden w-60 border-r border-sidebar-border bg-sidebar md:block">
        <SidebarContent />
      </aside>

      {drawer ? (
        <div className="fixed inset-0 z-40 md:hidden">
          <div
            className="absolute inset-0 bg-black/50"
            onClick={() => setDrawer(false)}
            aria-hidden="true"
          />
          <div className="absolute inset-y-0 left-0 w-64 border-r border-sidebar-border bg-sidebar shadow-xl">
            <Button
              variant="ghost"
              size="icon"
              className="absolute top-3 right-2"
              onClick={() => setDrawer(false)}
            >
              <X className="size-4" />
            </Button>
            <SidebarContent onNavigate={() => setDrawer(false)} />
          </div>
        </div>
      ) : null}

      <div className="md:pl-60">
        <header className="sticky top-0 z-20 flex h-14 items-center gap-3 border-b bg-background/95 px-4 backdrop-blur md:hidden">
          <Button variant="ghost" size="icon" onClick={() => setDrawer(true)}>
            <Menu className="size-5" />
          </Button>
          <span className="truncate font-semibold">{siteName}</span>
        </header>
        <main className="mx-auto w-full max-w-6xl px-4 py-6 md:px-8 md:py-8">{children}</main>
      </div>
    </div>
  )
}
