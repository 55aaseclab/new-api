/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { Download, Search } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { SectionPageLayout } from '@/components/layout'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { api } from '@/lib/http-client'
import { toast } from 'sonner'

interface RechargeRow {
  id: number | null
  trade_no: string
  wx_trade_no: string
  user_id: number | null
  paid_at: string
  credit_at: string
  money: number
  currency: string
  amount: number | null
  payment_method: string
  note: string
}

interface AccountRow {
  user_id: number
  username: string
  opening: number
  recharge: number
  refund: number
  consume: number
  gift_adjust: number
  closing: number
}

interface FinanceDetailData {
  start: string
  end: string
  pay_ok: boolean
  refund_note: string
  recharges: RechargeRow[]
  accounts: AccountRow[]
}

function defaultRange(): { start: string; end: string } {
  // 账期口径：每月 1 日 ~ 月末
  const now = new Date()
  const fmt = (d: Date) =>
    `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
  const start = new Date(now.getFullYear(), now.getMonth(), 1)
  const end = new Date(now.getFullYear(), now.getMonth() + 1, 0)
  return { start: fmt(start), end: fmt(end) }
}

const money = (v: number | null | undefined, dp = 2) =>
  v === null || v === undefined ? '' : v.toFixed(dp)

export function FinanceDetail() {
  const { t } = useTranslation()
  const init = defaultRange()
  const [start, setStart] = useState(init.start)
  const [end, setEnd] = useState(init.end)
  const [tab, setTab] = useState('recharges')
  const [busy, setBusy] = useState(false)
  const [detail, setDetail] = useState<FinanceDetailData | null>(null)

  const load = useCallback(
    async (s: string, e: string) => {
      if (!/^\d{4}-\d{2}-\d{2}$/.test(s) || !/^\d{4}-\d{2}-\d{2}$/.test(e) || s > e) {
        toast.error(t('请输入正确的日期范围（YYYY-MM-DD，起始 ≤ 结束）'))
        return
      }
      setBusy(true)
      try {
        const resp = await api.get('/api/user/finance/detail', {
          params: { start: s, end: e },
          timeout: 120000,
        })
        setDetail(resp.data?.data ?? null)
      } catch {
        toast.error(t('加载失败：无权访问或服务端错误'))
      } finally {
        setBusy(false)
      }
    },
    [t]
  )

  useEffect(() => {
    load(init.start, init.end)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  const exportExcel = async () => {
    setBusy(true)
    try {
      const resp = await api.get('/api/user/finance/export', {
        params: { start, end },
        responseType: 'blob',
        timeout: 120000,
      })
      const blob = new Blob([resp.data as BlobPart], {
        type: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
      })
      const url = URL.createObjectURL(blob)
      const a = document.createElement('a')
      a.href = url
      a.download = `finance_export_AS-00000062_${start.replaceAll('-', '')}-${end.replaceAll('-', '')}.xlsx`
      a.click()
      URL.revokeObjectURL(url)
    } catch {
      toast.error(t('导出失败：无权访问或服务端错误'))
    } finally {
      setBusy(false)
    }
  }

  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>
        <span className='inline-flex min-w-0 items-center gap-2'>
          <span className='truncate'>{t('Finance Detail')}</span>
          <Badge variant='outline' className='shrink-0'>
            AS-00000062
          </Badge>
        </span>
      </SectionPageLayout.Title>
      <SectionPageLayout.Actions>
        <div className='flex flex-wrap items-end gap-3'>
          <div className='flex flex-col gap-1'>
            <Label htmlFor='fin-start' className='text-xs'>
              {t('Start date')}
            </Label>
            <Input id='fin-start' type='date' value={start} onChange={(e) => setStart(e.target.value)} className='h-8 w-36' />
          </div>
          <div className='flex flex-col gap-1'>
            <Label htmlFor='fin-end' className='text-xs'>
              {t('End date')}
            </Label>
            <Input id='fin-end' type='date' value={end} onChange={(e) => setEnd(e.target.value)} className='h-8 w-36' />
          </div>
          <Button size='sm' onClick={() => load(start, end)} disabled={busy}>
            <Search className='mr-1 size-4' />
            {t('Query')}
          </Button>
          <Button size='sm' variant='outline' onClick={exportExcel} disabled={busy}>
            <Download className='mr-1 size-4' />
            {t('Export Excel')}
          </Button>
        </div>
      </SectionPageLayout.Actions>
      <SectionPageLayout.Content>
        <Tabs value={tab} onValueChange={setTab}>
          <TabsList>
            <TabsTrigger value='recharges'>{t('充值明细')}</TabsTrigger>
            <TabsTrigger value='accounts'>{t('按账户汇总')}</TabsTrigger>
          </TabsList>

          {tab === 'recharges' && (
            <div className='mt-4'>
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>{t('充值记录ID')}</TableHead>
                    <TableHead>{t('商户订单号')}</TableHead>
                    <TableHead>{t('微信支付交易号')}</TableHead>
                    <TableHead>{t('内部账户ID')}</TableHead>
                    <TableHead>{t('支付成功时间')}</TableHead>
                    <TableHead>{t('额度入账时间')}</TableHead>
                    <TableHead>{t('实付金额(CNY)')}</TableHead>
                    <TableHead>{t('到账额度($)')}</TableHead>
                    <TableHead>{t('备注')}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {(detail?.recharges ?? []).map((r, i) => (
                    <TableRow key={i}>
                      <TableCell>{r.id ?? ''}</TableCell>
                      <TableCell className='font-mono text-xs'>{r.trade_no}</TableCell>
                      <TableCell className='font-mono text-xs'>{r.wx_trade_no}</TableCell>
                      <TableCell>{r.user_id ?? ''}</TableCell>
                      <TableCell>{r.paid_at}</TableCell>
                      <TableCell>{r.credit_at}</TableCell>
                      <TableCell>{money(r.money)}</TableCell>
                      <TableCell>{money(r.amount)}</TableCell>
                      <TableCell className='text-muted-foreground text-xs'>{r.note}</TableCell>
                    </TableRow>
                  ))}
                  {(detail?.recharges?.length ?? 0) === 0 && (
                    <TableRow>
                      <TableCell colSpan={9} className='text-muted-foreground text-center'>
                        {t('本账期无充值记录')}
                      </TableCell>
                    </TableRow>
                  )}
                </TableBody>
              </Table>
            </div>
          )}

          {tab === 'accounts' && (
            <div className='mt-4'>
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>{t('内部账户ID')}</TableHead>
                    <TableHead>{t('用户名')}</TableHead>
                    <TableHead>{t('期初额度($)')}</TableHead>
                    <TableHead>{t('充值入账($)')}</TableHead>
                    <TableHead>{t('消费($)')}</TableHead>
                    <TableHead>{t('赠送-调整($)')}</TableHead>
                    <TableHead>{t('期末额度($)')}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {(detail?.accounts ?? []).map((a) => (
                    <TableRow key={a.user_id}>
                      <TableCell>{a.user_id}</TableCell>
                      <TableCell>{a.username}</TableCell>
                      <TableCell>{money(a.opening, 4)}</TableCell>
                      <TableCell>{money(a.recharge)}</TableCell>
                      <TableCell>{money(a.consume, 4)}</TableCell>
                      <TableCell>{money(a.gift_adjust, 4)}</TableCell>
                      <TableCell>{money(a.closing, 4)}</TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
              <p className='text-muted-foreground mt-3 text-xs'>{detail?.refund_note}</p>
            </div>
          )}
        </Tabs>
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
