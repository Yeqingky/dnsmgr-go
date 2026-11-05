import { useEffect, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { api, type Settings } from '@/lib/api'
import { PageHeader } from '@/components/page-header'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'

export function SettingsPage() {
  const queryClient = useQueryClient()
  const settings = useQuery({ queryKey: ['settings'], queryFn: api.settings })
  const [form, setForm] = useState<Settings | null>(null)
  const [pending, setPending] = useState(false)

  useEffect(() => {
    if (settings.data) setForm(settings.data)
  }, [settings.data])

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

  return (
    <>
      <PageHeader title="系统设置" />

      <Card>
        <CardContent className="pt-6">
          <form className="max-w-lg space-y-5" onSubmit={save}>
            <div className="space-y-2">
              <Label htmlFor="site-name">站点名称</Label>
              <Input
                id="site-name"
                value={form?.site_name ?? ''}
                onChange={(event) =>
                  setForm((current) =>
                    current ? { ...current, site_name: event.target.value } : current,
                  )
                }
                required
              />
            </div>

            <div className="space-y-2">
              <Label htmlFor="session-ttl">会话有效期（天）</Label>
              <Input
                id="session-ttl"
                type="number"
                min={1}
                max={365}
                value={form?.session_ttl_days ?? ''}
                onChange={(event) =>
                  setForm((current) =>
                    current ? { ...current, session_ttl_days: event.target.value } : current,
                  )
                }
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
                onCheckedChange={(checked) =>
                  setForm((current) =>
                    current ? { ...current, secure_cookie: String(checked) } : current,
                  )
                }
              />
            </div>

            <Button type="submit" disabled={pending || !form}>
              {pending ? '保存中...' : '保存'}
            </Button>
          </form>
        </CardContent>
      </Card>
    </>
  )
}
