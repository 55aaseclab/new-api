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
import { useId } from 'react'
import { useTranslation } from 'react-i18next'

import {
  StaticDataTable,
  staticDataTableClassNames,
  type StaticDataTableColumn,
} from '@/components/data-table'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { StatusBadge, type StatusVariant } from '@/components/status-badge'
import { Button } from '@/components/ui/button'
import { toIntlLocale } from '@/i18n/languages'
import { formatBytes, formatNumber, formatTimestampToDate } from '@/lib/format'

import type { PaseoInstance, usePaseoInstances } from './use-paseo-instances'

function formatResource(
  usage: number | null,
  capacity: number | null,
  format: (value: number) => string
): string {
  if (usage == null && capacity == null) return '—'
  return [usage, capacity]
    .map((value) => (value == null ? '—' : format(value)))
    .join(' / ')
}

export function InstanceInventory(props: {
  query: ReturnType<typeof usePaseoInstances>
  onViewWorkspaces: (nodeName: string) => void
}) {
  const { t, i18n } = useTranslation()
  const noteId = useId()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)

  if (props.query.isPending) {
    return <LoadingState />
  }
  if (props.query.isError) {
    return (
      <ErrorState
        title={t('Unable to load instances.')}
        onRetry={() => void props.query.refetch()}
      />
    )
  }

  const statuses = {
    online: { label: t('Online'), variant: 'success' },
    offline: { label: t('Offline'), variant: 'danger' },
    unknown: { label: t('Unknown'), variant: 'neutral' },
  } satisfies Record<
    PaseoInstance['status'],
    { label: string; variant: StatusVariant }
  >
  const syncStatuses = {
    synced: { label: t('Synced'), variant: 'success' },
    partial: { label: t('Partially synced'), variant: 'warning' },
    stale: { label: t('Stale'), variant: 'warning' },
    unknown: { label: t('Unknown'), variant: 'neutral' },
  } satisfies Record<
    PaseoInstance['sync'],
    { label: string; variant: StatusVariant }
  >
  const roles = { master: t('Master'), worker: t('Worker') }
  const cpu = (value: number) => `${formatNumber(value, locale)}m`
  const bytes = (value: number) => formatBytes(value, locale)
  const time = (value: number | null) =>
    value != null && value > 0 ? formatTimestampToDate(value, 'seconds') : '—'

  const columns: StaticDataTableColumn<PaseoInstance>[] = [
    { id: 'name', header: t('Instance'), cell: (row) => row.name },
    {
      id: 'status',
      header: t('Status'),
      cell: (row) => (
        <StatusBadge
          {...(statuses[row.status] ?? statuses.unknown)}
          copyable={false}
        />
      ),
    },
    {
      id: 'role',
      header: t('Role'),
      cell: (row) => roles[row.role] ?? t('Unknown'),
    },
    {
      id: 'sync',
      header: t('Sync status'),
      cell: (row) => (
        <div className='flex flex-col items-start'>
          <StatusBadge
            {...(syncStatuses[row.sync] ?? syncStatuses.unknown)}
            copyable={false}
          />{' '}
          <span className='text-muted-foreground' data-table-text='secondary'>
            {t('Oldest displayed sample {{time}}', { time: time(row.sampled_at) })}
          </span>
        </div>
      ),
    },
    {
      id: 'cpu',
      header: t('CPU'),
      cell: (row) =>
        formatResource(
          row.cpu_usage_millicores,
          row.cpu_capacity_millicores,
          cpu
        ),
    },
    {
      id: 'memory',
      header: t('Memory'),
      cell: (row) =>
        formatResource(row.memory_used_bytes, row.memory_capacity_bytes, bytes),
    },
    {
      id: 'storage',
      header: t('Storage'),
      cell: (row) =>
        formatResource(
          row.storage_used_bytes,
          row.storage_capacity_bytes,
          bytes
        ),
    },
    { id: 'version', header: t('Version'), cell: (row) => row.version || '—' },
    { id: 'runtime', header: t('Runtime'), cell: (row) => row.runtime || '—' },
    {
      id: 'started',
      header: t('Started'),
      cell: (row) => time(row.started_at),
    },
    {
      id: 'reported',
      header: t('Last Seen'),
      cell: (row) => time(row.reported_at),
    },
    {
      id: 'actions',
      header: t('Actions'),
      className: staticDataTableClassNames.actionHeaderCell,
      cellClassName: staticDataTableClassNames.actionCell,
      cell: (row) => (
        <Button
          variant='ghost'
          size='sm'
          aria-label={t('View workspaces on {{name}}', { name: row.name })}
          onClick={() => props.onViewWorkspaces(row.name)}
        >
          {t('View workspaces')}
        </Button>
      ),
    },
  ]

  return (
    <div className='flex min-w-0 flex-col gap-2.5'>
      <p id={noteId} className='text-muted-foreground text-sm'>
        {t(
          'Resource figures show usage / capacity. Metrics and timestamps come from K3s and kubelet.'
        )}{' '}
        {t(
          'CPU is shown in millicores. Memory usage is the working set. Storage is the root filesystem. The start time comes from the kubelet sample. Last seen is the node heartbeat.'
        )}
      </p>
      <StaticDataTable
        columns={columns}
        data={props.query.data}
        getRowKey={(row) => row.name}
        className='overflow-x-auto'
        tableClassName='w-max min-w-full'
        headerRowClassName={staticDataTableClassNames.mutedHeaderRow}
        containerProps={{
          tabIndex: 0,
          role: 'region',
          'aria-label': t('Instances'),
        }}
        tableProps={{ withContainer: false, 'aria-describedby': noteId }}
        emptyContent={t('No Paseo instances found.')}
      />
    </div>
  )
}
