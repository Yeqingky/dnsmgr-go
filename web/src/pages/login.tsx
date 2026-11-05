import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Globe } from 'lucide-react'
import { toast } from 'sonner'
import { api } from '@/lib/api'
import { useAuth } from '@/lib/auth'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'

export function LoginPage() {
  const { setUser } = useAuth()
  const queryClient = useQueryClient()
  const { data } = useQuery({ queryKey: ['config'], queryFn: api.config, staleTime: Infinity })
  const setup = useQuery({ queryKey: ['setup'], queryFn: api.setupStatus })
  const [token, setToken] = useState('')
  const [setupUsername, setSetupUsername] = useState('admin')
  const [setupPassword, setSetupPassword] = useState('')
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [pending, setPending] = useState(false)

  const required = setup.data?.required === true

  const submitSetup = async (event: React.FormEvent) => {
    event.preventDefault()
    setPending(true)
    try {
      const user = await api.setup(token, setupUsername, setupPassword)
      queryClient.setQueryData(['setup'], { required: false })
      setUser(user)
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '初始化失败')
    } finally {
      setPending(false)
    }
  }

  const submitLogin = async (event: React.FormEvent) => {
    event.preventDefault()
    setPending(true)
    try {
      setUser(await api.login(username, password))
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '登录失败')
    } finally {
      setPending(false)
    }
  }

  if (setup.isPending) return null

  return (
    <div className="flex min-h-screen items-center justify-center bg-muted/30 px-4">
      <Card className="w-full max-w-sm">
        <CardHeader className="items-center text-center">
          <div className="mx-auto mb-2 flex size-10 items-center justify-center rounded-lg bg-primary text-primary-foreground">
            <Globe className="size-5" />
          </div>
          <CardTitle className="text-lg">{data?.site_name ?? 'DNSMgr'}</CardTitle>
          {required && <CardDescription>初始化管理员账号</CardDescription>}
        </CardHeader>
        <CardContent>
          {required ? (
            <form className="space-y-4" onSubmit={submitSetup}>
              <div className="space-y-2">
                <Label htmlFor="token">初始化 Token</Label>
                <Input
                  id="token"
                  autoComplete="off"
                  placeholder="服务启动日志中的 Token"
                  value={token}
                  onChange={(event) => setToken(event.target.value)}
                  required
                />
              </div>
              <div className="space-y-2">
                <Label htmlFor="setup-username">用户名</Label>
                <Input
                  id="setup-username"
                  autoComplete="username"
                  value={setupUsername}
                  onChange={(event) => setSetupUsername(event.target.value)}
                  required
                />
              </div>
              <div className="space-y-2">
                <Label htmlFor="setup-password">密码</Label>
                <Input
                  id="setup-password"
                  type="password"
                  autoComplete="new-password"
                  value={setupPassword}
                  onChange={(event) => setSetupPassword(event.target.value)}
                  required
                />
              </div>
              <Button type="submit" className="w-full" disabled={pending}>
                {pending ? '初始化中...' : '初始化'}
              </Button>
            </form>
          ) : (
            <form className="space-y-4" onSubmit={submitLogin}>
              <div className="space-y-2">
                <Label htmlFor="username">用户名</Label>
                <Input
                  id="username"
                  autoComplete="username"
                  value={username}
                  onChange={(event) => setUsername(event.target.value)}
                  required
                />
              </div>
              <div className="space-y-2">
                <Label htmlFor="password">密码</Label>
                <Input
                  id="password"
                  type="password"
                  autoComplete="current-password"
                  value={password}
                  onChange={(event) => setPassword(event.target.value)}
                  required
                />
              </div>
              <Button type="submit" className="w-full" disabled={pending}>
                {pending ? '登录中...' : '登录'}
              </Button>
            </form>
          )}
        </CardContent>
      </Card>
    </div>
  )
}
