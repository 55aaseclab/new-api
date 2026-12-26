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
import { act, render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import { formatTimestampToDate } from '@/lib/format'
import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'

import { PaseoWorkspaces } from '..'
import type { PaseoInstance } from '../use-paseo-instances'

const mocks = vi.hoisted(() => ({ get: vi.fn() }))
vi.mock('@/lib/http-client', () => ({ api: mocks }))

const instancesPath = '/api/paseo/admin/instances'
const offline = {
  name: 'worker-01',
  status: 'offline',
  role: 'worker',
  sync: 'stale',
  cpu_usage_millicores: null,
  cpu_capacity_millicores: 4000,
  memory_used_bytes: null,
  memory_capacity_bytes: null,
  storage_used_bytes: 0,
  storage_capacity_bytes: 20_000_000_000,
  version: null,
  runtime: null,
  started_at: null,
  sampled_at: 1797978600,
  reported_at: 1797980400,
} satisfies PaseoInstance

function renderInventory() {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <PaseoWorkspaces />
    </QueryClientProvider>
  )
}

beforeEach(() => {
  useAuthStore
    .getState()
    .auth.setUser({ id: 1, username: 'admin', role: ROLE.ADMIN })
})

afterEach(() => {
  useAuthStore.getState().auth.reset()
  vi.resetAllMocks()
})

it('loads metrics when an administrator opens the Instances tab and refreshes the active list', async () => {
  const longName = 'control-plane-with-a-long-node-name.internal.example'
  const online = {
    ...offline,
    name: longName,
    status: 'online',
    role: 'master',
    sync: 'partial',
    cpu_usage_millicores: 125,
    memory_used_bytes: 500_000_000,
    memory_capacity_bytes: 4_000_000_000,
    version: 'v1.34.1+k3s1',
    runtime: 'containerd://2.1.4-k3s1',
    started_at: 1797976800,
    sampled_at: null,
  } satisfies PaseoInstance
  const getInstances = vi
    .fn()
    .mockResolvedValueOnce({
      data: { success: true, data: { instances: [online, offline] } },
    })
    .mockResolvedValueOnce({
      data: {
        success: true,
        data: { instances: [{ ...online, sync: 'synced' }] },
      },
    })
  mocks.get.mockImplementation((path: string) =>
    path === instancesPath
      ? getInstances()
      : Promise.resolve({ data: { success: true, data: { workspaces: [] } } })
  )
  renderInventory()
  const user = userEvent.setup()

  await screen.findByText('No workspaces yet.')
  expect(mocks.get).not.toHaveBeenCalledWith(instancesPath, expect.anything())

  screen.getByRole('tab', { name: 'Workspaces' }).focus()
  await user.keyboard('{ArrowRight}{Enter}')

  const scrollArea = await screen.findByRole('region', { name: 'Instances' })
  const table = within(scrollArea).getByRole('table')
  expect(screen.getByRole('tab', { name: 'Instances' })).toHaveAttribute(
    'aria-selected',
    'true'
  )
  expect(scrollArea).toHaveClass('overflow-x-auto')
  expect(scrollArea).toHaveAttribute('tabindex', '0')
  expect(table).toHaveClass('w-max')
  expect(table).toHaveAccessibleDescription(
    /working set.*root filesystem.*kubelet sample.*node heartbeat/
  )
  const onlineRow = within(table).getByRole('row', {
    name: /^control-plane-with-a-long-node-name/,
  })
  const offlineRow = within(table).getByRole('row', { name: /^worker-01/ })
  for (const cell of [
    'Online',
    'Master',
    '125m / 4,000m',
    '500 MB / 4 GB',
    online.version,
    online.runtime,
    formatTimestampToDate(online.started_at),
  ]) {
    expect(within(onlineRow).getByRole('cell', { name: cell })).toBeVisible()
  }
  for (const cell of [
    'Offline',
    'Worker',
    '— / 4,000m',
    '0 B / 20 GB',
    formatTimestampToDate(offline.reported_at),
  ]) {
    expect(within(offlineRow).getByRole('cell', { name: cell })).toBeVisible()
  }
  expect(within(offlineRow).getAllByRole('cell', { name: '—' })).toHaveLength(4)
  expect(
    within(onlineRow).getByRole('cell', {
      name: 'Partially synced Oldest displayed sample —',
    })
  ).toBeVisible()
  expect(
    within(offlineRow).getByRole('cell', {
      name: `Stale Oldest displayed sample ${formatTimestampToDate(offline.sampled_at)}`,
    })
  ).toBeVisible()

  await user.click(screen.getByRole('button', { name: 'Refresh' }))
  expect(await screen.findByRole('cell', { name: /^Synced / })).toBeVisible()
})

