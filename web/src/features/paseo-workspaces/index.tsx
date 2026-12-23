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
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { ColumnDef, ColumnFiltersState } from '@tanstack/react-table'
import { PowerOff } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { ConfirmDialog } from '@/components/confirm-dialog'
import {
  BadgeCell,
  DataTablePage,
  DataTableRowActionMenu,
  TruncatedCell,
  useDataTable,
} from '@/components/data-table'
import { ErrorState } from '@/components/error-state'
import { SectionPageLayout } from '@/components/layout'
import { StatusBadge, type StatusVariant } from '@/components/status-badge'
import { DropdownMenuItem } from '@/components/ui/dropdown-menu'
import { api } from '@/lib/http-client'
import { createServerError } from '@/lib/server-error-message'

const apiPath = '/api/paseo/admin/workspaces'
const workspaceQueryKey = ['paseo-admin-workspaces']

type Workspace = {
  id: string
  user_id: string
  state: 'starting' | 'ready' | 'stopping' | 'stopped' | 'failed'
}

const emptyWorkspaces: Workspace[] = []
const columnFilters: ColumnFiltersState = []

export function PaseoWorkspaces() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [selected, setSelected] = useState<Workspace>()
  const [globalFilter, setGlobalFilter] = useState('')
  const inventory = useQuery({
    queryKey: workspaceQueryKey,
    queryFn: async ({ signal }) => {
      const { data } = await api.get<{
        success: boolean
        data?: { workspaces: Workspace[] }
      }>(apiPath, {
        signal,
        skipErrorHandler: true,
      })
      if (!data.success || !data.data) {
        throw createServerError(data, t('Paseo is unavailable.'))
      }
      return data.data.workspaces
    },
    refetchInterval: 5000,
    meta: { errorToast: false },
  })
  const stop = useMutation({
    mutationFn: async (id: string) => {
      const { data } = await api.post<{ success: boolean }>(
        `${apiPath}/${id}/stop`,
        undefined,
        {
          skipErrorHandler: true,
        }
      )
      if (!data.success) {
        throw createServerError(data, t('Unable to stop workspace.'))
      }
    },
    onSuccess: async () => {
      setSelected(undefined)
      await queryClient.invalidateQueries({ queryKey: workspaceQueryKey })
    },
    meta: { errorToast: false },
  })
  const { reset: resetStop } = stop

  const columns = useMemo<ColumnDef<Workspace, unknown>[]>(() => {
    const statuses = {
      starting: { label: t('Starting'), variant: 'info' },
      ready: { label: t('Running'), variant: 'success' },
      stopping: { label: t('Stopping'), variant: 'warning' },
      stopped: { label: t('Stopped'), variant: 'neutral' },
      failed: { label: t('Failed'), variant: 'danger' },
    } satisfies Record<
      Workspace['state'],
      { label: string; variant: StatusVariant }
    >

    return [
      {
        accessorKey: 'id',
        header: t('Workspace ID'),
        cell: ({ row }) => (
          <TruncatedCell className='font-mono'>{row.original.id}</TruncatedCell>
        ),
        enableHiding: false,
        meta: { mobileTitle: true },
      },
      {
        accessorKey: 'user_id',
        header: t('User ID'),
      },
      {
        accessorKey: 'state',
        header: t('Status'),
        cell: ({ row }) => {
          const status = statuses[row.original.state]
          return (
            <BadgeCell>
              <StatusBadge
                label={status?.label ?? t('Unknown')}
                variant={status?.variant ?? 'neutral'}
                copyable={false}
              />
            </BadgeCell>
          )
        },
        enableGlobalFilter: false,
        meta: { mobileBadge: true },
      },
      {
        id: 'actions',
        header: t('Actions'),
        enableHiding: false,
        cell: ({ row }) => {
          const workspace = row.original
          if (workspace.state !== 'starting' && workspace.state !== 'ready') {
            return null
          }

          return (
            <DataTableRowActionMenu ariaLabel={t('Open menu')}>
              <DropdownMenuItem
                variant='destructive'
                onClick={() => {
                  resetStop()
                  setSelected(workspace)
                }}
              >
                <PowerOff aria-hidden='true' />
                {t('Stop workspace')}
              </DropdownMenuItem>
            </DataTableRowActionMenu>
          )
        },
      },
    ]
  }, [resetStop, t])
  const { table } = useDataTable({
    data: inventory.data ?? emptyWorkspaces,
    columns,
    columnFilters,
    globalFilter,
    onGlobalFilterChange: setGlobalFilter,
    globalFilterFn: 'includesString',
    getRowId: (workspace) => workspace.id,
    enableRowSelection: false,
    enableSorting: false,
  })

  return (
    <>
      <SectionPageLayout fixedContent>
        <SectionPageLayout.Title>{t('Workspaces')}</SectionPageLayout.Title>
        <SectionPageLayout.Content>
          {inventory.isError ? (
            <ErrorState
              title={t('Paseo is unavailable.')}
              onRetry={() => void inventory.refetch()}
            />
          ) : (
            <DataTablePage
              table={table}
              columns={columns}
              isLoading={inventory.isPending}
              isFetching={inventory.isFetching}
              emptyTitle={t('No workspaces yet.')}
              toolbarProps={{ hideViewOptions: true }}
            />
          )}
        </SectionPageLayout.Content>
      </SectionPageLayout>
      <ConfirmDialog
        open={!!selected}
        onOpenChange={(open) => {
          if (!open && !stop.isPending) setSelected(undefined)
        }}
        title={t('Stop workspace')}
        desc={t('Stopping ends current tasks and keeps the workspace files.')}
        confirmText={t('Stop workspace')}
        destructive
        isLoading={stop.isPending}
        handleConfirm={() => {
          if (selected) stop.mutate(selected.id)
        }}
      >
        {selected && <p className='font-mono text-sm'>{selected.id}</p>}
        {stop.isError && (
          <p role='alert' className='text-destructive text-sm'>
            {t('Unable to stop workspace.')}
          </p>
        )}
      </ConfirmDialog>
    </>
  )
}
