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
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'

import { api } from '@/lib/http-client'
import { createServerError } from '@/lib/server-error-message'

export type PaseoInstance = {
  name: string
  status: 'online' | 'offline' | 'unknown'
  role: 'master' | 'worker'
  sync: 'synced' | 'partial' | 'stale' | 'unknown'
  cpu_usage_millicores: number | null
  cpu_capacity_millicores: number | null
  memory_used_bytes: number | null
  memory_capacity_bytes: number | null
  storage_used_bytes: number | null
  storage_capacity_bytes: number | null
  version: string | null
  runtime: string | null
  started_at: number | null
  sampled_at: number | null
  reported_at: number | null
}

export function usePaseoInstances(
  userId: number,
  role: number,
  enabled: boolean
) {
  const { t } = useTranslation()
  return useQuery({
    queryKey: ['paseo-instances', userId, role],
    queryFn: async ({ signal }) => {
      const { data } = await api.get<{
        success: boolean
        data?: { instances: PaseoInstance[] }
      }>('/api/paseo/admin/instances', { signal, skipErrorHandler: true })
      if (!data?.success || !Array.isArray(data.data?.instances)) {
        throw createServerError(data, t('Unable to load instances.'))
      }
      return data.data.instances
    },
    enabled,
    retry: false,
    meta: { errorToast: false },
  })
}
