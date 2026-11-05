import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { MoreHorizontal, Plus, Search } from 'lucide-react'
import { toast } from 'sonner'
import { api, type Account, type ProviderMeta } from '@/lib/api'
import { formatDate } from '@/lib/format'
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

interface AccountDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  account: Account | null
  providers: ProviderMeta[]
  onSaved: () => void
}

function AccountDialog({ open, onOpenChange, account, providers, onSaved }: AccountDialogProps) {
  const [type, setType] = useState(account?.type ?? '')
  const [name, setName] = useState(account?.name ?? '')
  const [config, setConfig] = useState<Record<string, string>>(account?.config ?? {})
  const [remark, setRemark] = useState(account?.remark ?? '')
  const [pending, setPending] = useState(false)

  const meta = providers.find((item) => item.type === type)

  const submit = async (event: React.FormEvent) => {
    event.preventDefault()
    if (!meta) return
    setPending(true)
    try {
      if (account) {
        await api.updateAccount(account.id, { name, config, remark })
      } else {
        await api.createAccount({ type: meta.type, name, config, remark })
      }
      toast.success(account ? '账号已更新' : '账号已创建')
      onOpenChange(false)
      onSaved()
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '保存失败')
    } finally {
      setPending(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{account ? '编辑平台账号' : '添加平台账号'}</DialogTitle>
        </DialogHeader>
        <form className="space-y-4" onSubmit={submit}>
          <div className="space-y-2">
            <Label>平台</Label>
            <Select
              value={type}
              disabled={Boolean(account)}
              onValueChange={(value) => {
                setType(value)
                setConfig({})
              }}
            >
              <SelectTrigger className="w-full">
                <SelectValue placeholder="选择平台" />
              </SelectTrigger>
              <SelectContent>
                {providers.map((item) => (
                  <SelectItem key={item.type} value={item.type}>
                    {item.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <div className="space-y-2">
            <Label htmlFor="account-name">名称</Label>
            <Input
              id="account-name"
              value={name}
              onChange={(event) => setName(event.target.value)}
              required
            />
          </div>
          {meta?.fields.map((field) => (
            <div className="space-y-2" key={field.key}>
              <Label htmlFor={`field-${field.key}`}>{field.label}</Label>
              <Input
                id={`field-${field.key}`}
                type={field.type === 'password' ? 'password' : 'text'}
                placeholder={field.placeholder}
                value={config[field.key] ?? ''}
                onChange={(event) =>
                  setConfig((current) => ({ ...current, [field.key]: event.target.value }))
                }
                required={field.required && !account}
                autoComplete="off"
              />
              {field.help ? (
                <p className="text-xs text-muted-foreground">
                  {field.help}
                  {account && field.secret ? '；留空表示保持不变' : ''}
                </p>
              ) : null}
            </div>
          ))}
          <div className="space-y-2">
            <Label htmlFor="account-remark">备注</Label>
            <Input
              id="account-remark"
              value={remark}
              onChange={(event) => setRemark(event.target.value)}
            />
          </div>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
              取消
            </Button>
            <Button type="submit" disabled={pending || !meta}>
              {pending ? '保存中...' : '保存'}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

export function AccountsPage() {
  const queryClient = useQueryClient()
  const [page, setPage] = useState(1)
  const [keyword, setKeyword] = useState('')
  const [search, setSearch] = useState('')
  const [dialog, setDialog] = useState<{ open: boolean; account: Account | null }>({
    open: false,
    account: null,
  })
  const [deleting, setDeleting] = useState<Account | null>(null)

  const providers = useQuery({ queryKey: ['providers'], queryFn: api.providers, staleTime: Infinity })
  const accounts = useQuery({
    queryKey: ['accounts', page, search],
    queryFn: () => api.accounts({ page, page_size: 20, keyword: search }),
  })

  const remove = useMutation({
    mutationFn: (id: number) => api.deleteAccount(id),
    onSuccess: () => {
      toast.success('账号已删除')
      setDeleting(null)
      void queryClient.invalidateQueries({ queryKey: ['accounts'] })
      void queryClient.invalidateQueries({ queryKey: ['dashboard'] })
    },
    onError: (error) => toast.error(error instanceof Error ? error.message : '删除失败'),
  })

  const refresh = () => void queryClient.invalidateQueries({ queryKey: ['accounts'] })

  return (
    <>
      <PageHeader
        title="平台账号"
        action={
          <Button onClick={() => setDialog({ open: true, account: null })}>
            <Plus className="size-4" />
            添加账号
          </Button>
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
          placeholder="搜索名称或备注"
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
            <TableHead>名称</TableHead>
            <TableHead>平台</TableHead>
            <TableHead>备注</TableHead>
            <TableHead>创建时间</TableHead>
            <TableHead className="w-12" />
          </TableRow>
        </TableHeader>
        <TableBody>
          {accounts.data?.items.length ? (
            accounts.data.items.map((account) => (
              <TableRow key={account.id}>
                <TableCell className="font-medium">{account.name}</TableCell>
                <TableCell>
                  {providers.data?.find((item) => item.type === account.type)?.name ??
                    account.type}
                </TableCell>
                <TableCell className="text-muted-foreground">{account.remark || '-'}</TableCell>
                <TableCell className="whitespace-nowrap text-muted-foreground">
                  {formatDate(account.created_at)}
                </TableCell>
                <TableCell>
                  <DropdownMenu>
                    <DropdownMenuTrigger asChild>
                      <Button variant="ghost" size="icon">
                        <MoreHorizontal className="size-4" />
                      </Button>
                    </DropdownMenuTrigger>
                    <DropdownMenuContent align="end">
                      <DropdownMenuItem
                        onClick={() => setDialog({ open: true, account })}
                      >
                        编辑
                      </DropdownMenuItem>
                      <DropdownMenuItem onClick={() => setDeleting(account)}>
                        删除
                      </DropdownMenuItem>
                    </DropdownMenuContent>
                  </DropdownMenu>
                </TableCell>
              </TableRow>
            ))
          ) : (
            <TableRow>
              <TableCell colSpan={5} className="py-10 text-center text-muted-foreground">
                {accounts.isLoading ? '加载中...' : '暂无平台账号'}
              </TableCell>
            </TableRow>
          )}
        </TableBody>
      </Table>

      <Pagination
        page={page}
        total={accounts.data?.total ?? 0}
        pageSize={20}
        onPageChange={setPage}
      />

      {dialog.open ? (
        <AccountDialog
          key={dialog.account?.id ?? 'new'}
          open={dialog.open}
          onOpenChange={(open) => setDialog((current) => ({ ...current, open }))}
          account={dialog.account}
          providers={providers.data ?? []}
          onSaved={refresh}
        />
      ) : null}

      <ConfirmDialog
        open={Boolean(deleting)}
        onOpenChange={(open) => {
          if (!open) setDeleting(null)
        }}
        title="删除平台账号"
        description={`确定删除账号「${deleting?.name ?? ''}」？关联的域名也会一并删除。`}
        pending={remove.isPending}
        onConfirm={() => deleting && remove.mutate(deleting.id)}
      />
    </>
  )
}
