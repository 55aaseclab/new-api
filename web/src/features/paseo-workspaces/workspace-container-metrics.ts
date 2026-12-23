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

import { formatBytes, formatNumber, formatTimestampToDate } from '@/lib/format'

import type { WorkspaceContainer } from './workspace-containers'

export function workspaceContainerMetrics(t: TFunction, locale?: string) {
  const unavailable = t('Unavailable')
  return [
    {
      id: 'container_cpu',
      header: t('CPU usage / limit'),
      value: (container: WorkspaceContainer) => {
        const cpu = container.cpu_usage_millicores
        const usage =
          cpu == null ? unavailable : `${formatNumber(cpu, locale)}m`
        return `${usage} / ${container.cpu_limit ?? unavailable}`
      },
    },
    {
      id: 'container_memory',
      header: t('Memory usage / limit'),
      value: (container: WorkspaceContainer) => {
        const memory = container.memory_used_bytes
        const usage = memory == null ? unavailable : formatBytes(memory, locale)
        return `${usage} / ${container.memory_limit ?? unavailable}`
      },
    },
    {
      id: 'container_readiness',
      header: t('Readiness'),
      value: (container: WorkspaceContainer) => {
        if (container.ready == null) return null
        return container.ready ? t('Ready') : t('Not ready')
      },
    },
    {
      id: 'container_restarts',
      header: t('Restart count'),
      value: (container: WorkspaceContainer) =>
        container.restart_count == null
          ? null
          : formatNumber(container.restart_count, locale),
    },
    {
      id: 'container_started_at',
      header: t('Started'),
      value: (container: WorkspaceContainer) =>
        container.started_at == null
          ? null
          : formatTimestampToDate(container.started_at),
    },
    {
      id: 'container_ephemeral_storage',
      header: t('Ephemeral storage limit'),
      value: (container: WorkspaceContainer) =>
        container.ephemeral_storage_limit,
    },
  ]
}
