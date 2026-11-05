import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Search } from 'lucide-react'
import { api } from '@/lib/api'
import { ACTION_LABELS } from '@/lib/actions'
import { formatDate } from '@/lib/format'
import { PageHeader } from '@/components/page-header'
import { Pagination } from '@/components/pagination'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'


export function LogsPage() {
  const [page, setPage] = useState(1)
  const [keyword, setKeyword] = useState('')
  const [search, setSearch] = useState('')

  const logs = useQuery({
    queryKey: ['logs', page, search],
    queryFn: () => api.logs({ page, page_size: 20, keyword: search }),
  })

  return (
    <>
      <PageHeader title="操作日志" />

      <form
        className="mb-4 flex gap-2"
        onSubmit={(event) => {
          event.preventDefault()
          setPage(1)
          setSearch(keyword.trim())
        }}
      >
        <Input
          className="max-w-xs"
          placeholder="搜索用户、操作、域名或详情"
          value={keyword}
          onChange={(event) => setKeyword(event.target.value)}
        />
        <Button type="submit" variant="outline" size="icon">
          <Search className="size-4" />
        </Button>
      </form>

      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>时间</TableHead>
            <TableHead>用户</TableHead>
            <TableHead>操作</TableHead>
            <TableHead>域名</TableHead>
            <TableHead>详情</TableHead>
            <TableHead>IP</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {logs.data?.items.length ? (
            logs.data.items.map((entry) => (
              <TableRow key={entry.id}>
                <TableCell className="whitespace-nowrap text-muted-foreground">
                  {formatDate(entry.created_at)}
                </TableCell>
                <TableCell>{entry.username}</TableCell>
                <TableCell>{ACTION_LABELS[entry.action] ?? entry.action}</TableCell>
                <TableCell>{entry.domain || '-'}</TableCell>
                <TableCell className="max-w-72 truncate">{entry.detail || '-'}</TableCell>
                <TableCell className="text-muted-foreground">{entry.ip}</TableCell>
              </TableRow>
            ))
          ) : (
            <TableRow>
              <TableCell colSpan={6} className="py-10 text-center text-muted-foreground">
                {logs.isLoading ? '加载中...' : '暂无日志'}
              </TableCell>
            </TableRow>
          )}
        </TableBody>
      </Table>

      <Pagination
        page={page}
        total={logs.data?.total ?? 0}
        pageSize={20}
        onPageChange={setPage}
      />
    </>
  )
}
