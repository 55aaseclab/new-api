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
import type { ColumnDef } from '@tanstack/react-table'
import { PowerOff } from 'lucide-react'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

import {
  BadgeCell,
  DataTableRowActionMenu,
  TruncatedCell,
} from '@/components/data-table'
import { StatusBadge, type StatusVariant } from '@/components/status-badge'
import { Checkbox } from '@/components/ui/checkbox'
import { DropdownMenuItem } from '@/components/ui/dropdown-menu'
import { toIntlLocale } from '@/i18n/languages'
import {
  formatBytes,
  formatTimestampRelative,
  formatTimestampToDate,
} from '@/lib/format'

import { workspaceContainerMetrics } from './workspace-container-metrics'
import type { WorkspaceContainer } from './workspace-containers'

export type Workspace = {
  id: string
  user_id: string
  state: 'starting' | 'ready' | 'stopping' | 'stopped' | 'failed'
  node_name?: string | null
  pod_ip?: string | null
  started_at?: number | null
  last_active_at?: number | null
  containers?: WorkspaceContainer[] | null
  storage_limit?: string | null
  storage_used_bytes?: number | null
  storage_sampled_at?: number | null
}

export function canStopWorkspace(workspace: Workspace) {
  return workspace.state === 'starting' || workspace.state === 'ready'
}

function runningSince(workspace: Workspace) {
  if (workspace.state === 'stopped' || workspace.state === 'failed') {
    return undefined
  }
  return workspace.started_at ?? undefined
}

function formatRunningDuration(seconds: number, locale?: string) {
  const minutes = Math.floor(seconds / 60)
  const hours = Math.floor(minutes / 60)
  const days = Math.floor(hours / 24)
  const duration = (
    value: number,
    unit: 'day' | 'hour' | 'minute' | 'second'
  ) =>
    Intl.NumberFormat(locale, {
      style: 'unit',
      unit,
      unitDisplay: 'short',
    }).format(value)

  if (days > 0) {
    return [duration(days, 'day'), duration(hours % 24, 'hour')].join(' ')
  }
  if (hours > 0) {
    return [duration(hours, 'hour'), duration(minutes % 60, 'minute')].join(' ')
  }
  if (minutes > 0) {
    return [duration(minutes, 'minute'), duration(seconds % 60, 'second')].join(
      ' '
    )
  }
  return duration(seconds, 'second')
}

