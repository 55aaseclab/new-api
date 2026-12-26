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
import { useId, useLayoutEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { ErrorState } from '@/components/error-state'
import { useStatus } from '@/hooks/use-status'
import { toIntlLocale } from '@/i18n/languages'
import { api } from '@/lib/http-client'

// The embedded launcher has its own three-minute startup deadline.
const startupTimeoutMs = 210_000
const readyEntryTimeoutMs = 15_000
const launchTicketPattern = /^[A-Za-z0-9_-]{43}$/

export function PaseoChat() {
  const { t, i18n } = useTranslation()
  const language = i18n.resolvedLanguage ?? i18n.language ?? 'en'
  const { status, loading } = useStatus()
  const enabled = status?.paseo_enabled === true
  const instanceId = useId()
  const iframeRef = useRef<HTMLIFrameElement>(null)
  const submittedTicket = useRef<string | undefined>(undefined)
  const useLauncher = useRef(false)
  const [visibleFrame, setVisibleFrame] = useState<string>()
  const [timedOutFrame, setTimedOutFrame] = useState<string>()
  const launch = useQuery({
    // Each route mount needs a fresh, single-use launch ticket. Keep it in
    // memory for this iframe instance and discard it after unmount.
    queryKey: ['paseo-launch', instanceId, language],
    queryFn: async ({ signal }) => {
      const response = await api.post<{
        success: boolean
        data?: { url: string; startup_handoff?: boolean; ready_entry?: boolean }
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
      const ticket = url.hash.slice(1)
      const readyEntry =
        !useLauncher.current &&
        response.data.data.ready_entry === true &&
        url.pathname === '/__paseo/launch' &&
        !url.search &&
        !url.username &&
        !url.password &&
        launchTicketPattern.test(ticket)
      url.searchParams.set('lang', toIntlLocale(language) ?? 'en')
      return {
        url: url.href,
        origin: url.origin,
        readyTicket: readyEntry ? ticket : undefined,
        startupHandoff:
          readyEntry || response.data.data.startup_handoff === true,
      }
    },
    enabled,
    retry: false,
    staleTime: Infinity,
    gcTime: 0,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  })

  const refetchLaunch = launch.refetch
  const frame = enabled && !launch.isFetching ? launch.data : undefined
  useLayoutEffect(() => {
    if (!frame?.startupHandoff) return
    const frameUrl = frame.url

    let timeout: number
    function fallbackToLauncher() {
      if (useLauncher.current) return
      useLauncher.current = true
      window.clearTimeout(timeout)
      void refetchLaunch()
    }
    function armTimeout() {
      window.clearTimeout(timeout)
      if (frame?.readyTicket) {
        timeout = window.setTimeout(fallbackToLauncher, readyEntryTimeoutMs)
        return
      }
      timeout = window.setTimeout(
        () => setTimedOutFrame(frameUrl),
        startupTimeoutMs
      )
    }
    armTimeout()

    const onStartup = (event: MessageEvent) => {
      if (
        event.origin !== frame.origin ||
        event.source !== iframeRef.current?.contentWindow ||
        event.data?.type !== 'mt-paseo:startup'
      ) {
        return
      }
      if (event.data.state === 'fallback' && frame.readyTicket) {
        fallbackToLauncher()
      } else if (event.data.state === 'starting') {
        setVisibleFrame(undefined)
        setTimedOutFrame(undefined)
        armTimeout()
      } else if (event.data.state === 'ready' || event.data.state === 'error') {
        window.clearTimeout(timeout)
        setTimedOutFrame(undefined)
        setVisibleFrame(frameUrl)
      }
    }
    window.addEventListener('message', onStartup)
    const iframe = iframeRef.current
    if (
      iframe &&
      frame.readyTicket &&
      submittedTicket.current !== frame.readyTicket
    ) {
      submittedTicket.current = frame.readyTicket
      // Navigate the child directly while keeping the one-use ticket in the
      // request body. A temporary native form supplies the portal's Origin.
      const form = document.createElement('form')
      form.action = new URL('/', frame.origin).href
      form.method = 'post'
      form.target = iframe.name
      form.hidden = true
      const input = document.createElement('input')
      input.type = 'hidden'
      input.name = 'ticket'
      input.value = frame.readyTicket
      form.append(input)
      document.body.append(form)
      try {
        form.submit()
      } finally {
        form.remove()
      }
    }
    return () => {
      window.removeEventListener('message', onStartup)
      window.clearTimeout(timeout)
    }
  }, [frame, refetchLaunch])

  if (!enabled && !loading) {
    return <ErrorState title={t('Chat preset not found')} />
  }
  if (launch.isError && !launch.isFetching) {
    return (
      <ErrorState
        title={t('Unable to open chat')}
        description={launch.error?.message}
        onRetry={() => void refetchLaunch()}
      />
    )
  }

  const awaitingFrame = frame?.startupHandoff && visibleFrame !== frame.url
  const timedOut = awaitingFrame && timedOutFrame === frame.url
  const waiting = loading || !frame || awaitingFrame
  return (
    <div className='relative h-full'>
      {frame && (
        <iframe
          key={frame.url}
          ref={iframeRef}
          name={`paseo-${instanceId}`}
          src={frame.readyTicket ? undefined : frame.url}
          className='block h-full w-full border-0'
          inert={waiting}
          referrerPolicy='no-referrer'
          // oxlint-disable-next-line react/iframe-missing-sandbox -- The server validates the dedicated workspace origin, and the child needs its own origin for the session cookie and WebSocket.
          sandbox='allow-scripts allow-same-origin allow-forms allow-downloads'
          title='Paseo'
        />
      )}
      {waiting && (
        <div className='bg-background absolute inset-0 grid place-items-center text-sm'>
          {timedOut ? (
            <ErrorState
              title={t('Paseo is unavailable.')}
              onRetry={() => void refetchLaunch()}
            />
          ) : (
            <div role='status'>{t('Starting the workspace…')}</div>
          )}
        </div>
      )}
    </div>
  )
}
