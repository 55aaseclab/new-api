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
import { useCallback, useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { DataTablePage, useDataTable } from '@/components/data-table'
import { SectionPageLayout } from '@/components/layout'
import { Button } from '@/components/ui/button'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { CompactDateTimeRangePicker } from '@/features/usage-logs/components/compact-date-time-range-picker'
import dayjs from '@/lib/dayjs'
import { api } from '@/lib/http-client'
import { toast } from 'sonner'

import {
  useFinanceAccountColumns,
  useFinanceRechargeColumns,
} from './finance-columns'
import type { AccountRow, RechargeRow } from './finance-columns'

interface FinanceDetailData {
  start: string
  end: string
  pay_ok: boolean
  refund_note: string
  recharges: RechargeRow[]
  accounts: AccountRow[]
}

function StatBadge(props: { label: string; value: string; accent: string }) {
  return (
    <span className='border-border/60 bg-muted/25 inline-flex h-7 items-center gap-2 rounded-md border px-2.5 text-xs shadow-xs'>
      <span className={`h-3.5 w-0.5 rounded-full ${props.accent}`} />
      <span className='text-muted-foreground'>{props.label}</span>
      <span className='text-foreground/85 font-mono font-semibold tabular-nums'>
        {props.value}
      </span>
    </span>
  )
}

const money = (v: number | null | undefined, dp = 2) =>
  v === null || v === undefined ? '' : v.toFixed(dp)

const day = (d?: Date) => (d ? dayjs(d).format('YYYY-MM-DD') : '')

function defaultRange(): { start: Date; end: Date } {
  // 账期口径：每月 1 日 ~ 月末
  const now = dayjs()
  return { start: now.startOf('month').toDate(), end: now.endOf('month').toDate() }
}

function RechargesTable(props: { detail: FinanceDetailData | null; busy: boolean }) {
  const { t } = useTranslation()
  const columns = useFinanceRechargeColumns()
  const data = useMemo(() => props.detail?.recharges ?? [], [props.detail])

  const { table } = useDataTable({
    data,
    columns,
    totalCount: data.length,
    withFilteredRowModel: false,
    withFacetedRowModel: false,
    withPaginationRowModel: true,
    withSortedRowModel: true,
  })

  return (
    <DataTablePage
      table={table}
      columns={columns}
      isLoading={props.busy}
      emptyTitle={t('本账期无充值记录')}
      skeletonKeyPrefix='finance-recharges'
      applyHeaderSize
    />
  )
}

function AccountsTable(props: { detail: FinanceDetailData | null; busy: boolean }) {
  const { t } = useTranslation()
  const columns = useFinanceAccountColumns()
  const data = useMemo(() => props.detail?.accounts ?? [], [props.detail])

  const { table } = useDataTable({
    data,
    columns,
    totalCount: data.length,
    withFilteredRowModel: false,
    withFacetedRowModel: false,
    withPaginationRowModel: true,
    withSortedRowModel: true,
  })

  return (
    <>
      <DataTablePage
        table={table}
        columns={columns}
        isLoading={props.busy}
        emptyTitle={t('本账期无账户变动')}
        skeletonKeyPrefix='finance-accounts'
        applyHeaderSize
      />
      <p className='text-muted-foreground text-xs'>
        {t('公式一（账期恒等式）：期初额度+充值入账+邀请所得+被邀请奖励+兑换码+签到+调整+未捕获残差−消费−退款=期末额度；期末额度=账户总资产（余额+佣金池），佣金划转属内部转移、不入账')}
      </p>
      <p className='text-muted-foreground text-xs'>
        {t('公式二（钱包勾稽）：可用余额(钱包)+邀请佣金未提现=当前总资产，账期截止到今天时=期末额度；邀请佣金提现到账=累计已落袋（信息列）')}
      </p>
      <p className='text-muted-foreground text-xs'>{props.detail?.refund_note}</p>
    </>
  )
}

export function FinanceDetail() {
  const { t } = useTranslation()
  const init = defaultRange()
  const [start, setStart] = useState<Date | undefined>(init.start)
  const [end, setEnd] = useState<Date | undefined>(init.end)
  const [tab, setTab] = useState('recharges')
  const [searchBusy, setSearchBusy] = useState(false)
  const [exportBusy, setExportBusy] = useState(false)
  const [detail, setDetail] = useState<FinanceDetailData | null>(null)

  const load = useCallback(
    async (s: string, e: string) => {
      if (!s || !e || s > e) {
        toast.error(t('请选择正确的日期范围（起始 ≤ 结束）'))
        return
      }
      setSearchBusy(true)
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
        setSearchBusy(false)
      }
    },
    [t]
  )

  useEffect(() => {
    load(day(init.start), day(init.end))
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  const exportExcel = async (currentTab: string) => {
    setExportBusy(true)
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
      setExportBusy(false)
    }
  }

  const totalAmount = (detail?.recharges ?? [])
    .filter((r) => !r.note)
    .reduce((s, r) => s + (r.amount ?? 0), 0)
  const totalClosing = (detail?.accounts ?? []).reduce((s, a) => s + a.closing, 0)
  const totalConsume = (detail?.accounts ?? []).reduce((s, a) => s + a.consume, 0)

  return (
    <SectionPageLayout fixedContent>
      <SectionPageLayout.Title>{t('Finance Detail')}</SectionPageLayout.Title>
      <SectionPageLayout.Actions>
        <div className='flex flex-wrap items-center gap-2'>
          {tab === 'recharges' ? (
            <StatBadge
              label={t('总到账额度($)')}
              value={totalAmount.toFixed(2)}
              accent='bg-emerald-500/70'
            />
          ) : (
            <>
              <StatBadge
                label={t('总消费额度($)')}
                value={totalConsume.toFixed(4)}
                accent='bg-rose-500/70'
              />
              <StatBadge
                label={t('总期末额度($)')}
                value={totalClosing.toFixed(4)}
                accent='bg-sky-500/70'
              />
            </>
          )}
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
          <Button
            type='button'
            size='sm'
            onClick={() => load(day(start), day(end))}
            disabled={searchBusy}
            aria-busy={searchBusy}
          >
            {searchBusy && <Loader2 className='animate-spin' />}
            {t('Search')}
          </Button>
          <Button
            size='sm'
            variant='outline'
            onClick={() => exportExcel(tab)}
            disabled={exportBusy}
            aria-busy={exportBusy}
          >
            {exportBusy && <Loader2 className='animate-spin' />}
            {t('导出')}
          </Button>
        </div>
      </SectionPageLayout.Actions>
      <SectionPageLayout.Content>
        <div className='flex h-full min-h-0 flex-col gap-4'>
          <Tabs value={tab} onValueChange={setTab}>
            <TabsList className='max-w-full flex-wrap justify-start group-data-horizontal/tabs:h-auto'>
              <TabsTrigger value='recharges'>{t('充值明细')}</TabsTrigger>
              <TabsTrigger value='accounts'>{t('按账户汇总')}</TabsTrigger>
            </TabsList>
          </Tabs>
          <div className='min-h-0 flex-1'>
            {tab === 'recharges' ? (
              <RechargesTable detail={detail} busy={searchBusy} />
            ) : (
              <AccountsTable detail={detail} busy={searchBusy} />
            )}
          </div>
        </div>
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