export function useWorkspaceColumns(
  observedAt: number,
  canManage: boolean,
  onStop: (ids: string[]) => void
) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const statuses = useMemo(
    () =>
      ({
        starting: { label: t('Starting'), variant: 'info' },
        ready: { label: t('Running'), variant: 'success' },
        stopping: { label: t('Stopping'), variant: 'warning' },
        stopped: { label: t('Stopped'), variant: 'neutral' },
        failed: { label: t('Failed'), variant: 'danger' },
      }) satisfies Record<
        Workspace['state'],
        { label: string; variant: StatusVariant }
      >,
    [t]
  )
  const allColumns = useMemo<ColumnDef<Workspace, unknown>[]>(
    () => [
      {
        id: 'select',
        header: ({ table }) => (
          <Checkbox
            checked={table.getIsAllPageRowsSelected()}
            indeterminate={table.getIsSomePageRowsSelected()}
            disabled={
              !table.getRowModel().rows.some((row) => row.getCanSelect())
            }
            onCheckedChange={(checked) =>
              table.toggleAllPageRowsSelected(checked)
            }
            aria-label={t('Select all')}
          />
        ),
        cell: ({ row }) => (
          <Checkbox
            checked={row.getIsSelected()}
            disabled={!row.getCanSelect()}
            onCheckedChange={(checked) => row.toggleSelected(checked)}
            aria-label={t('Select row')}
          />
        ),
        enableSorting: false,
        enableHiding: false,
        size: 40,
      },
      {
        accessorKey: 'id',
        header: t('Workspace ID'),
        cell: ({ row }) => (
          <TruncatedCell className='font-mono'>{row.original.id}</TruncatedCell>
        ),
        enableHiding: false,
        meta: { mobileTitle: true },
      },
      {
        id: 'user_id',
        accessorKey: 'user_id',
        header: t('User ID'),
      },
      {
        accessorKey: 'state',
        header: t('Status'),
        cell: ({ row }) => {
          const status = statuses[row.original.state]
          return (
            <BadgeCell>
              <StatusBadge
                label={status?.label ?? t('Unknown')}
                variant={status?.variant ?? 'neutral'}
                copyable={false}
              />
            </BadgeCell>
          )
        },
        filterFn: (row, _columnId, values: string[]) =>
          values.includes(row.original.state),
        enableGlobalFilter: false,
        meta: { mobileBadge: true },
      },
      ...(
        [
          { id: 'node_name', header: t('Node Name') },
          { id: 'pod_ip', header: t('Pod IP') },
        ] as const
      ).map<ColumnDef<Workspace, unknown>>(({ id, header }) => ({
        id,
        accessorFn: (workspace) =>
          workspace.state === 'stopped'
            ? undefined
            : workspace[id] || undefined,
        header,
        cell: ({ getValue }) => {
          const value = getValue<string | undefined>()
          return value ? (
            <TruncatedCell className='font-mono'>{value}</TruncatedCell>
          ) : (
            t('Unavailable')
          )
        },
        sortUndefined: 'last',
        filterFn: id === 'node_name' ? 'equals' : undefined,
        enableGlobalFilter: false,
      })),
      {
        id: 'started_at',
        accessorFn: runningSince,
        header: t('Running time'),
        cell: ({ row }) => {
          const startedAt = runningSince(row.original)
          if (startedAt === undefined) {
            return '—'
          }
          return formatRunningDuration(
            Math.max(0, Math.floor(observedAt / 1000) - startedAt),
            locale
          )
        },
        sortingFn: 'basic',
        sortUndefined: 'last',
        invertSorting: true,
        enableGlobalFilter: false,
      },
      {
        id: 'last_active_at',
        accessorFn: (workspace) => workspace.last_active_at ?? undefined,
        header: t('Last activity'),
        cell: ({ row }) =>
          row.original.last_active_at == null
            ? '—'
            : formatTimestampRelative(
                row.original.last_active_at,
                'seconds',
                locale
              ),
        sortingFn: 'basic',
        sortUndefined: 'last',
        invertSorting: true,
        enableGlobalFilter: false,
      },
      {
        id: 'containers',
        header: t('Containers'),
        enableSorting: false,
        enableGlobalFilter: false,
      },
      ...workspaceContainerMetrics(t, locale).map(({ id, header }) => ({
        id,
        header,
        enableSorting: false,
        enableGlobalFilter: false,
      })),
      {
        id: 'storage',
        header: t('Shared workspace storage usage / limit'),
        cell: ({ row }) => {
          const { storage_limit, storage_used_bytes, storage_sampled_at } =
            row.original
          const unavailable = t('Unavailable')
          const usage =
            storage_used_bytes == null
              ? unavailable
              : formatBytes(storage_used_bytes, locale)
          if (storage_limit == null && storage_used_bytes == null) {
            return unavailable
          }
          const summary = `${usage} / ${storage_limit ?? unavailable}`
          if (
            storage_used_bytes == null ||
            storage_sampled_at == null ||
            storage_sampled_at <= 0
          ) {
            return summary
          }
          return (
            <div>
              <div>{summary}</div>
              <div className='text-muted-foreground text-xs'>
                {t('Last measured {{time}}', {
                  time: formatTimestampToDate(storage_sampled_at),
                })}
              </div>
            </div>
          )
        },
        enableSorting: false,
        enableGlobalFilter: false,
      },
      {
        id: 'actions',
        header: t('Actions'),
        enableHiding: false,
        cell: ({ row }) => {
          const workspace = row.original
          if (!canStopWorkspace(workspace)) {
            return null
          }

          return (
            <DataTableRowActionMenu ariaLabel={t('Open menu')}>
              <DropdownMenuItem
                variant='destructive'
                onClick={() => onStop([workspace.id])}
              >
                <PowerOff aria-hidden='true' />
                {t('Stop workspace')}
              </DropdownMenuItem>
            </DataTableRowActionMenu>
          )
        },
      },
    ],
    [locale, observedAt, onStop, statuses, t]
  )
  const columns = useMemo(
    () =>
      canManage
        ? allColumns
        : allColumns.filter(
            ({ id }) => id !== 'select' && id !== 'user_id' && id !== 'actions'
          ),
    [allColumns, canManage]
  )

  return { columns, statuses }
}
