import { useEffect, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Settings2, Users } from 'lucide-react'
import { toast } from 'sonner'
import { api, type Settings } from '@/lib/api'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'

export function SettingsPage() {
  const queryClient = useQueryClient()
  const settings = useQuery({ queryKey: ['settings'], queryFn: api.settings })
  const sources = useQuery({ queryKey: ['client-ip-sources'], queryFn: api.clientIPSources })
  const [form, setForm] = useState<Settings | null>(null)
  const [pending, setPending] = useState(false)

  useEffect(() => {
    if (settings.data) setForm(settings.data)
  }, [settings.data])

  const update = (patch: Partial<Settings>) => {
    setForm((current) => (current ? { ...current, ...patch } : current))
  }

  const save = async (event: React.FormEvent) => {
    event.preventDefault()
    if (!form) return
    setPending(true)
    try {
      await api.updateSettings(form)
      toast.success('设置已保存')
      void queryClient.invalidateQueries({ queryKey: ['settings'] })
      void queryClient.invalidateQueries({ queryKey: ['config'] })
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '保存失败')
    } finally {
      setPending(false)
    }
  }

  const selected = form?.client_ip_source ?? ''
  const detected = sources.data ?? []
  const options =
    selected && !detected.some((entry) => entry.source === selected)
      ? [{ source: selected, ip: '' }, ...detected]
      : detected

  return (
    <Tabs defaultValue="basic" className="gap-4">
      <TabsList>
        <TabsTrigger value="basic">
          <Settings2 />
          基础设置
        </TabsTrigger>
        <TabsTrigger value="session">
          <Users />
          用户会话
        </TabsTrigger>
      </TabsList>

      <TabsContent value="basic">
        <Card>
          <CardContent className="pt-6">
            <form className="max-w-xl space-y-5" onSubmit={save}>
              <div className="space-y-2">
                <Label htmlFor="site-name">站点名称</Label>
                <Input
                  id="site-name"
                  value={form?.site_name ?? ''}
                  onChange={(event) => update({ site_name: event.target.value })}
                  required
                />
              </div>

              <div className="space-y-2">
                <Label htmlFor="client-ip-source">客户端 IP 获取方式</Label>
                <Select
                  value={selected}
                  onValueChange={(value) => update({ client_ip_source: value })}
                  disabled={!form || sources.isLoading}
                >
                  <SelectTrigger id="client-ip-source" className="w-full">
                    <SelectValue placeholder="请选择" />
                  </SelectTrigger>
                  <SelectContent>
                    {options.map((entry) => (
                      <SelectItem key={entry.source} value={entry.source}>
                        {entry.ip
                          ? `${entry.source} - ${entry.ip}`
                          : `${entry.source} - 当前请求未检测到此 IP 来源`}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>

              <Button type="submit" disabled={pending || !form}>
                {pending ? '保存中...' : '保存'}
              </Button>
            </form>
          </CardContent>
        </Card>
      </TabsContent>

      <TabsContent value="session">
        <Card>
          <CardContent className="pt-6">
            <form className="max-w-xl space-y-5" onSubmit={save}>
              <div className="space-y-2">
                <Label htmlFor="session-ttl">会话有效期（天）</Label>
                <Input
                  id="session-ttl"
                  type="number"
                  min={1}
                  max={365}
                  value={form?.session_ttl_days ?? ''}
                  onChange={(event) => update({ session_ttl_days: event.target.value })}
                  required
                />
              </div>

              <div className="flex items-center justify-between rounded-md border px-3 py-2">
                <div>
                  <Label htmlFor="secure-cookie">Secure Cookie</Label>
                  <p className="text-xs text-muted-foreground">仅在 HTTPS 连接下发送会话 Cookie</p>
                </div>
                <Switch
                  id="secure-cookie"
                  checked={form?.secure_cookie === 'true'}
                  onCheckedChange={(checked) => update({ secure_cookie: String(checked) })}
                />
              </div>

              <Button type="submit" disabled={pending || !form}>
                {pending ? '保存中...' : '保存'}
              </Button>
            </form>
          </CardContent>
        </Card>
      </TabsContent>
    </Tabs>
  )
}
