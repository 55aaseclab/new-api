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
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import { formatTimestampToDate } from '@/lib/format'
import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'

import { PaseoWorkspaces } from '..'

const mocks = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }))

vi.mock('@/lib/http-client', () => ({ api: mocks }))

beforeEach(() => {
  useAuthStore.getState().auth.setUser({
    id: 1,
    username: 'admin',
    role: ROLE.ADMIN,
  })
})

afterEach(() => {
  cleanup()
  useAuthStore.getState().auth.reset()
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
  expect(mocks.get).toHaveBeenCalledWith(
    '/api/paseo/workspaces',
    expect.objectContaining({ skipErrorHandler: true })
  )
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

it('shows the ordinary user a read-only workspace inventory', async () => {
  const workspaceId = 'p-0123456789abcdef01234567'
  useAuthStore.getState().auth.setUser({
    id: 2,
    username: 'alice',
    role: ROLE.USER,
  })
  mocks.get.mockResolvedValue({
    data: {
      success: true,
      data: {
        workspaces: [
          {
            id: workspaceId,
            state: 'ready',
            node_name: 'worker-01',
            pod_ip: '192.0.2.10',
            storage_limit: '5Gi',
            storage_used_bytes: 100_000_000,
            containers: [
              { name: 'paseo', state: 'running', cpu_limit: '500m' },
              { name: 'provider-executor', state: 'running' },
            ],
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

  const row = await screen.findByRole('row', { name: new RegExp(workspaceId) })
  expect(mocks.get).toHaveBeenCalledWith(
    '/api/paseo/workspaces',
    expect.objectContaining({ skipErrorHandler: true })
  )
  expect(client.getQueryData(['paseo-workspaces', 2, ROLE.USER])).toEqual([
    expect.objectContaining({ id: workspaceId }),
  ])
  expect(within(row).getByRole('cell', { name: 'worker-01' })).toBeTruthy()
  expect(within(row).getByRole('cell', { name: '192.0.2.10' })).toBeTruthy()
  expect(
    within(row).getByRole('cell', { name: 'Unavailable / 500m' })
  ).toBeTruthy()
  expect(
    within(row).getByRole('cell', { name: '100 MB / 5Gi' })
  ).toHaveAttribute('rowspan', '2')
  expect(screen.getByRole('row', { name: /Executor container/ })).toBeTruthy()
  expect(screen.queryByRole('columnheader', { name: 'User ID' })).toBeNull()
  expect(screen.queryByRole('columnheader', { name: 'Actions' })).toBeNull()
  expect(screen.queryByRole('tab', { name: 'Instances' })).toBeNull()
  expect(mocks.get).not.toHaveBeenCalledWith(
    '/api/paseo/admin/instances',
    expect.anything()
  )
  expect(screen.queryByRole('checkbox')).toBeNull()
  expect(screen.queryByRole('button', { name: 'Open menu' })).toBeNull()
  expect(
    screen.queryByRole('button', { name: 'Stop selected workspaces' })
  ).toBeNull()
  expect(screen.queryByRole('alertdialog')).toBeNull()
  expect(mocks.post).not.toHaveBeenCalled()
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

it('shows independent container states and only reports shared storage once', async () => {
  const id = 'p-0123456789abcdef01234567'
  const basicContainer = {
    ready: null,
    restart_count: null,
    reason: null,
    last_exit_reason: null,
    started_at: null,
    cpu_limit: null,
    memory_limit: null,
    ephemeral_storage_limit: null,
  }
  mocks.get.mockResolvedValue({
    data: {
      success: true,
      data: {
        workspaces: [
          {
            id,
            user_id: '10',
            state: 'ready',
            node_name: 'worker-01',
            pod_ip: '2001:db8::10',
            storage_limit: '5Gi',
            storage_used_bytes: 100_000_000,
            containers: [
              {
                ...basicContainer,
                name: 'paseo',
                state: 'running',
                ready: true,
                restart_count: 0,
                cpu_usage_millicores: 120,
                cpu_limit: '500m',
                memory_limit: '1Gi',
                memory_used_bytes: 200_000_000,
              },
              {
                ...basicContainer,
                name: 'provider-executor',
                state: 'waiting',
                ready: false,
                restart_count: 3,
                reason: 'CrashLoopBackOff',
                last_exit_reason: 'OOMKilled',
                ephemeral_storage_limit: '1Gi',
              },
            ],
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

  const row = await screen.findByRole('row', { name: new RegExp(id) })
  const executor = await screen.findByRole('row', {
    name: /Executor container/,
  })
  const table = screen.getByRole('table')
  const columns = within(table).getAllByRole('columnheader')
  for (const label of [
    'Node Name',
    'Pod IP',
    'CPU usage / limit',
    'Memory usage / limit',
    'Restart count',
    'Started',
  ]) {
    expect(columns.find((column) => column.textContent === label)).toBeTruthy()
  }
  expect(
    within(table).queryByRole('columnheader', { name: 'Readiness' })
  ).toBeNull()
  expect(
    within(table).queryByRole('columnheader', {
      name: 'Ephemeral storage limit',
    })
  ).toBeNull()
  expect(row).not.toBe(executor)
  for (const name of ['worker-01', '2001:db8::10']) {
    expect(within(row).getByRole('cell', { name })).toHaveAttribute(
      'rowspan',
      '2'
    )
    expect(within(executor).queryByRole('cell', { name })).toBeNull()
  }
  expect(within(row).getByRole('cell', { name: '120m / 500m' })).toBeTruthy()
  expect(within(row).getByRole('cell', { name: '200 MB / 1Gi' })).toBeTruthy()
  expect(
    within(row).getByRole('cell', { name: /Paseo\s*Running/ })
  ).toBeTruthy()
  expect(within(row).getByRole('cell', { name: '0' })).toBeTruthy()
  const storage = within(table).getByRole('cell', { name: '100 MB / 5Gi' })
  expect(storage).toHaveAttribute('rowspan', '2')
  expect(within(row).getByRole('checkbox').closest('td')).toHaveAttribute(
    'rowspan',
    '2'
  )
  expect(within(executor).queryByRole('checkbox')).toBeNull()
  expect(within(executor).getByText('Restarting')).toBeTruthy()
  expect(within(executor).getByText('OOMKilled')).toBeTruthy()
  expect(within(executor).getByText('CrashLoopBackOff')).toBeTruthy()
  expect(within(executor).getByRole('cell', { name: '3' })).toBeTruthy()
  expect(screen.queryByRole('dialog')).toBeNull()
})

it('uses placeholders when pod placement is unavailable or the workspace has stopped', async () => {
  const starting = 'p-0123456789abcdef01234567'
  const stopped = 'p-1123456789abcdef01234567'
  mocks.get.mockResolvedValue({
    data: {
      success: true,
      data: {
        workspaces: [
          { id: starting, user_id: '10', state: 'starting', pod_ip: null },
          {
            id: stopped,
            user_id: '10',
            state: 'stopped',
            node_name: 'worker-01',
            pod_ip: '192.0.2.10',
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

  for (const id of [starting, stopped]) {
    const row = await screen.findByRole('row', { name: new RegExp(id) })
    expect(row.querySelector('[data-column-id="node_name"]')).toHaveTextContent(
      'Unavailable'
    )
    expect(row.querySelector('[data-column-id="pod_ip"]')).toHaveTextContent(
      'Unavailable'
    )
  }
  expect(screen.queryByText('worker-01')).toBeNull()
  expect(screen.queryByText('192.0.2.10')).toBeNull()
})

it('labels cached storage measurements and preserves a measured zero', async () => {
  const cachedID = 'p-0123456789abcdef01234567'
  const liveID = 'p-1123456789abcdef01234567'
  const sampledAt = 1797980400
  mocks.get.mockResolvedValue({
    data: {
      success: true,
      data: {
        workspaces: [
          {
            id: cachedID,
            user_id: '10',
            state: 'stopped',
            storage_limit: '5Gi',
            storage_used_bytes: 0,
            storage_sampled_at: sampledAt,
            containers: [{ name: 'paseo', state: 'stopped' }],
          },
          {
            id: liveID,
            user_id: '11',
            state: 'ready',
            storage_limit: '5Gi',
            storage_used_bytes: 100_000_000,
            containers: [{ name: 'paseo', state: 'running' }],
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

  const cached = await screen.findByRole('row', { name: new RegExp(cachedID) })
  const live = await screen.findByRole('row', { name: new RegExp(liveID) })
  expect(
    within(cached).getByRole('cell', {
      name: `0 B / 5Gi Last measured ${formatTimestampToDate(sampledAt)}`,
    })
  ).toBeTruthy()
  expect(within(live).getByRole('cell', { name: '100 MB / 5Gi' })).toBeTruthy()
  expect(within(live).queryByText(/Last measured/)).toBeNull()
})

it('labels missing and empty container observations without assuming that a container has stopped', async () => {
  mocks.get.mockResolvedValue({
    data: {
      success: true,
      data: {
        workspaces: [
          { id: 'p-0123456789abcdef01234567', user_id: '10', state: 'ready' },
          {
            id: 'p-1123456789abcdef01234567',
            user_id: '11',
            state: 'ready',
            containers: [],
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
  expect(
    await screen.findAllByText('Container status unavailable')
  ).toHaveLength(2)
  expect(screen.queryByRole('button', { name: 'Container details' })).toBeNull()
})

it('keeps the resource columns in a table on a narrow screen', async () => {
  const matchMedia = window.matchMedia
  vi.spyOn(window, 'matchMedia').mockImplementation((query) => {
    const result = matchMedia(query)
    return query === '(max-width: 640px)'
      ? { ...result, matches: true }
      : result
  })
  mocks.get.mockResolvedValue({
    data: {
      success: true,
      data: {
        workspaces: [
          {
            id: 'p-0123456789abcdef01234567',
            user_id: '10',
            state: 'stopped',
            storage_limit: '5Gi',
            containers: [
              { name: 'paseo', state: 'stopped' },
              { name: 'provider-executor', state: 'stopped' },
            ],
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

  await screen.findByRole('row', { name: /Executor container/ })
  const table = screen.getByRole('table')
  expect(
    within(table).getByRole('columnheader', { name: 'CPU usage / limit' })
  ).toBeTruthy()
  expect(
    within(table).getByRole('cell', { name: 'Unavailable / 5Gi' })
  ).toBeTruthy()
  expect(screen.queryByRole('dialog')).toBeNull()
})
