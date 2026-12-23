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
  container: WorkspaceContainer,
  t: TFunction
): ContainerDisplayState {
  switch (container.state) {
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

export function WorkspaceContainerName(props: {
  container: WorkspaceContainer
}) {
  const { t } = useTranslation()
  const { container } = props
  const label = container.name === 'paseo' ? 'Paseo' : t('Executor container')
  const status = containerDisplayState(container, t)
  return (
    <div className='space-y-1'>
      <div className='inline-flex items-center gap-1.5 whitespace-nowrap'>
        <span className='font-medium'>{label}</span>
        <StatusBadge
          label={status.label}
          variant={status.variant}
          copyable={false}
        />
      </div>
      {(container.reason || container.last_exit_reason) && (
        <div className='text-muted-foreground flex flex-wrap gap-x-2 text-xs'>
          {container.reason && (
            <span title={t('Reason')}>{container.reason}</span>
          )}
          {container.last_exit_reason &&
            container.last_exit_reason !== container.reason && (
              <span title={t('Last exit reason')}>
                {container.last_exit_reason}
              </span>
            )}
        </div>
      )}
    </div>
  )
}
