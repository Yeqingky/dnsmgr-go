import { useEffect, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { MoreHorizontal, Plus, Search, Trash2 } from 'lucide-react'
import { toast } from 'sonner'
import { api, type User } from '@/lib/api'
import { useAuth } from '@/lib/auth'
import { formatDate, roleLabel } from '@/lib/format'
import { PageHeader } from '@/components/page-header'
import { Pagination } from '@/components/pagination'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { Badge } from '@/components/ui/badge'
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
import { Switch } from '@/components/ui/switch'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'

interface UserDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  user: User | null
  onSaved: () => void
}

function UserDialog({ open, onOpenChange, user, onSaved }: UserDialogProps) {
  const { user: currentUser } = useAuth()
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [role, setRole] = useState(String(user?.role ?? 1))
  const [status, setStatus] = useState((user?.status ?? 1) === 1)
  const [pending, setPending] = useState(false)
  const editingSelf = user?.id === currentUser?.id

  const submit = async (event: React.FormEvent) => {
    event.preventDefault()
    setPending(true)
    try {
      if (user) {
        await api.updateUser(user.id, { role: Number(role), status: status ? 1 : 0 })
        toast.success('用户已更新')
      } else {
        await api.createUser({ username: username.trim(), password, role: Number(role) })
        toast.success('用户已创建')
      }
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
          <DialogTitle>{user ? '编辑用户' : '新增用户'}</DialogTitle>
        </DialogHeader>
        <form className="space-y-4" onSubmit={submit}>
          {user ? (
            <div className="space-y-2">
              <Label>用户名</Label>
              <Input value={user.username} disabled />
            </div>
          ) : (
            <>
              <div className="space-y-2">
                <Label htmlFor="new-username">用户名</Label>
                <Input
                  id="new-username"
                  value={username}
                  onChange={(event) => setUsername(event.target.value)}
                  required
                />
              </div>
              <div className="space-y-2">
                <Label htmlFor="new-password">密码</Label>
                <Input
                  id="new-password"
                  type="password"
                  value={password}
                  onChange={(event) => setPassword(event.target.value)}
                  minLength={8}
                  required
                />
              </div>
            </>
          )}

          <div className="space-y-2">
            <Label>角色</Label>
            <Select value={role} onValueChange={setRole} disabled={editingSelf}>
              <SelectTrigger className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="0">管理员</SelectItem>
                <SelectItem value="1">普通用户</SelectItem>
              </SelectContent>
            </Select>
          </div>

          {user ? (
            <div className="flex items-center justify-between rounded-md border px-3 py-2">
              <Label htmlFor="user-status">启用</Label>
              <Switch
                id="user-status"
                checked={status}
                onCheckedChange={setStatus}
                disabled={editingSelf}
              />
            </div>
          ) : null}

          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
              取消
            </Button>
            <Button type="submit" disabled={pending}>
              {pending ? '保存中...' : '保存'}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

interface PermissionsDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  user: User
}

function PermissionsDialog({ open, onOpenChange, user }: PermissionsDialogProps) {
  const queryClient = useQueryClient()
  const [rows, setRows] = useState<{ domain: string; sub: string }[]>([])
  const [pending, setPending] = useState(false)

  const permissions = useQuery({
    queryKey: ['permissions', user.id],
    queryFn: () => api.permissions(user.id),
    enabled: open,
  })
  const options = useQuery({
    queryKey: ['domain-options'],
    queryFn: api.domainOptions,
    enabled: open,
  })

  useEffect(() => {
    if (!permissions.data) return
    setRows(permissions.data.permissions.map((item) => ({ domain: item.domain, sub: item.sub })))
  }, [permissions.data])

  const save = async () => {
    setPending(true)
    try {
      await api.setPermissions(user.id, rows)
      toast.success('权限已保存')
      onOpenChange(false)
      void queryClient.invalidateQueries({ queryKey: ['permissions', user.id] })
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '保存失败')
    } finally {
      setPending(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-lg">
        <DialogHeader>
          <DialogTitle>域名权限 · {user.username}</DialogTitle>
        </DialogHeader>

        <div className="space-y-2">
          {rows.map((row, index) => (
            <div className="flex gap-2" key={`${row.domain}-${index}`}>
              <Select
                value={row.domain}
                onValueChange={(value) =>
                  setRows((current) =>
                    current.map((item, itemIndex) =>
                      itemIndex === index ? { ...item, domain: value } : item,
                    ),
                  )
                }
              >
                <SelectTrigger className="w-full">
                  <SelectValue placeholder="选择域名" />
                </SelectTrigger>
                <SelectContent>
                  {options.data?.map((option) => (
                    <SelectItem key={option.id} value={option.name}>
                      {option.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              <Input
                className="w-36"
                placeholder="子域名，留空为全部"
                value={row.sub}
                onChange={(event) =>
                  setRows((current) =>
                    current.map((item, itemIndex) =>
                      itemIndex === index ? { ...item, sub: event.target.value } : item,
                    ),
                  )
                }
              />
              <Button
                type="button"
                variant="ghost"
                size="icon"
                className="shrink-0 text-muted-foreground"
                onClick={() => setRows((current) => current.filter((_, itemIndex) => itemIndex !== index))}
              >
                <Trash2 className="size-4" />
              </Button>
            </div>
          ))}
          {rows.length === 0 ? (
            <p className="py-4 text-center text-sm text-muted-foreground">暂无域名权限</p>
          ) : null}
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() =>
              setRows((current) => [
                ...current,
                { domain: options.data?.[0]?.name ?? '', sub: '' },
              ])
            }
            disabled={!options.data?.length}
          >
            <Plus className="size-4" />
            添加授权
          </Button>
        </div>

        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            取消
          </Button>
          <Button onClick={() => void save()} disabled={pending}>
            {pending ? '保存中...' : '保存'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

export function UsersPage() {
  const queryClient = useQueryClient()
  const [page, setPage] = useState(1)
  const [keyword, setKeyword] = useState('')
  const [search, setSearch] = useState('')
  const [dialog, setDialog] = useState<{ open: boolean; user: User | null }>({
    open: false,
    user: null,
  })
  const [permissionsFor, setPermissionsFor] = useState<User | null>(null)
  const [deleting, setDeleting] = useState<User | null>(null)
  const [keyTarget, setKeyTarget] = useState<User | null>(null)
  const [generatedKey, setGeneratedKey] = useState<{ user: User; key: string } | null>(null)

  const users = useQuery({
    queryKey: ['users', page, search],
    queryFn: () => api.users({ page, page_size: 20, keyword: search }),
  })

  const remove = useMutation({
    mutationFn: (id: number) => api.deleteUser(id),
    onSuccess: () => {
      toast.success('用户已删除')
      setDeleting(null)
      void queryClient.invalidateQueries({ queryKey: ['users'] })
      void queryClient.invalidateQueries({ queryKey: ['dashboard'] })
    },
    onError: (error) => toast.error(error instanceof Error ? error.message : '删除失败'),
  })

  const rotate = useMutation({
    mutationFn: (user: User) => api.rotateAPIKey(user.id),
    onSuccess: (data, user) => {
      setKeyTarget(null)
      setGeneratedKey({ user, key: data.api_key })
    },
    onError: (error) => toast.error(error instanceof Error ? error.message : '操作失败'),
  })

  const refresh = () => void queryClient.invalidateQueries({ queryKey: ['users'] })

  return (
    <>
      <PageHeader
        title="用户管理"
        action={
          <Button onClick={() => setDialog({ open: true, user: null })}>
            <Plus className="size-4" />
            新增用户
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
          placeholder="搜索用户名"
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
            <TableHead>用户名</TableHead>
            <TableHead>角色</TableHead>
            <TableHead>状态</TableHead>
            <TableHead>创建时间</TableHead>
            <TableHead>最后登录</TableHead>
            <TableHead className="w-12" />
          </TableRow>
        </TableHeader>
        <TableBody>
          {users.data?.items.length ? (
            users.data.items.map((user) => (
              <TableRow key={user.id}>
                <TableCell className="font-medium">{user.username}</TableCell>
                <TableCell>{roleLabel(user.role)}</TableCell>
                <TableCell>
                  <Badge variant={user.status === 1 ? 'secondary' : 'outline'}>
                    {user.status === 1 ? '启用' : '停用'}
                  </Badge>
                </TableCell>
                <TableCell className="whitespace-nowrap text-muted-foreground">
                  {formatDate(user.created_at)}
                </TableCell>
                <TableCell className="whitespace-nowrap text-muted-foreground">
                  {formatDate(user.last_login_at)}
                </TableCell>
                <TableCell>
                  <DropdownMenu>
                    <DropdownMenuTrigger asChild>
                      <Button variant="ghost" size="icon">
                        <MoreHorizontal className="size-4" />
                      </Button>
                    </DropdownMenuTrigger>
                    <DropdownMenuContent align="end">
                      <DropdownMenuItem onClick={() => setDialog({ open: true, user })}>
                        编辑
                      </DropdownMenuItem>
                      <DropdownMenuItem onClick={() => setPermissionsFor(user)}>
                        域名权限
                      </DropdownMenuItem>
                      <DropdownMenuItem onClick={() => setKeyTarget(user)}>
                        重置 API Key
                      </DropdownMenuItem>
                      <DropdownMenuItem onClick={() => setDeleting(user)}>删除</DropdownMenuItem>
                    </DropdownMenuContent>
                  </DropdownMenu>
                </TableCell>
              </TableRow>
            ))
          ) : (
            <TableRow>
              <TableCell colSpan={6} className="py-10 text-center text-muted-foreground">
                {users.isLoading ? '加载中...' : '暂无用户'}
              </TableCell>
            </TableRow>
          )}
        </TableBody>
      </Table>

      <Pagination
        page={page}
        total={users.data?.total ?? 0}
        pageSize={20}
        onPageChange={setPage}
      />

      {dialog.open ? (
        <UserDialog
          key={dialog.user?.id ?? 'new'}
          open={dialog.open}
          onOpenChange={(open) => setDialog((current) => ({ ...current, open }))}
          user={dialog.user}
          onSaved={refresh}
        />
      ) : null}

      {permissionsFor ? (
        <PermissionsDialog
          open
          onOpenChange={(open) => {
            if (!open) setPermissionsFor(null)
          }}
          user={permissionsFor}
        />
      ) : null}

      <ConfirmDialog
        open={Boolean(keyTarget)}
        onOpenChange={(open) => {
          if (!open) setKeyTarget(null)
        }}
        title="重置 API Key"
        description={`确定重置用户「${keyTarget?.username ?? ''}」的 API Key？旧 Key 会立即失效。`}
        confirmLabel="重置"
        pending={rotate.isPending}
        onConfirm={() => keyTarget && rotate.mutate(keyTarget)}
      />

      <ConfirmDialog
        open={Boolean(deleting)}
        onOpenChange={(open) => {
          if (!open) setDeleting(null)
        }}
        title="删除用户"
        description={`确定删除用户「${deleting?.username ?? ''}」？其域名权限和会话会一并删除。`}
        pending={remove.isPending}
        onConfirm={() => deleting && remove.mutate(deleting.id)}
      />

      <Dialog open={Boolean(generatedKey)} onOpenChange={(open) => !open && setGeneratedKey(null)}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>API Key · {generatedKey?.user.username}</DialogTitle>
          </DialogHeader>
          <div className="space-y-2">
            <Input readOnly value={generatedKey?.key ?? ''} className="font-mono text-xs" />
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => {
                if (!generatedKey) return
                void navigator.clipboard.writeText(generatedKey.key)
                toast.success('已复制')
              }}
            >
              复制
            </Button>
          </div>
          <DialogFooter>
            <Button onClick={() => setGeneratedKey(null)}>关闭</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  )
}
