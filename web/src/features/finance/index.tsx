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
import { Download, Loader2, Search } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { SectionPageLayout } from '@/components/layout'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { CompactDateTimeRangePicker } from '@/features/usage-logs/components/compact-date-time-range-picker'
import dayjs from '@/lib/dayjs'
import { cn } from '@/lib/utils'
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
  invite: number
  aff_pending: number
  invitee_grant: number
  redeem: number
  checkin: number
  adjust: number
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

function defaultRange(): { start: Date; end: Date } {
  // 账期口径：每月 1 日 ~ 月末
  const now = dayjs()
  return { start: now.startOf('month').toDate(), end: now.endOf('month').toDate() }
}

function StatBadge(props: { label: string; value: string; accent: string }) {
  return (
    <span className='border-border/60 bg-muted/25 inline-flex h-7 items-center gap-2 rounded-md border px-2.5 text-xs shadow-xs'>
      <span className={cn('h-3.5 w-0.5 rounded-full', props.accent)} />
      <span className='text-muted-foreground'>{props.label}</span>
      <span className='text-foreground/85 font-mono font-semibold tabular-nums'>{props.value}</span>
    </span>
  )
}

const money = (v: number | null | undefined, dp = 2) =>
  v === null || v === undefined ? '' : v.toFixed(dp)

const day = (d?: Date) => (d ? dayjs(d).format('YYYY-MM-DD') : '')

