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
import { Download } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { SectionPageLayout } from '@/components/layout'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { api } from '@/lib/http-client'
import { toast } from 'sonner'

function defaultRange(): { start: string; end: string } {
  // SSC 账期：上月 6 日 ~ 本月 5 日（Asia/Shanghai，浏览器本地即按 UTC+8 运营）
  const now = new Date()
  const fmt = (d: Date) => d.toISOString().slice(0, 10)
  const start = new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth() - 1, 6))
  const end = new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth(), 5))
  return { start: fmt(start), end: fmt(end) }
}

export function FinanceExport() {
  const { t } = useTranslation()
  const init = defaultRange()
  const [start, setStart] = useState(init.start)
  const [end, setEnd] = useState(init.end)
  const [busy, setBusy] = useState(false)

  const download = async () => {
    if (!/^\d{4}-\d{2}-\d{2}$/.test(start) || !/^\d{4}-\d{2}-\d{2}$/.test(end) || start > end) {
      toast.error(t('请输入正确的日期范围（YYYY-MM-DD，起始 ≤ 结束）'))
      return
    }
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
    } catch (e: unknown) {
      const msg =
        (e as { response?: { data?: Blob } })?.response?.data instanceof Blob
          ? t('导出失败：无权访问或服务端错误')
          : t('导出失败：网络异常')
      toast.error(msg)
    } finally {
      setBusy(false)
    }
  }

  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>
        <span className='inline-flex min-w-0 items-center gap-2'>
          <span className='truncate'>{t('Finance Export')}</span>
          <Badge variant='outline' className='shrink-0'>
            AS-00000062
          </Badge>
        </span>
      </SectionPageLayout.Title>
      <SectionPageLayout.Content>
        <div className='mx-auto flex max-w-xl flex-col gap-4 py-4'>
          <p className='text-muted-foreground text-sm'>
            {t('按日期范围导出财务明细（Asia/Shanghai，起止均含）：充值明细、退款明细、消费与余额、按账户/币种汇总、待核对。账期口径支持上月 6 日至本月 5 日。')}
          </p>
          <div className='grid grid-cols-2 gap-4'>
            <div className='flex flex-col gap-2'>
              <Label htmlFor='fin-start'>{t('Start date')}</Label>
              <Input id='fin-start' type='date' value={start} onChange={(e) => setStart(e.target.value)} />
            </div>
            <div className='flex flex-col gap-2'>
              <Label htmlFor='fin-end'>{t('End date')}</Label>
              <Input id='fin-end' type='date' value={end} onChange={(e) => setEnd(e.target.value)} />
            </div>
          </div>
          <Button onClick={download} disabled={busy} className='w-full'>
            <Download className='mr-2 size-4' />
            {busy ? t('Exporting…') : t('Export Excel')}
          </Button>
          <p className='text-muted-foreground text-xs'>
            {t('订单号按文本写入；金额按原币种精确导出（微信侧以分为准）；账户使用内部 ID；退款列在当前网关版本为预留。')}
          </p>
        </div>
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