it('returns to the workspaces tab with an exact node filter that can be reset', async () => {
  mocks.get.mockImplementation((path: string) =>
    Promise.resolve({
      data: {
        success: true,
        data:
          path === instancesPath
            ? { instances: [offline] }
            : {
                workspaces: [
                  { id: 'workspace-a', state: 'ready', node_name: 'worker-01' },
                  {
                    id: 'workspace-b',
                    state: 'ready',
                    node_name: 'worker-010',
                  },
                ],
              },
      },
    })
  )
  renderInventory()
  const user = userEvent.setup()

  expect(await screen.findByText('workspace-b')).toBeVisible()
  await user.click(screen.getByRole('tab', { name: 'Instances' }))
  await user.click(
    await screen.findByRole('button', { name: 'View workspaces on worker-01' })
  )

  const workspacesTab = screen.getByRole('tab', { name: 'Workspaces' })
  expect(workspacesTab).toHaveAttribute('aria-selected', 'true')
  expect(workspacesTab).toHaveFocus()
  expect(await screen.findByText('workspace-a')).toBeVisible()
  expect(screen.queryByText('workspace-b')).not.toBeInTheDocument()
  expect(screen.getByText('Node Name worker-01')).toBeVisible()

  await user.click(screen.getByRole('button', { name: 'Reset' }))
  expect(await screen.findByText('workspace-b')).toBeVisible()
})

it('keeps workspaces available when the instance endpoint fails and retries to an empty list', async () => {
  const getInstances = vi
    .fn()
    .mockRejectedValueOnce(new Error('endpoint unavailable'))
    .mockResolvedValueOnce({ data: { success: true, data: { instances: [] } } })
  mocks.get.mockImplementation((path: string) =>
    path === instancesPath
      ? getInstances()
      : Promise.resolve({ data: { success: true, data: { workspaces: [] } } })
  )
  renderInventory()
  const user = userEvent.setup()

  await user.click(screen.getByRole('tab', { name: 'Instances' }))
  expect(await screen.findByText('Unable to load instances.')).toBeVisible()
  await user.click(screen.getByRole('button', { name: 'Retry' }))
  expect(await screen.findByText('No Paseo instances found.')).toBeVisible()
  await user.click(screen.getByRole('tab', { name: 'Workspaces' }))
  expect(await screen.findByText('No workspaces yet.')).toBeVisible()
})

it('hides loaded instance data when the user loses administrator access', async () => {
  mocks.get.mockImplementation((path: string) =>
    Promise.resolve({
      data: {
        success: true,
        data:
          path === instancesPath
            ? { instances: [offline] }
            : { workspaces: [] },
      },
    })
  )
  renderInventory()
  const user = userEvent.setup()

  await user.click(screen.getByRole('tab', { name: 'Instances' }))
  expect(await screen.findByText(offline.name)).toBeVisible()
  mocks.get.mockClear()

  act(() =>
    useAuthStore
      .getState()
      .auth.setUser({ id: 1, username: 'user', role: ROLE.USER })
  )

  expect(await screen.findByText('No workspaces yet.')).toBeVisible()
  expect(
    screen.queryByRole('tab', { name: 'Instances' })
  ).not.toBeInTheDocument()
  expect(screen.queryByText(offline.name)).not.toBeInTheDocument()
  expect(mocks.get).not.toHaveBeenCalledWith(instancesPath, expect.anything())
})
