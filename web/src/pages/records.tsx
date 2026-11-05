import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useParams } from 'react-router-dom'
import { ArrowLeft, Plus } from 'lucide-react'
import { toast } from 'sonner'
import { api, type DNSRecord, type Domain } from '@/lib/api'
import { PageHeader } from '@/components/page-header'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { Button } from '@/components/ui/button'
import { Badge } from '@/components/ui/badge'
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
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

const RECORD_TYPES = ['A', 'AAAA', 'CNAME', 'TXT', 'MX', 'NS', 'SRV', 'CAA']
const TTL_OPTIONS = [1, 60, 120, 300, 600, 1800, 3600, 7200, 18000, 43200, 86400]
const PROXY_TYPES: Record<string, true> = { A: true, AAAA: true, CNAME: true }
const PRIORITY_TYPES: Record<string, true> = { MX: true, SRV: true }

interface RecordDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  domain: Domain
  record: DNSRecord | null
  onSaved: () => void
}

function RecordDialog({ open, onOpenChange, domain, record, onSaved }: RecordDialogProps) {
  const defaultName = domain.access_sub ? `${domain.access_sub}.${domain.name}` : domain.name
  const [type, setType] = useState(record?.type ?? 'A')
  const [name, setName] = useState(record?.name ?? defaultName)
  const [value, setValue] = useState(record?.value ?? '')
  const [ttl, setTTL] = useState(String(record?.ttl ?? 1))
  const [proxied, setProxied] = useState(record?.proxied ?? false)
  const [priority, setPriority] = useState(
    record?.priority !== undefined ? String(record.priority) : '',
  )
  const [comment, setComment] = useState(record?.comment ?? '')
  const [pending, setPending] = useState(false)

  const submit = async (event: React.FormEvent) => {
    event.preventDefault()
    setPending(true)
    const body = {
      type,
      name: name.trim(),
      value: value.trim(),
      ttl: Number(ttl),
      proxied: PROXY_TYPES[type] ? proxied : false,
      priority: PRIORITY_TYPES[type] && priority !== '' ? Number(priority) : null,
      comment: comment.trim(),
    }
    try {
      if (record) {
        await api.updateRecord(domain.id, record.id, body)
      } else {
        await api.createRecord(domain.id, body)
      }
      toast.success(record ? '记录已更新' : '记录已创建')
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
          <DialogTitle>{record ? '编辑解析记录' : '新增解析记录'}</DialogTitle>
        </DialogHeader>
        <form className="space-y-4" onSubmit={submit}>
          <div className="grid grid-cols-2 gap-3">
            <div className="space-y-2">
              <Label>类型</Label>
              <Select value={type} onValueChange={setType}>
                <SelectTrigger className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {RECORD_TYPES.map((item) => (
                    <SelectItem key={item} value={item}>
                      {item}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
            <div className="space-y-2">
              <Label>TTL</Label>
              <Select value={ttl} onValueChange={setTTL}>
                <SelectTrigger className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {TTL_OPTIONS.map((item) => (
                    <SelectItem key={item} value={String(item)}>
                      {item === 1 ? '自动' : `${item} 秒`}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          </div>

          <div className="space-y-2">
            <Label htmlFor="record-name">记录名</Label>
            <Input
              id="record-name"
              value={name}
              onChange={(event) => setName(event.target.value)}
              required
            />
          </div>

          <div className="space-y-2">
            <Label htmlFor="record-value">记录值</Label>
            <Input
              id="record-value"
              value={value}
              onChange={(event) => setValue(event.target.value)}
              required
            />
          </div>

          {PRIORITY_TYPES[type] ? (
            <div className="space-y-2">
              <Label htmlFor="record-priority">优先级</Label>
              <Input
                id="record-priority"
                type="number"
                min={0}
                max={65535}
                value={priority}
                onChange={(event) => setPriority(event.target.value)}
              />
            </div>
          ) : null}

          {PROXY_TYPES[type] ? (
            <div className="flex items-center justify-between rounded-md border px-3 py-2">
              <Label htmlFor="record-proxied">Cloudflare 代理</Label>
              <Switch id="record-proxied" checked={proxied} onCheckedChange={setProxied} />
            </div>
          ) : null}

          <div className="space-y-2">
            <Label htmlFor="record-comment">备注</Label>
            <Input
              id="record-comment"
              value={comment}
              onChange={(event) => setComment(event.target.value)}
            />
          </div>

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

export function RecordsPage() {
  const { id } = useParams()
  const domainId = Number(id)
  const queryClient = useQueryClient()
  const [dialog, setDialog] = useState<{ open: boolean; record: DNSRecord | null }>({
    open: false,
    record: null,
  })
  const [deleting, setDeleting] = useState<DNSRecord | null>(null)

  const domain = useQuery({
    queryKey: ['domain', domainId],
    queryFn: () => api.getDomain(domainId),
    enabled: Number.isFinite(domainId),
  })
  const records = useQuery({
    queryKey: ['records', domainId],
    queryFn: () => api.records(domainId),
    enabled: Number.isFinite(domainId),
  })

  const remove = useMutation({
    mutationFn: (record: DNSRecord) => api.deleteRecord(domainId, record.id),
    onSuccess: () => {
      toast.success('记录已删除')
      setDeleting(null)
      void queryClient.invalidateQueries({ queryKey: ['records', domainId] })
    },
    onError: (error) => toast.error(error instanceof Error ? error.message : '删除失败'),
  })

  const refresh = () => void queryClient.invalidateQueries({ queryKey: ['records', domainId] })

  return (
    <>
      <div className="mb-2">
        <Button asChild variant="ghost" size="sm" className="-ml-2 text-muted-foreground">
          <Link to="/domains">
            <ArrowLeft className="size-4" />
            域名管理
          </Link>
        </Button>
      </div>

      <PageHeader
        title={domain.data?.name ?? '解析记录'}
        action={
          <Button onClick={() => setDialog({ open: true, record: null })} disabled={!domain.data}>
            <Plus className="size-4" />
            新增记录
          </Button>
        }
      />

      {domain.data ? (
        <p className="mb-4 text-sm text-muted-foreground">
          {domain.data.account_name} · {domain.data.account_type}
        </p>
      ) : null}

      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>类型</TableHead>
            <TableHead>名称</TableHead>
            <TableHead>值</TableHead>
            <TableHead>TTL</TableHead>
            <TableHead>代理</TableHead>
            <TableHead className="w-24" />
          </TableRow>
        </TableHeader>
        <TableBody>
          {records.data?.length ? (
            records.data.map((record) => (
              <TableRow key={record.id}>
                <TableCell>
                  <Badge variant="secondary">{record.type}</Badge>
                </TableCell>
                <TableCell className="font-medium">{record.name}</TableCell>
                <TableCell className="max-w-80 truncate font-mono text-xs">{record.value}</TableCell>
                <TableCell className="text-muted-foreground">
                  {record.ttl === 1 ? '自动' : record.ttl}
                </TableCell>
                <TableCell>
                  {record.proxied ? (
                    <Badge>已代理</Badge>
                  ) : (
                    <span className="text-muted-foreground">仅 DNS</span>
                  )}
                </TableCell>
                <TableCell>
                  <div className="flex justify-end gap-1">
                    <Button
                      variant="ghost"
                      size="sm"
                      onClick={() => setDialog({ open: true, record })}
                    >
                      编辑
                    </Button>
                    <Button
                      variant="ghost"
                      size="sm"
                      className="text-destructive"
                      onClick={() => setDeleting(record)}
                    >
                      删除
                    </Button>
                  </div>
                </TableCell>
              </TableRow>
            ))
          ) : (
            <TableRow>
              <TableCell colSpan={6} className="py-10 text-center text-muted-foreground">
                {records.isLoading
                  ? '加载中...'
                  : records.isError
                    ? records.error.message
                    : '暂无解析记录'}
              </TableCell>
            </TableRow>
          )}
        </TableBody>
      </Table>

      {records.isError ? (
        <div className="mt-4 flex justify-center">
          <Button variant="outline" onClick={() => void records.refetch()}>
            重新加载
          </Button>
        </div>
      ) : null}

      {dialog.open && domain.data ? (
        <RecordDialog
          key={dialog.record?.id ?? 'new'}
          open={dialog.open}
          onOpenChange={(open) => setDialog((current) => ({ ...current, open }))}
          domain={domain.data}
          record={dialog.record}
          onSaved={refresh}
        />
      ) : null}

      <ConfirmDialog
        open={Boolean(deleting)}
        onOpenChange={(open) => {
          if (!open) setDeleting(null)
        }}
        title="删除解析记录"
        description={`确定删除 ${deleting?.type ?? ''} 记录「${deleting?.name ?? ''}」？`}
        pending={remove.isPending}
        onConfirm={() => deleting && remove.mutate(deleting)}
      />
    </>
  )
}
