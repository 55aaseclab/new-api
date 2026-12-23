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

import { Dialog } from '@/components/dialog'
import { StatusBadge, type StatusVariant } from '@/components/status-badge'
import { Button } from '@/components/ui/button'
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
  workspaceId: string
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
  if (!props.containers?.length && !hasStorage) {
    return (
      <span className='text-muted-foreground whitespace-normal'>
        {t('Container status unavailable')}
      </span>
    )
  }

  const entries = [
    { name: 'paseo', label: 'Paseo' },
    { name: 'provider-executor', label: t('Executor container') },
  ].map((entry) => {
    const container = props.containers?.find((item) => item.name === entry.name)
    return { ...entry, container, status: containerDisplayState(container, t) }
  })

  return (
    <div className='flex flex-col items-start gap-0.5'>
      {entries.map(({ name, label, status }) => (
        <div key={name} className='flex flex-wrap items-center gap-x-1.5'>
          <span>{label}</span>
          <StatusBadge
            label={status.label}
            variant={status.variant}
            copyable={false}
          />
        </div>
      ))}
      <Dialog
        title={t('Container details')}
        description={
          <span className='font-mono break-all'>{props.workspaceId}</span>
        }
        trigger={
          <Button variant='ghost' size='xs' className='-ms-1.5 h-6'>
            {t('Container details')}
          </Button>
        }
      >
        <div className='grid gap-3 sm:grid-cols-2'>
          {entries.map(({ name, label, container, status }) => {
            const cpu = container?.cpu_usage_millicores
            const memory = container?.memory_used_bytes
            let readiness = unavailable
            if (container?.ready != null) {
              readiness = container.ready ? t('Ready') : t('Not ready')
            }
            return (
              <section key={name} className='min-w-0 rounded-lg border p-3'>
                <div className='mb-3 flex flex-wrap items-center justify-between gap-2'>
                  <h3 className='text-sm font-medium'>{label}</h3>
                  <StatusBadge
                    label={status.label}
                    variant={status.variant}
                    copyable={false}
                  />
                </div>
                <dl className='[&_dt]:text-muted-foreground grid grid-cols-[minmax(0,1fr)_minmax(0,1fr)] gap-x-3 gap-y-1.5 text-sm [&_dd]:break-words'>
                  <dt>{t('Readiness')}</dt>
                  <dd>{readiness}</dd>
                  <dt>{t('Restart count')}</dt>
                  <dd>
                    {container?.restart_count == null
                      ? unavailable
                      : formatNumber(container.restart_count, locale)}
                  </dd>
                  <dt>{t('Started')}</dt>
                  <dd>
                    {container?.started_at
                      ? formatTimestampToDate(container.started_at)
                      : unavailable}
                  </dd>
                  <dt>{t('CPU usage / limit')}</dt>
                  <dd>
                    {cpu == null
                      ? unavailable
                      : `${formatNumber(cpu, locale)}m`}{' '}
                    / {container?.cpu_limit ?? unavailable}
                  </dd>
                  <dt>{t('Memory usage / limit')}</dt>
                  <dd>
                    {memory == null ? unavailable : formatBytes(memory, locale)}{' '}
                    / {container?.memory_limit ?? unavailable}
                  </dd>
                  <dt>{t('Ephemeral storage limit')}</dt>
                  <dd>{container?.ephemeral_storage_limit ?? unavailable}</dd>
                  {container?.reason && (
                    <>
                      <dt>{t('Reason')}</dt>
                      <dd>{container.reason}</dd>
                    </>
                  )}
                  {container?.last_exit_reason && (
                    <>
                      <dt>{t('Last exit reason')}</dt>
                      <dd>{container.last_exit_reason}</dd>
                    </>
                  )}
                </dl>
              </section>
            )
          })}
          <section className='rounded-lg border p-3 sm:col-span-2'>
            <dl className='flex flex-wrap items-center justify-between gap-2 text-sm'>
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
          </section>
        </div>
      </Dialog>
    </div>
  )
}