export function FinanceDetail() {
  const { t } = useTranslation()
  const init = defaultRange()
  const [start, setStart] = useState<Date | undefined>(init.start)
  const [end, setEnd] = useState<Date | undefined>(init.end)
  const [tab, setTab] = useState('recharges')
  const [busy, setBusy] = useState(false)
  const [detail, setDetail] = useState<FinanceDetailData | null>(null)

  const load = useCallback(
    async (s: string, e: string) => {
      if (!s || !e || s > e) {
        toast.error(t('请选择正确的日期范围（起始 ≤ 结束）'))
        return
      }
      setBusy(true)
      try {
        const resp = await api.get('/api/user/finance/detail', {
          params: { start: s, end: e },
          timeout: 120000,
        })
        if (resp.data?.success === false) {
          toast.error(resp.data?.message || t('加载失败：无权访问或服务端错误'))
          setDetail(null)
          return
        }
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
    load(day(init.start), day(init.end))
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  const exportExcel = async (currentTab: string) => {
    setBusy(true)
    try {
      const resp = await api.get('/api/user/finance/export', {
        params: { start: day(start), end: day(end), sheet: currentTab },
        responseType: 'blob',
        timeout: 120000,
      })
      const blob = new Blob([resp.data as BlobPart], {
        type: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
      })
      const url = URL.createObjectURL(blob)
      const a = document.createElement('a')
      a.href = url
      a.download = `finance_${currentTab}_AS-00000062_${day(start).replaceAll('-', '')}-${day(end).replaceAll('-', '')}.xlsx`
      a.click()
      URL.revokeObjectURL(url)
    } catch {
      toast.error(t('导出失败：无权访问或服务端错误'))
    } finally {
      setBusy(false)
    }
  }

  const totalAmount = (detail?.recharges ?? [])
    .filter((r) => !r.note)
    .reduce((s, r) => s + (r.amount ?? 0), 0)
  const totalClosing = (detail?.accounts ?? []).reduce((s, a) => s + a.closing, 0)

  return (
    <SectionPageLayout fixedContent>
      <SectionPageLayout.Title>{t('Finance Detail')}</SectionPageLayout.Title>
      <SectionPageLayout.Content>
        <div className='flex h-full min-h-0 flex-col gap-4'>
          <Card>
            <CardContent className='flex flex-col gap-3 px-4 py-3'>
              <CompactDateTimeRangePicker
                start={start}
                end={end}
                onChange={({ start: s2, end: e2 }) => {
                  setStart(s2)
                  setEnd(e2)
                  load(day(s2), day(e2))
                }}
                className='sm:w-72'
              />
              <div className='flex flex-wrap items-end justify-between gap-3'>
                <div className='flex flex-wrap items-center gap-2'>
                  {tab === 'recharges' ? (
                    <StatBadge label={t('总到账额度($)')} value={totalAmount.toFixed(2)} accent='bg-emerald-500/70' />
                  ) : (
                    <StatBadge label={t('总期末额度($)')} value={totalClosing.toFixed(4)} accent='bg-sky-500/70' />
                  )}
                </div>
                <div className='flex items-center gap-2'>
                  <Button
                    type='button'
                    size='sm'
                    onClick={() => load(day(start), day(end))}
                    disabled={busy}
                    aria-busy={busy}
                  >
                    {busy && <Loader2 className='animate-spin' />}
                    {t('Search')}
                  </Button>
                  <Button size='sm' variant='outline' onClick={() => exportExcel(tab)} disabled={busy}>
                    {t('导出')}
                  </Button>
                </div>
              </div>
            </CardContent>
          </Card>

          <Tabs value={tab} onValueChange={setTab}>
            <TabsList className='max-w-full flex-wrap justify-start group-data-horizontal/tabs:h-auto'>
              <TabsTrigger value='recharges'>{t('充值明细')}</TabsTrigger>
              <TabsTrigger value='accounts'>{t('按账户汇总')}</TabsTrigger>
            </TabsList>
          </Tabs>

          <div className='min-h-0 flex-1 overflow-auto'>
            {tab === 'recharges' ? (
              <Card>
                <CardContent className='p-0'>
                  <Table>
                    <TableHeader className='sticky top-0 z-10 bg-card'>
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
                          <TableCell>{r.id ?? '-'}</TableCell>
                          <TableCell className='font-mono text-xs'>{r.trade_no}</TableCell>
                          <TableCell className='font-mono text-xs'>{r.wx_trade_no}</TableCell>
                          <TableCell>{r.user_id ?? '-'}</TableCell>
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
                </CardContent>
              </Card>
            ) : (
              <div className='flex flex-col gap-3'>
                <Card>
                  <CardContent className='p-0'>
                    <Table>
                      <TableHeader className='sticky top-0 z-10 bg-card'>
                        <TableRow>
                          <TableHead>{t('内部账户ID')}</TableHead>
                          <TableHead>{t('期初额度($)')}</TableHead>
                          <TableHead>{t('充值入账($)')}</TableHead>
                          <TableHead>{t('退款扣回($)')}</TableHead>
                          <TableHead>{t('消费($)')}</TableHead>
                          <TableHead>{t('邀请所得($)')}</TableHead>
                          <TableHead>{t('邀请佣金未提现($)')}</TableHead>
                          <TableHead>{t('被邀请奖励($)')}</TableHead>
                          <TableHead>{t('兑换码($)')}</TableHead>
                          <TableHead>{t('签到($)')}</TableHead>
                          <TableHead>{t('调整($)')}</TableHead>
                          <TableHead>{t('期末额度($)')}</TableHead>
                        </TableRow>
                      </TableHeader>
                      <TableBody>
                        {(detail?.accounts ?? []).map((a) => (
                          <TableRow key={a.user_id}>
                            <TableCell>{a.user_id}</TableCell>
                            <TableCell>{money(a.opening, 4)}</TableCell>
                            <TableCell>{money(a.recharge)}</TableCell>
                            <TableCell>{money(a.refund)}</TableCell>
                            <TableCell>{money(a.consume, 4)}</TableCell>
                            <TableCell>{money(a.invite)}</TableCell>
                            <TableCell>{money(a.aff_pending)}</TableCell>
                            <TableCell>{money(a.invitee_grant)}</TableCell>
                            <TableCell>{money(a.redeem)}</TableCell>
                            <TableCell>{money(a.checkin, 4)}</TableCell>
                            <TableCell>{money(a.adjust, 4)}</TableCell>
                            <TableCell>{money(a.closing, 4)}</TableCell>
                          </TableRow>
                        ))}
                      </TableBody>
                    </Table>
                  </CardContent>
                </Card>
                <p className='text-muted-foreground text-xs'>{detail?.refund_note}</p>
              </div>
            )}
          </div>
        </div>
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
