import { lazy, Suspense } from 'react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { BrowserRouter, Navigate, Outlet, Route, Routes } from 'react-router-dom'
import { Toaster } from '@/components/ui/sonner'
import { AppShell } from '@/components/layout/app-shell'
import { useAuth, AuthProvider } from '@/lib/auth'
import { ThemeProvider } from '@/lib/theme'
import { ROLE_ADMIN } from '@/lib/format'
import { DashboardPage } from '@/pages/dashboard'
import { LoginPage } from '@/pages/login'
import { NotFoundPage } from '@/pages/not-found'

const AccountsPage = lazy(() =>
  import('@/pages/accounts').then((module) => ({ default: module.AccountsPage })),
)
const DomainsPage = lazy(() =>
  import('@/pages/domains').then((module) => ({ default: module.DomainsPage })),
)
const LogsPage = lazy(() =>
  import('@/pages/logs').then((module) => ({ default: module.LogsPage })),
)
const ProfilePage = lazy(() =>
  import('@/pages/profile').then((module) => ({ default: module.ProfilePage })),
)
const RecordsPage = lazy(() =>
  import('@/pages/records').then((module) => ({ default: module.RecordsPage })),
)
const SettingsPage = lazy(() =>
  import('@/pages/settings').then((module) => ({ default: module.SettingsPage })),
)
const UsersPage = lazy(() =>
  import('@/pages/users').then((module) => ({ default: module.UsersPage })),
)

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      retry: 1,
      refetchOnWindowFocus: false,
    },
  },
})

function ProtectedLayout() {
  const { user, loading } = useAuth()
  if (loading) {
    return (
      <div className="flex min-h-screen items-center justify-center text-muted-foreground">
        加载中...
      </div>
    )
  }
  if (!user) return <Navigate to="/login" replace />
  return (
    <AppShell>
      <Suspense
        fallback={<div className="py-10 text-center text-sm text-muted-foreground">加载中...</div>}
      >
        <Outlet />
      </Suspense>
    </AppShell>
  )
}

function AdminOnly() {
  const { user } = useAuth()
  if (user?.role !== ROLE_ADMIN) return <Navigate to="/" replace />
  return <Outlet />
}

function LoginRoute() {
  const { user, loading } = useAuth()
  if (loading) return null
  if (user) return <Navigate to="/" replace />
  return <LoginPage />
}

export function App() {
  return (
    <QueryClientProvider client={queryClient}>
      <ThemeProvider>
        <AuthProvider>
          <BrowserRouter>
          <Routes>
            <Route path="/login" element={<LoginRoute />} />
            <Route element={<ProtectedLayout />}>
              <Route index element={<DashboardPage />} />
              <Route path="domains" element={<DomainsPage />} />
              <Route path="domains/:id/records" element={<RecordsPage />} />
              <Route path="logs" element={<LogsPage />} />
              <Route path="profile" element={<ProfilePage />} />
              <Route element={<AdminOnly />}>
                <Route path="accounts" element={<AccountsPage />} />
                <Route path="users" element={<UsersPage />} />
                <Route path="settings" element={<SettingsPage />} />
              </Route>
            </Route>
            <Route path="*" element={<NotFoundPage />} />
          </Routes>
          </BrowserRouter>
          <Toaster position="top-center" richColors />
        </AuthProvider>
      </ThemeProvider>
    </QueryClientProvider>
  )
}
