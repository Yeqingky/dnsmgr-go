import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { MoreHorizontal, Plus, Search } from 'lucide-react'
import { toast } from 'sonner'
import { api, type Domain, type RemoteDomain } from '@/lib/api'
import { useAuth } from '@/lib/auth'
import { formatDate, ROLE_ADMIN } from '@/lib/format'
import { PageHeader } from '@/components/page-header'
import { Pagination } from '@/components/pagination'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'

function AddDomainDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
  const queryClient = useQueryClient()
  const [accountId, setAccountId] = useState('')
  const [remote, setRemote] = useState<RemoteDomain[] | null>(null)
  const [remoteId, setRemoteId] = useState('')
  const [remark, setRemark] = useState('')
  const [loading, setLoading] = useState(false)
  const [pending, setPending] = useState(false)

  const accounts = useQuery({
    queryKey: ['accounts', 'all'],
    queryFn: () => api.accounts({ page: 1, page_size: 100 }),
  })

  const loadRemote = async () => {
    setLoading(true)
    setRemote(null)
    setRemoteId('')
    try {
      const items = await api.remoteDomains(Number(accountId))
      setRemote(items.filter((item) => !item.added))
      if (items.every((item) => item.added)) toast.info('该账号下的域名已全部添加')
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '获取域名失败')
    } finally {
      setLoading(false)
    }
  }

  const submit = async (event: React.FormEvent) => {
    event.preventDefault()
    const selected = remote?.find((item) => item.id === remoteId)
    if (!selected) {
      toast.error('请选择域名')
      return
    }
    setPending(true)
    try {
      await api.createDomain({
        account_id: Number(accountId),
        name: selected.name,
        remote_id: selected.id,
        remark,
      })
      toast.success('域名已添加')
      onOpenChange(false)
      void queryClient.invalidateQueries({ queryKey: ['domains'] })
      void queryClient.invalidateQueries({ queryKey: ['dashboard'] })
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '添加失败')
    } finally {
      setPending(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>添加域名</DialogTitle>
        </DialogHeader>
        <form className="space-y-4" onSubmit={submit}>
          <div className="space-y-2">
            <Label>平台账号</Label>
            <Select
              value={accountId}
              onValueChange={(value) => {
                setAccountId(value)
                setRemote(null)
                setRemoteId('')
              }}
            >
              <SelectTrigger className="w-full">
                <SelectValue placeholder="选择平台账号" />
              </SelectTrigger>
              <SelectContent>
                {accounts.data?.items.map((account) => (
                  <SelectItem key={account.id} value={String(account.id)}>
                    {account.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>

          <div className="space-y-2">
            <Label>域名</Label>
            <div className="flex gap-2">
              <Select
                value={remoteId}
                disabled={!remote || remote.length === 0}
                onValueChange={setRemoteId}
              >
                <SelectTrigger className="w-full">
                  <SelectValue
                    placeholder={
                      remote === null
                        ? '请先加载域名'
                        : remote.length === 0
                          ? '没有可添加的域名'
                          : '选择域名'
                    }
                  />
                </SelectTrigger>
                <SelectContent>
                  {remote?.map((item) => (
                    <SelectItem key={item.id} value={item.id}>
                      {item.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              <Button
                type="button"
                variant="outline"
                disabled={!accountId || loading}
                onClick={() => void loadRemote()}
              >
                {loading ? '加载中...' : '加载'}
              </Button>
            </div>
          </div>

          <div className="space-y-2">
            <Label htmlFor="domain-remark">备注</Label>
            <Input
              id="domain-remark"
              value={remark}
              onChange={(event) => setRemark(event.target.value)}
            />
          </div>

          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
              取消
            </Button>
            <Button type="submit" disabled={pending || !remoteId}>
              {pending ? '添加中...' : '添加'}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

export function DomainsPage() {
  const { user } = useAuth()
  const admin = user?.role === ROLE_ADMIN
  const queryClient = useQueryClient()
  const [page, setPage] = useState(1)
  const [keyword, setKeyword] = useState('')
  const [search, setSearch] = useState('')
  const [adding, setAdding] = useState(false)
  const [deleting, setDeleting] = useState<Domain | null>(null)

  const domains = useQuery({
    queryKey: ['domains', page, search],
    queryFn: () => api.domains({ page, page_size: 20, keyword: search }),
  })

  const remove = useMutation({
    mutationFn: (id: number) => api.deleteDomain(id),
    onSuccess: () => {
      toast.success('域名已删除')
      setDeleting(null)
      void queryClient.invalidateQueries({ queryKey: ['domains'] })
      void queryClient.invalidateQueries({ queryKey: ['dashboard'] })
    },
    onError: (error) => toast.error(error instanceof Error ? error.message : '删除失败'),
  })

  return (
    <>
      <PageHeader
        title="域名管理"
        action={
          admin ? (
            <Button onClick={() => setAdding(true)}>
              <Plus className="size-4" />
              添加域名
            </Button>
          ) : undefined
        }
      />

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
          placeholder="搜索域名或备注"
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
            <TableHead>域名</TableHead>
            <TableHead>平台账号</TableHead>
            <TableHead>备注</TableHead>
            <TableHead>添加时间</TableHead>
            <TableHead className="w-12" />
          </TableRow>
        </TableHeader>
        <TableBody>
          {domains.data?.items.length ? (
            domains.data.items.map((domain) => (
              <TableRow key={domain.id}>
                <TableCell className="font-medium">{domain.name}</TableCell>
                <TableCell>
                  {domain.account_name}
                  <span className="ml-2 text-xs text-muted-foreground">
                    {domain.account_type}
                  </span>
                </TableCell>
                <TableCell className="text-muted-foreground">{domain.remark || '-'}</TableCell>
                <TableCell className="whitespace-nowrap text-muted-foreground">
                  {formatDate(domain.created_at)}
                </TableCell>
                <TableCell>
                  <DropdownMenu>
                    <DropdownMenuTrigger asChild>
                      <Button variant="ghost" size="icon">
                        <MoreHorizontal className="size-4" />
                      </Button>
                    </DropdownMenuTrigger>
                    <DropdownMenuContent align="end">
                      <DropdownMenuItem asChild>
                        <Link to={`/domains/${domain.id}/records`}>解析记录</Link>
                      </DropdownMenuItem>
                      {admin ? (
                        <DropdownMenuItem onClick={() => setDeleting(domain)}>
                          删除
                        </DropdownMenuItem>
                      ) : null}
                    </DropdownMenuContent>
                  </DropdownMenu>
                </TableCell>
              </TableRow>
            ))
          ) : (
            <TableRow>
              <TableCell colSpan={5} className="py-10 text-center text-muted-foreground">
                {domains.isLoading ? '加载中...' : '暂无域名'}
              </TableCell>
            </TableRow>
          )}
        </TableBody>
      </Table>

      <Pagination
        page={page}
        total={domains.data?.total ?? 0}
        pageSize={20}
        onPageChange={setPage}
      />

      {adding ? <AddDomainDialog open={adding} onOpenChange={setAdding} /> : null}

      <ConfirmDialog
        open={Boolean(deleting)}
        onOpenChange={(open) => {
          if (!open) setDeleting(null)
        }}
        title="删除域名"
        description={`确定删除域名「${deleting?.name ?? ''}」？这不会删除平台上的解析记录。`}
        pending={remove.isPending}
        onConfirm={() => deleting && remove.mutate(deleting.id)}
      />
    </>
  )
}
