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
import {
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
  Outlet,
  RouterProvider,
} from '@tanstack/react-router'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import {
  AxiosError,
  AxiosHeaders,
  type InternalAxiosRequestConfig,
} from 'axios'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import { UserAuthForm } from '../components/user-auth-form'

vi.mock('@/hooks/use-status', () => ({
  useStatus: () => ({ status: null }),
}))

const adapter = api.defaults.adapter

beforeEach(() => {
  vi.spyOn(window, 'scrollTo').mockImplementation(() => {})
})

afterEach(() => {
  api.defaults.adapter = adapter
})

async function signInWithRateLimitedResponse(retryAfter: string | undefined) {
  api.defaults.adapter = async (config: InternalAxiosRequestConfig) => {
    const headers = new AxiosHeaders()
    if (retryAfter !== undefined) headers.set('Retry-After', retryAfter)
    throw new AxiosError(
      'Request failed with status code 429',
      undefined,
      config,
      undefined,
      {
        config,
        status: 429,
        statusText: 'Too Many Requests',
        headers,
        data: '',
      }
    )
  }

  const root = createRootRoute({ component: Outlet })
  const router = createRouter({
    routeTree: root.addChildren([
      createRoute({
        getParentRoute: () => root,
        path: '/sign-in',
        component: UserAuthForm,
      }),
      createRoute({ getParentRoute: () => root, path: '/forgot-password' }),
    ]),
    history: createMemoryHistory({ initialEntries: ['/sign-in'] }),
  })
  render(<RouterProvider router={router} />)
  const user = userEvent.setup()
  await user.type(
    await screen.findByLabelText('Username or Email'),
    'test-account'
  )
  await user.type(screen.getByLabelText('Password'), 'test-password')
  await user.click(screen.getByRole('button', { name: 'Sign in' }))
  return screen.findByRole('alert')
}

it('shows the server retry delay after an HTTP 429 response', async () => {
  const feedback = await signInWithRateLimitedResponse('37')
  expect(feedback).toHaveTextContent('Too many requests')
  expect(feedback).toHaveTextContent('Try again in about 37s.')
})

it('converts an HTTP-date Retry-After value to a suggested delay', async () => {
  const now = Date.parse('Wed, 23 Dec 2026 03:00:00 GMT')
  vi.spyOn(Date, 'now').mockReturnValue(now)

  const feedback = await signInWithRateLimitedResponse(
    'Wed, 23 Dec 2026 03:00:42 GMT'
  )
  expect(feedback).toHaveTextContent('Try again in about 42s.')
})

it.each([undefined, 'invalid'])(
  'shows generic retry guidance when the Retry-After value is %j',
  async (retryAfter) => {
    const feedback = await signInWithRateLimitedResponse(retryAfter)
    expect(feedback).toHaveTextContent('Too many requests')
    expect(feedback).toHaveTextContent(
      'Please wait a moment before trying again.'
    )
  }
)
