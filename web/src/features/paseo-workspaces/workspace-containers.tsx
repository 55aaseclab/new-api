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
import type { TFunction } from 'i18next'
import { useTranslation } from 'react-i18next'

import { StatusBadge, type StatusVariant } from '@/components/status-badge'
import { toIntlLocale } from '@/i18n/languages'
import { formatBytes, formatNumber, formatTimestampToDate } from '@/lib/format'

export type WorkspaceContainer = {
  name: 'paseo' | 'provider-executor'
  state: 'running' | 'waiting' | 'terminated' | 'stopped' | 'unknown'
  ready: boolean | null
  restart_count: number | null
  reason: string | null
  last_exit_reason: string | null
  started_at: number | null
  cpu_limit: string | null
  memory_limit: string | null
  ephemeral_storage_limit: string | null
  cpu_usage_millicores?: number | null
  memory_used_bytes?: number | null
}

type ContainerDisplayState = { label: string; variant: StatusVariant }

function containerDisplayState(
  container: WorkspaceContainer | undefined,
  t: TFunction
): ContainerDisplayState {
  switch (container?.state) {
    case 'running':
      if (container.ready === false) {
        return { label: t('Not ready'), variant: 'warning' }
      }
      return {
        label: t('Running'),
        variant: container.ready ? 'success' : 'info',
      }
    case 'waiting':
      return {
        label: ['CrashLoopBackOff', 'Restarting'].includes(
          container.reason ?? ''
        )
          ? t('Restarting')
          : t('Waiting'),
        variant: 'warning',
      }
    case 'terminated':
      return { label: t('Terminated'), variant: 'danger' }
    case 'stopped':
      return { label: t('Stopped'), variant: 'neutral' }
    default:
      return { label: t('Unknown'), variant: 'neutral' }
  }
}

type WorkspaceContainersProps = {
  containers?: WorkspaceContainer[] | null
  storageLimit?: string | null
  storageUsedBytes?: number | null
}

export function WorkspaceContainers(props: WorkspaceContainersProps) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const unavailable = t('Unavailable')
  const hasStorage =
    props.storageLimit != null || props.storageUsedBytes != null

  return (
    <div className='max-w-lg min-w-0 space-y-2 whitespace-normal sm:min-w-64'>
      {props.containers?.length ? (
        <div className='divide-y'>
          {props.containers.map((container) => {
            const label =
              container.name === 'paseo' ? 'Paseo' : t('Executor container')
            const status = containerDisplayState(container, t)
            const cpu = container.cpu_usage_millicores
            const memory = container.memory_used_bytes
            const readiness = container.ready ? t('Ready') : t('Not ready')
            return (
              <section
                key={container.name}
                aria-label={label}
                className='space-y-1 py-2 first:pt-0 last:pb-0'
              >
                <div className='flex flex-wrap items-center gap-x-2 gap-y-1'>
                  <span>{label}</span>
                  <StatusBadge
                    label={status.label}
                    variant={status.variant}
                    copyable={false}
                  />
                </div>
                <dl
                  className='[&_dt]:text-muted-foreground grid grid-cols-[minmax(0,1fr)_minmax(0,1fr)] gap-x-2 gap-y-1 text-xs [&_dd]:wrap-anywhere'
                  data-table-text='secondary'
                >
                  <dt>{t('CPU usage / limit')}</dt>
                  <dd>
                    {cpu == null
                      ? unavailable
                      : `${formatNumber(cpu, locale)}m`}{' '}
                    / {container.cpu_limit ?? unavailable}
                  </dd>
                  <dt>{t('Memory usage / limit')}</dt>
                  <dd>
                    {memory == null ? unavailable : formatBytes(memory, locale)}{' '}
                    / {container.memory_limit ?? unavailable}
                  </dd>
                  {container.ephemeral_storage_limit && (
                    <>
                      <dt>{t('Ephemeral storage limit')}</dt>
                      <dd>{container.ephemeral_storage_limit}</dd>
                    </>
                  )}
                  {container.ready != null && (
                    <>
                      <dt>{t('Readiness')}</dt>
                      <dd>{readiness}</dd>
                    </>
                  )}
                  {container.restart_count != null && (
                    <>
                      <dt>{t('Restart count')}</dt>
                      <dd>{formatNumber(container.restart_count, locale)}</dd>
                    </>
                  )}
                  {container.started_at && (
                    <>
                      <dt>{t('Started')}</dt>
                      <dd>{formatTimestampToDate(container.started_at)}</dd>
                    </>
                  )}
                  {container.reason && (
                    <>
                      <dt>{t('Reason')}</dt>
                      <dd>{container.reason}</dd>
                    </>
                  )}
                  {container.last_exit_reason && (
                    <>
                      <dt>{t('Last exit reason')}</dt>
                      <dd>{container.last_exit_reason}</dd>
                    </>
                  )}
                </dl>
              </section>
            )
          })}
        </div>
      ) : (
        <span className='text-muted-foreground'>
          {t('Container status unavailable')}
        </span>
      )}
      {hasStorage && (
        <dl
          className='flex flex-wrap items-baseline gap-x-2 gap-y-1 border-t pt-2 text-xs'
          data-table-text='secondary'
        >
          <dt className='text-muted-foreground'>
            {t('Shared workspace storage usage / limit')}
          </dt>
          <dd>
            {props.storageUsedBytes == null
              ? unavailable
              : formatBytes(props.storageUsedBytes, locale)}{' '}
            / {props.storageLimit ?? unavailable}
          </dd>
        </dl>
      )}
    </div>
  )
}
