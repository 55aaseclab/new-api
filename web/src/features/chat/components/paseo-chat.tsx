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
import { useId } from 'react'
import { useTranslation } from 'react-i18next'

import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { useStatus } from '@/hooks/use-status'
import { toIntlLocale } from '@/i18n/languages'
import { api } from '@/lib/http-client'

export function PaseoChat() {
  const { t, i18n } = useTranslation()
  const language = i18n.resolvedLanguage ?? i18n.language ?? 'en'
  const { status, loading } = useStatus()
  const enabled = status?.paseo_enabled === true
  const instanceId = useId()
  const launch = useQuery({
    // Each route mount needs a fresh, single-use launch ticket. Keep it in
    // memory for this iframe instance and discard it after unmount.
    queryKey: ['paseo-launch', instanceId, language],
    queryFn: async ({ signal }) => {
      const response = await api.post<{
        success: boolean
        data?: { url: string }
      }>('/api/paseo/launch', { language }, { signal, skipErrorHandler: true })
      if (!response.data.success || !response.data.data?.url) {
        throw new Error(t('Unable to open chat'))
      }
      const url = new URL(response.data.data.url)
      if (
        (url.protocol !== 'https:' && url.protocol !== 'http:') ||
        url.origin === window.location.origin
      ) {
        throw new Error(t('Unable to open chat'))
      }
      url.searchParams.set('lang', toIntlLocale(language) ?? 'en')
      return url.href
    },
    enabled,
    retry: false,
    staleTime: Infinity,
    gcTime: 0,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  })

  if (loading || (enabled && launch.isPending)) {
    return (
      <LoadingState className='h-full' message={t('Starting the workspace…')} />
    )
  }
  if (!enabled) {
    return <ErrorState title={t('Chat preset not found')} />
  }
  if (launch.isError || !launch.data) {
    return (
      <ErrorState
        title={t('Unable to open chat')}
        description={launch.error?.message}
        onRetry={() => void launch.refetch()}
      />
    )
  }
  return (
    <iframe
      src={launch.data}
      className='h-full w-full border-0'
      referrerPolicy='no-referrer'
      // oxlint-disable-next-line react/iframe-missing-sandbox -- The server validates the dedicated workspace origin, and the child needs its own origin for the session cookie and WebSocket.
      sandbox='allow-scripts allow-same-origin allow-forms allow-downloads'
      title='Paseo'
    />
  )
}
