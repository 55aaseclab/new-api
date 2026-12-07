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
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import type { ColumnDef } from '@tanstack/react-table'

export interface RechargeRow {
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

// 恒等式：期初 + 充值 + 邀请 + 被邀 + 兑换码 + 签到 + 调整 + 残差 − 消费 − 退款 = 期末
// residual = 未捕获残差（应≈0，非零代表无记录的变动，如实展示）
// invite_withdraw / aff_pending 是信息列（累计已提现 / 当前未提现），不入恒等式
export interface AccountRow {
  user_id: number
  username?: string
  opening: number
  recharge: number
  invite: number
  invitee_grant: number
  redeem: number
  checkin: number
  adjust: number
  residual: number
  consume: number
  refund: number
  closing: number
  invite_withdraw: number
  aff_pending: number
  wallet: number
}

const money = (v: number | null | undefined, dp = 2) =>
  v === null || v === undefined ? '' : v.toFixed(dp)

export function useFinanceRechargeColumns(): ColumnDef<RechargeRow>[] {
  const { t } = useTranslation()

  return useMemo(
    (): ColumnDef<RechargeRow>[] => [
      {
        accessorFn: (row) => row.id ?? '-',
        id: 'id',
        header: t('充值记录ID'),
        cell: ({ row }) => row.original.id ?? '-',
        size: 90,
      },
      {
        accessorKey: 'trade_no',
        header: t('商户订单号'),
        cell: ({ row }) => (
          <span className='font-mono text-xs'>{row.original.trade_no}</span>
        ),
        size: 220,
      },
      {
        accessorKey: 'wx_trade_no',
        header: t('微信支付交易号'),
        cell: ({ row }) => (
          <span className='font-mono text-xs'>
            {row.original.wx_trade_no || '-'}
          </span>
        ),
        size: 220,
      },
      {
        accessorFn: (row) => row.user_id ?? '-',
        id: 'user_id',
        header: t('内部账户ID'),
        cell: ({ row }) => row.original.user_id ?? '-',
        size: 90,
      },
      {
        accessorKey: 'paid_at',
        header: t('支付成功时间'),
        size: 160,
      },
      {
        accessorKey: 'credit_at',
        header: t('额度入账时间'),
        size: 160,
      },
      {
        accessorKey: 'money',
        header: t('实付金额(CNY)'),
        cell: ({ row }) => money(row.original.money),
        size: 110,
      },
      {
        accessorFn: (row) => row.amount ?? 0,
        id: 'amount',
        header: t('到账额度($)'),
        cell: ({ row }) => money(row.original.amount),
        size: 100,
      },
      {
        accessorKey: 'note',
        header: t('备注'),
        cell: ({ row }) => (
          <span className='text-muted-foreground text-xs'>
            {row.original.note}
          </span>
        ),
      },
    ],
    [t]
  )
}

export function useFinanceAccountColumns(): ColumnDef<AccountRow>[] {
  const { t } = useTranslation()

  return useMemo(
    (): ColumnDef<AccountRow>[] => [
      {
        accessorKey: 'user_id',
        header: t('内部账户ID'),
        size: 90,
      },
      {
        accessorKey: 'opening',
        header: t('期初额度($)'),
        cell: ({ row }) => money(row.original.opening, 4),
        size: 110,
      },
      {
        accessorKey: 'recharge',
        header: t('充值入账($)'),
        cell: ({ row }) => money(row.original.recharge),
        size: 110,
      },
      {
        accessorKey: 'invite',
        header: t('邀请所得($)'),
        cell: ({ row }) => money(row.original.invite),
        size: 100,
      },
      {
        accessorKey: 'invitee_grant',
        header: t('被邀请奖励($)'),
        cell: ({ row }) => money(row.original.invitee_grant),
        size: 110,
      },
      {
        accessorKey: 'redeem',
        header: t('兑换码($)'),
        cell: ({ row }) => money(row.original.redeem),
        size: 90,
      },
      {
        accessorKey: 'checkin',
        header: t('签到($)'),
        cell: ({ row }) => money(row.original.checkin, 4),
        size: 90,
      },
      {
        accessorKey: 'adjust',
        header: t('调整($)'),
        cell: ({ row }) => money(row.original.adjust, 4),
        size: 90,
      },
      {
        accessorKey: 'residual',
        header: t('未捕获残差($)'),
        cell: ({ row }) => money(row.original.residual, 4),
        size: 110,
      },
      {
        accessorKey: 'consume',
        header: t('消费($)'),
        cell: ({ row }) => money(row.original.consume, 4),
        size: 100,
      },
      {
        accessorKey: 'refund',
        header: t('退款扣回($)'),
        cell: ({ row }) => money(row.original.refund),
        size: 100,
      },
      {
        accessorKey: 'closing',
        header: t('期末额度($)'),
        cell: ({ row }) => money(row.original.closing, 4),
        size: 110,
      },
      {
        accessorKey: 'invite_withdraw',
        header: t('邀请佣金提现到账($)'),
        cell: ({ row }) => money(row.original.invite_withdraw),
        size: 130,
      },
      {
        accessorKey: 'aff_pending',
        header: t('邀请佣金未提现($)'),
        cell: ({ row }) => money(row.original.aff_pending),
        size: 130,
      },
      {
        accessorKey: 'wallet',
        header: t('可用余额(钱包)($)'),
        cell: ({ row }) => money(row.original.wallet),
        size: 130,
      },
    ],
    [t]
  )
}
