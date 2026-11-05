import { useQuery } from '@tanstack/react-query'
import { Activity, Cloud, Globe, Users } from 'lucide-react'
import { api } from '@/lib/api'
import { useAuth } from '@/lib/auth'
import { ACTION_LABELS } from '@/lib/actions'
import { formatDate, ROLE_ADMIN } from '@/lib/format'
import { PageHeader } from '@/components/page-header'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'

export function DashboardPage() {
  const { user } = useAuth()
  const admin = user?.role === ROLE_ADMIN
  const { data, isLoading } = useQuery({ queryKey: ['dashboard'], queryFn: api.dashboard })
  const recent = useQuery({
    queryKey: ['logs', 'recent'],
    queryFn: () => api.logs({ page: 1, page_size: 8 }),
  })

  const cards = [
    { label: '域名', value: data?.domains, icon: Globe },
    ...(admin
      ? [
          { label: '平台账号', value: data?.accounts, icon: Cloud },
          { label: '用户', value: data?.users, icon: Users },
        ]
      : []),
    { label: '今日操作', value: data?.logs_today, icon: Activity },
  ]

  return (
    <>
      <PageHeader title="仪表盘" />

      <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
        {cards.map((card) => (
          <Card key={card.label}>
            <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-2">
              <CardTitle className="text-sm font-medium text-muted-foreground">
                {card.label}
              </CardTitle>
              <card.icon className="size-4 text-muted-foreground" />
            </CardHeader>
            <CardContent>
              {isLoading ? (
                <Skeleton className="h-8 w-16" />
              ) : (
                <div className="text-2xl font-semibold">{card.value ?? 0}</div>
              )}
            </CardContent>
          </Card>
        ))}
      </div>

      <Card className="mt-6">
        <CardHeader>
          <CardTitle className="text-base">最近操作</CardTitle>
        </CardHeader>
        <CardContent>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>时间</TableHead>
                <TableHead>用户</TableHead>
                <TableHead>操作</TableHead>
                <TableHead>域名</TableHead>
                <TableHead>详情</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {recent.data?.items.length ? (
                recent.data.items.map((entry) => (
                  <TableRow key={entry.id}>
                    <TableCell className="whitespace-nowrap text-muted-foreground">
                      {formatDate(entry.created_at)}
                    </TableCell>
                    <TableCell>{entry.username}</TableCell>
                    <TableCell>{ACTION_LABELS[entry.action] ?? entry.action}</TableCell>
                    <TableCell>{entry.domain || '-'}</TableCell>
                    <TableCell className="max-w-64 truncate">{entry.detail || '-'}</TableCell>
                  </TableRow>
                ))
              ) : (
                <TableRow>
                  <TableCell colSpan={5} className="py-8 text-center text-muted-foreground">
                    {recent.isLoading ? '加载中...' : '暂无操作记录'}
                  </TableCell>
                </TableRow>
              )}
            </TableBody>
          </Table>
        </CardContent>
      </Card>
    </>
  )
}
