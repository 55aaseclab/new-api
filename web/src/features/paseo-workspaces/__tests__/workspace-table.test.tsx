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

it('sorts by numeric running duration and keeps previously stopped rows without a duration', async () => {
  const now = Math.floor(Date.now() / 1000)
  const recent = 'p-0123456789abcdef01234567'
  const older = 'p-1123456789abcdef01234567'
  const stopped = 'p-2123456789abcdef01234567'
  mocks.get.mockResolvedValue({
    data: {
      success: true,
      data: {
        workspaces: [
          {
            id: recent,
            user_id: '10',
            state: 'ready',
            started_at: now - 180,
            last_active_at: now - 10,
          },
          { id: older, user_id: '20', state: 'ready', started_at: now - 3600 },
          {
            id: stopped,
            user_id: '30',
            state: 'stopped',
            started_at: now - 7200,
          },
        ],
      },
    },
  })
  render(
    <QueryClientProvider client={new QueryClient()}>
      <PaseoWorkspaces />
    </QueryClientProvider>
  )

  const recentRow = await screen.findByRole('row', { name: new RegExp(recent) })
  expect(within(recentRow).getByText(/3 min/)).toBeTruthy()
  expect(within(recentRow).getByText(/seconds ago/)).toBeTruthy()
  const stoppedRow = screen.getByRole('row', { name: new RegExp(stopped) })
  expect(within(stoppedRow).getAllByText('—')).toHaveLength(2)
  expect(within(stoppedRow).getByRole('checkbox')).toHaveAttribute(
    'aria-disabled',
    'true'
  )
  fireEvent.click(screen.getByRole('button', { name: 'Running time' }))
  fireEvent.click(await screen.findByRole('menuitem', { name: 'Desc' }))
  await waitFor(() => {
    expect(screen.getAllByRole('row')[1]).toHaveTextContent(older)
    expect(screen.getAllByRole('row')[2]).toHaveTextContent(recent)
    expect(screen.getAllByRole('row')[3]).toHaveTextContent(stopped)
  })
})

it('confirms bulk stop and retries only failed workspaces', async () => {
  const first = 'p-0123456789abcdef01234567'
  const second = 'p-1123456789abcdef01234567'
  const third = 'p-2123456789abcdef01234567'
  mocks.get.mockResolvedValue({
    data: {
      success: true,
      data: {
        workspaces: [
          { id: first, user_id: '10', state: 'ready' },
          { id: second, user_id: '20', state: 'starting' },
          { id: third, user_id: '30', state: 'stopped' },
        ],
      },
    },
  })
  mocks.post
    .mockResolvedValueOnce({ data: { success: true } })
    .mockRejectedValueOnce(new Error('workspace stop failed'))
    .mockResolvedValueOnce({ data: { success: true } })
  render(
    <QueryClientProvider client={new QueryClient()}>
      <PaseoWorkspaces />
    </QueryClientProvider>
  )
  await screen.findByText(first)
  fireEvent.click(screen.getByRole('checkbox', { name: 'Select all' }))
  fireEvent.click(
    await screen.findByRole('button', { name: 'Stop selected workspaces' })
  )
  expect(mocks.post).not.toHaveBeenCalled()
  const dialog = await screen.findByRole('alertdialog')
  expect(dialog).toHaveTextContent('2 selected')
  fireEvent.click(
    within(dialog).getByRole('button', { name: 'Stop selected workspaces' })
  )
  expect(await screen.findByRole('alert')).toHaveTextContent(
    'Some workspaces could not be stopped.'
  )
  expect(dialog).toHaveTextContent('1 selected')
  expect(mocks.post.mock.calls.map(([path]) => path)).toEqual([
    `/api/paseo/admin/workspaces/${first}/stop`,
    `/api/paseo/admin/workspaces/${second}/stop`,
  ])
  fireEvent.click(
    within(dialog).getByRole('button', { name: 'Stop selected workspaces' })
  )
  await waitFor(() => expect(screen.queryByRole('alertdialog')).toBeNull())
  expect(mocks.post.mock.calls.map(([path]) => path)).toEqual([
    `/api/paseo/admin/workspaces/${first}/stop`,
    `/api/paseo/admin/workspaces/${second}/stop`,
    `/api/paseo/admin/workspaces/${second}/stop`,
  ])
})

it('clears selection when refresh reports a selected workspace has stopped', async () => {
  const id = 'p-0123456789abcdef01234567'
  mocks.get
    .mockResolvedValueOnce({
      data: {
        success: true,
        data: { workspaces: [{ id, user_id: '10', state: 'ready' }] },
      },
    })
    .mockResolvedValueOnce({
      data: {
        success: true,
        data: { workspaces: [{ id, user_id: '10', state: 'stopped' }] },
      },
    })
  render(
    <QueryClientProvider client={new QueryClient()}>
      <PaseoWorkspaces />
    </QueryClientProvider>
  )

  const row = await screen.findByRole('row', { name: new RegExp(id) })
  fireEvent.click(within(row).getByRole('checkbox'))
  expect(
    await screen.findByRole('button', { name: 'Stop selected workspaces' })
  ).toBeEnabled()
  fireEvent.click(screen.getByRole('button', { name: 'Refresh' }))
  expect(await within(row).findByText('Stopped')).toBeTruthy()
  expect(within(row).getByRole('checkbox')).not.toBeChecked()
  expect(
    screen.queryByRole('button', { name: 'Stop selected workspaces' })
  ).toBeNull()
})
