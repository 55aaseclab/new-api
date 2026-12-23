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
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'

import { PaseoWorkspaces } from '..'

const mocks = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }))

vi.mock('@/lib/http-client', () => ({ api: mocks }))
vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (label: string) => label }),
}))

afterEach(() => {
  cleanup()
  vi.resetAllMocks()
})

it('routes a stop only after confirmation and refreshes the inventory', async () => {
  const workspaceID = 'p-0123456789abcdef01234567'
  mocks.get.mockResolvedValue({
    data: {
      success: true,
      data: {
        workspaces: [
          {
            id: workspaceID,
            user_id: '2',
            state: 'ready',
          },
        ],
      },
    },
  })
  mocks.post.mockResolvedValue({ data: { success: true } })
  const client = new QueryClient()
  render(
    <QueryClientProvider client={client}>
      <PaseoWorkspaces />
    </QueryClientProvider>
  )

  const workspace = await screen.findByRole('row', {
    name: new RegExp(workspaceID),
  })
  fireEvent.click(within(workspace).getByRole('button', { name: 'Open menu' }))
  fireEvent.click(
    await screen.findByRole('menuitem', { name: 'Stop workspace' })
  )
  const firstDialog = await screen.findByRole('alertdialog')
  fireEvent.click(within(firstDialog).getByRole('button', { name: 'Cancel' }))
  await waitFor(() => expect(screen.queryByRole('alertdialog')).toBeNull())
  expect(mocks.post).not.toHaveBeenCalled()

  fireEvent.click(within(workspace).getByRole('button', { name: 'Open menu' }))
  fireEvent.click(
    await screen.findByRole('menuitem', { name: 'Stop workspace' })
  )
  const secondDialog = await screen.findByRole('alertdialog')
  fireEvent.click(
    within(secondDialog).getByRole('button', { name: 'Stop workspace' })
  )
  await waitFor(() =>
    expect(mocks.post).toHaveBeenCalledWith(
      `/api/paseo/admin/workspaces/${workspaceID}/stop`,
      undefined,
      expect.objectContaining({ skipErrorHandler: true })
    )
  )
  await waitFor(() => expect(mocks.get).toHaveBeenCalledTimes(2))
})

it('shows the workspace empty state in the shared table layout', async () => {
  mocks.get.mockResolvedValue({
    data: { success: true, data: { workspaces: [] } },
  })
  const client = new QueryClient()
  render(
    <QueryClientProvider client={client}>
      <PaseoWorkspaces />
    </QueryClientProvider>
  )

  expect(
    await screen.findByRole('heading', { name: 'Workspaces' })
  ).toBeTruthy()
  expect(await screen.findByText('No workspaces yet.')).toBeTruthy()
  expect(screen.queryByText('Remaining minutes today')).toBeNull()
})

it('filters the native workspace list by user ID and hides actions for stopped rows', async () => {
  mocks.get.mockResolvedValue({
    data: {
      success: true,
      data: {
        workspaces: [
          { id: 'p-0123456789abcdef01234567', user_id: '10', state: 'ready' },
          {
            id: 'p-fedcba9876543210fedcba98',
            user_id: '901',
            state: 'stopped',
          },
        ],
      },
    },
  })
  const client = new QueryClient()
  render(
    <QueryClientProvider client={client}>
      <PaseoWorkspaces />
    </QueryClientProvider>
  )

  await screen.findByText('p-0123456789abcdef01234567')
  fireEvent.change(screen.getByPlaceholderText('Filter...'), {
    target: { value: '901' },
  })
  await waitFor(() =>
    expect(screen.queryByText('p-0123456789abcdef01234567')).toBeNull()
  )
  const stopped = screen.getByRole('row', {
    name: /p-fedcba9876543210fedcba98/,
  })
  expect(
    within(stopped).queryByRole('button', { name: 'Open menu' })
  ).toBeNull()
})
