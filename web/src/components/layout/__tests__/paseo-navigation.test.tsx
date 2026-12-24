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
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
  Link,
  RouterProvider,
} from '@tanstack/react-router'
import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { Route as PaseoRoute } from '@/routes/_authenticated/chat/paseo'
import { useAuthStore } from '@/stores/auth-store'

import { AuthenticatedLayout } from '../components/authenticated-layout'

const post = vi.hoisted(() => vi.fn())

vi.mock('@/lib/http-client', () => ({ api: { post } }))
vi.mock('@/hooks/use-status', () => ({
  useStatus: () => ({ status: { paseo_enabled: true }, loading: false }),
}))
vi.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (label: string) => label,
    i18n: { resolvedLanguage: 'zhCN' },
  }),
}))
vi.mock('@/components/command-menu', () => ({ CommandMenu: () => null }))
vi.mock('../components/app-header', () => ({ AppHeader: () => null }))
vi.mock('../components/app-sidebar', () => ({
  AppSidebar: () => (
    <nav>
      <Link to='/chat/paseo'>Paseo</Link>
      <Link to='/playground'>Playground</Link>
    </nav>
  ),
}))

const origin = 'https://workspace.example.test'

function signIn(userId: number, sid: string) {
  useAuthStore.getState().auth.setBundle({
    user: { id: userId, username: 'tester', role: 1 },
    access_token: 'synthetic-access-token',
    token_type: 'Bearer',
    access_expires_at: 3600,
    session: {
      sid,
      current: true,
      login_method: 'password',
      ip: '127.0.0.1',
      user_agent: 'test',
      created_at: 0,
      last_active_at: 0,
      expires_at: 3600,
    },
  })
}

function renderDashboard() {
  const root = createRootRoute()
  const authenticated = createRoute({
    id: '_authenticated',
    getParentRoute: () => root,
    component: AuthenticatedLayout,
  })
  const paseo = createRoute({
    path: '/chat/paseo',
    getParentRoute: () => authenticated,
    component: PaseoRoute.options.component,
  })
  const playground = createRoute({
    path: '/playground',
    getParentRoute: () => authenticated,
    component: () => <h1>Playground</h1>,
  })
  const router = createRouter({
    routeTree: root.addChildren([
      authenticated.addChildren([paseo, playground]),
    ]),
    history: createMemoryHistory({ initialEntries: ['/playground'] }),
  })
  const client = new QueryClient()
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
}

function notifyReady(frame: HTMLIFrameElement) {
  fireEvent(
    window,
    new MessageEvent('message', {
      origin,
      source: frame.contentWindow,
      data: { type: 'mt-paseo:startup', state: 'ready' },
    })
  )
}

describe('Paseo navigation', () => {
  beforeEach(() => {
    vi.spyOn(window, 'scrollTo').mockImplementation(() => {})
    signIn(1, 'first-session')
    post.mockResolvedValue({
      data: {
        success: true,
        data: {
          url: `${origin}/__paseo/launch#synthetic-ticket`,
          startup_handoff: true,
        },
      },
    })
  })

  afterEach(() => {
    cleanup()
    useAuthStore.getState().auth.reset()
  })

  it('keeps the ready workspace when returning from Playground', async () => {
    renderDashboard()
    expect(
      await screen.findByRole('heading', { name: 'Playground' })
    ).toBeVisible()
    expect(post).not.toHaveBeenCalled()

    fireEvent.click(screen.getByRole('link', { name: 'Paseo' }))
    const frame = (await screen.findByTitle('Paseo')) as HTMLIFrameElement
    const contentWindow = frame.contentWindow
    const src = frame.src
    notifyReady(frame)
    expect(screen.queryByRole('status')).toBeNull()

    fireEvent.click(screen.getByRole('link', { name: 'Playground' }))
    expect(
      await screen.findByRole('heading', { name: 'Playground' })
    ).toBeVisible()
    expect(frame).toBeInTheDocument()
    expect(frame).not.toBeVisible()
    expect(frame.closest('[inert]')).not.toBeNull()

    fireEvent.click(screen.getByRole('link', { name: 'Paseo' }))
    await waitFor(() => expect(frame).toBeVisible())
    expect(screen.getByTitle('Paseo')).toBe(frame)
    expect(frame.contentWindow).toBe(contentWindow)
    expect(frame.src).toBe(src)
    expect(screen.queryByRole('status')).toBeNull()
    expect(post).toHaveBeenCalledTimes(1)
  })

  it.each([
    { change: 'account', userId: 2, sid: 'first-session' },
    { change: 'session', userId: 1, sid: 'replacement-session' },
  ])(
    'removes a hidden workspace when the dashboard $change changes',
    async ({ userId, sid }) => {
      renderDashboard()
      await screen.findByRole('heading', { name: 'Playground' })
      fireEvent.click(screen.getByRole('link', { name: 'Paseo' }))
      const frame = (await screen.findByTitle('Paseo')) as HTMLIFrameElement
      notifyReady(frame)
      fireEvent.click(screen.getByRole('link', { name: 'Playground' }))
      await screen.findByRole('heading', { name: 'Playground' })

      act(() => signIn(userId, sid))
      expect(frame).not.toBeInTheDocument()
      expect(post).toHaveBeenCalledTimes(1)

      fireEvent.click(screen.getByRole('link', { name: 'Paseo' }))
      expect(await screen.findByTitle('Paseo')).not.toBe(frame)
      expect(post).toHaveBeenCalledTimes(2)
    }
  )
})
