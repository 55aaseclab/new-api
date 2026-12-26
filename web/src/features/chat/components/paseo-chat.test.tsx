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
// @vitest-environment jsdom
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from '@testing-library/react'
import { StrictMode } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { PaseoChat } from './paseo-chat'

const mocks = vi.hoisted(() => ({
  post: vi.fn(),
  useStatus: vi.fn(),
  i18n: { resolvedLanguage: 'zhCN' },
}))

vi.mock('@/lib/http-client', () => ({ api: { post: mocks.post } }))
vi.mock('@/hooks/use-status', () => ({ useStatus: mocks.useStatus }))
vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (label: string) => label, i18n: mocks.i18n }),
}))

function renderPaseo() {
  const client = new QueryClient()
  render(
    <QueryClientProvider client={client}>
      <StrictMode>
        <PaseoChat />
      </StrictMode>
    </QueryClientProvider>
  )
}

describe('Paseo chat', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    mocks.i18n.resolvedLanguage = 'zhCN'
    mocks.useStatus.mockReturnValue({
      status: { paseo_enabled: true },
      loading: false,
    })
  })
  afterEach(() => {
    cleanup()
    vi.restoreAllMocks()
    vi.useRealTimers()
  })

  it('requests the current user launch and opens the returned ticket in the iframe', async () => {
    const url =
      'https://p-synthetic.workspaces.example.test/__paseo/launch#synthetic-ticket'
    mocks.post.mockResolvedValue({
      data: { success: true, data: { url } },
    })
    renderPaseo()

    expect(screen.getByRole('status')).toHaveTextContent(
      'Starting the workspace…'
    )
    const frame = await screen.findByTitle('Paseo')
    expect(frame.getAttribute('src')).toBe(
      'https://p-synthetic.workspaces.example.test/__paseo/launch?lang=zh-CN#synthetic-ticket'
    )
    expect(frame.getAttribute('referrerpolicy')).toBe('no-referrer')
    expect(screen.queryByRole('status')).toBeNull()
    expect(mocks.post).toHaveBeenCalledWith(
      '/api/paseo/launch',
      { language: 'zhCN' },
      expect.objectContaining({ skipErrorHandler: true })
    )
  })

  it('keeps the same status through iframe loads and reveals only the matching frame', async () => {
    const origin = 'https://workspace.example.test'
    mocks.post.mockResolvedValue({
      data: {
        success: true,
        data: {
          url: `${origin}/__paseo/launch#synthetic-ticket`,
          startup_handoff: true,
        },
      },
    })
    renderPaseo()

    const status = screen.getByRole('status')
    const frame = (await screen.findByTitle('Paseo')) as HTMLIFrameElement
    const sendStartup = (
      state: string,
      sender = frame.contentWindow,
      senderOrigin = origin
    ) => {
      fireEvent(
        window,
        new MessageEvent('message', {
          origin: senderOrigin,
          source: sender,
          data: { type: 'mt-paseo:startup', state },
        })
      )
    }
    fireEvent.load(frame)
    fireEvent.load(frame)
    sendStartup('ready', frame.contentWindow, 'https://other.example.test')
    sendStartup('ready', window)
    expect(screen.getByRole('status')).toBe(status)
    expect(frame).toHaveAttribute('inert')

    sendStartup('error')
    expect(screen.queryByRole('status')).toBeNull()
    expect(frame).not.toHaveAttribute('inert')

    sendStartup('starting')
    expect(screen.getByRole('status')).toBeVisible()
    sendStartup('ready')
    expect(screen.queryByRole('status')).toBeNull()
    expect(screen.getByTitle('Paseo')).toBe(frame)
    expect(frame).not.toHaveAttribute('inert')
  })

  it('posts a ready workspace ticket to the existing iframe exactly once', async () => {
    const origin = 'https://workspace.example.test'
    const ticket = 'a'.repeat(43)
    const submit = vi
      .spyOn(HTMLFormElement.prototype, 'submit')
      .mockImplementation(() => {})
    mocks.post.mockResolvedValue({
      data: {
        success: true,
        data: { url: `${origin}/__paseo/launch#${ticket}`, ready_entry: true },
      },
    })
    renderPaseo()

    const frame = (await screen.findByTitle('Paseo')) as HTMLIFrameElement
    expect(frame).not.toHaveAttribute('src')
    expect(frame).toHaveAttribute('inert')
    expect(submit).toHaveBeenCalledTimes(1)
    const form = submit.mock.contexts[0] as HTMLFormElement
    expect(form.target).toBe(frame.name)
    expect(form.action).toBe(`${origin}/`)
    expect(form.method).toBe('post')
    expect(new FormData(form).get('ticket')).toBe(ticket)
    expect(document.body).not.toContainElement(form)

    fireEvent(
      window,
      new MessageEvent('message', {
        origin,
        source: frame.contentWindow,
        data: { type: 'mt-paseo:startup', state: 'ready' },
      })
    )
    expect(frame).not.toHaveAttribute('inert')
  })

  it('requests one fresh ticket and uses the launcher after a verified fast entry fallback', async () => {
    const origin = 'https://workspace.example.test'
    const firstTicket = 'a'.repeat(43)
    const nextTicket = 'b'.repeat(43)
    const submit = vi
      .spyOn(HTMLFormElement.prototype, 'submit')
      .mockImplementation(() => {})
    for (const ticket of [firstTicket, nextTicket]) {
      mocks.post.mockResolvedValueOnce({
        data: {
          success: true,
          data: {
            url: `${origin}/__paseo/launch#${ticket}`,
            ready_entry: true,
          },
        },
      })
    }
    renderPaseo()

    const frame = (await screen.findByTitle('Paseo')) as HTMLIFrameElement
    const sendFallback = (
      sender = frame.contentWindow,
      senderOrigin = origin
    ) =>
      fireEvent(
        window,
        new MessageEvent('message', {
          origin: senderOrigin,
          source: sender,
          data: { type: 'mt-paseo:startup', state: 'fallback' },
        })
      )
    sendFallback(window)
    sendFallback(frame.contentWindow, 'https://other.example.test')
    expect(mocks.post).toHaveBeenCalledTimes(1)
    sendFallback()
    sendFallback()

    await waitFor(() =>
      expect(screen.getByTitle('Paseo')).toHaveAttribute(
        'src',
        `${origin}/__paseo/launch?lang=zh-CN#${nextTicket}`
      )
    )
    expect(mocks.post).toHaveBeenCalledTimes(2)
    expect(submit).toHaveBeenCalledTimes(1)
  })

  it('falls back to the launcher if ready entry never reports that it loaded', async () => {
    vi.useFakeTimers()
    const origin = 'https://workspace.example.test'
    vi.spyOn(HTMLFormElement.prototype, 'submit').mockImplementation(() => {})
    for (const digit of ['a', 'b']) {
      mocks.post.mockResolvedValueOnce({
        data: {
          success: true,
          data: {
            url: `${origin}/__paseo/launch#${digit.repeat(43)}`,
            ready_entry: true,
          },
        },
      })
    }

    renderPaseo()
    await act(() => vi.advanceTimersByTimeAsync(1))
    expect(screen.getByTitle('Paseo')).not.toHaveAttribute('src')
    expect(mocks.post).toHaveBeenCalledTimes(1)

    await act(() => vi.advanceTimersByTimeAsync(15_001))
    expect(screen.getByTitle('Paseo')).toHaveAttribute(
      'src',
      `${origin}/__paseo/launch?lang=zh-CN#${'b'.repeat(43)}`
    )
    await act(() => vi.advanceTimersByTimeAsync(15_000))
    expect(mocks.post).toHaveBeenCalledTimes(2)
  })

  it('gets a new launch when the gateway language changes', async () => {
    mocks.post.mockResolvedValue({
      data: { success: true, data: { url: 'https://workspace.example.test/' } },
    })
    const client = new QueryClient()
    const page = (
      <QueryClientProvider client={client}>
        <PaseoChat />
      </QueryClientProvider>
    )
    const view = render(page)
    await screen.findByTitle('Paseo')
    mocks.i18n.resolvedLanguage = 'zhTW'
    view.rerender(
      <QueryClientProvider client={client}>
        <PaseoChat />
      </QueryClientProvider>
    )
    const frame = await screen.findByTitle('Paseo')
    expect(frame.getAttribute('src')).toBe(
      'https://workspace.example.test/?lang=zh-TW'
    )
    expect(mocks.post).toHaveBeenLastCalledWith(
      '/api/paseo/launch',
      { language: 'zhTW' },
      expect.objectContaining({ skipErrorHandler: true })
    )
  })

  it('keeps the feature disabled without requesting a workspace', () => {
    mocks.useStatus.mockReturnValue({
      status: { paseo_enabled: false },
      loading: false,
    })
    renderPaseo()

    expect(screen.getByText('Chat preset not found')).toBeTruthy()
    expect(mocks.post).not.toHaveBeenCalled()
    expect(screen.queryByTitle('Paseo')).toBeNull()
  })

  it('allows a new launch after the service rejects a request', async () => {
    mocks.post.mockRejectedValueOnce(new Error('Workspace is stopping'))
    mocks.post.mockResolvedValueOnce({
      data: { success: true, data: { url: 'https://workspace.example.test/' } },
    })
    renderPaseo()

    expect(await screen.findByText('Workspace is stopping')).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
    expect(await screen.findByTitle('Paseo')).toBeTruthy()
  })
})
