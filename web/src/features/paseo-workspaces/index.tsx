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
import type {
  ColumnFiltersState,
  RowSelectionState,
} from '@tanstack/react-table'
import { PowerOff, RefreshCw } from 'lucide-react'
import { useCallback, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { ConfirmDialog } from '@/components/confirm-dialog'
import {
  DataTableBulkActions,
  DataTablePage,
  useDataTable,
} from '@/components/data-table'
import { ErrorState } from '@/components/error-state'
import { SectionPageLayout } from '@/components/layout'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { api } from '@/lib/http-client'
import { ROLE } from '@/lib/roles'
import { createServerError } from '@/lib/server-error-message'
import { useAuthStore } from '@/stores/auth-store'

import { InstanceInventory } from './instance-inventory'
import { usePaseoInstances } from './use-paseo-instances'
import {
  canStopWorkspace,
  useWorkspaceColumns,
  type Workspace,
} from './workspace-columns'
import { WorkspaceTableRows } from './workspace-table-rows'

const workspaceListPath = '/api/paseo/workspaces'
const adminWorkspacePath = '/api/paseo/admin/workspaces'

const emptyWorkspaces: Workspace[] = []
type StopRequest = { ids: string[]; bulk: boolean }

export function PaseoWorkspaces() {
  const user = useAuthStore((state) => state.auth.user)
  if (!user) return null

  return (
    <WorkspaceInventory
      key={`${user.id}:${user.role}`}
      userId={user.id}
      role={user.role}
    />
  )
}

function WorkspaceInventory({
  userId,
  role,
}: {
  userId: number
  role: number
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const canManage = role >= ROLE.ADMIN
  const [activeTab, setActiveTab] = useState('workspaces')
  const workspacesTab = useRef<HTMLButtonElement>(null)
  const showInstances = canManage && activeTab === 'instances'
  const instances = usePaseoInstances(userId, role, showInstances)
  const workspaceQueryKey = ['paseo-workspaces', userId, role]
  const [stopRequest, setStopRequest] = useState<StopRequest>()
  const [globalFilter, setGlobalFilter] = useState('')
  const [columnFilters, setColumnFilters] = useState<ColumnFiltersState>([])
  const [rowSelection, setRowSelection] = useState<RowSelectionState>({})
  const inventory = useQuery({
    queryKey: workspaceQueryKey,
    queryFn: async ({ signal }) => {
      const { data } = await api.get<{
        success: boolean
        data?: { workspaces: Workspace[] }
      }>(workspaceListPath, {
        signal,
        skipErrorHandler: true,
      })
      if (!data.success || !data.data) {
        throw createServerError(data, t('Paseo is unavailable.'))
      }
      return data.data.workspaces
    },
    refetchInterval: showInstances ? false : 5000,
    meta: { errorToast: false },
  })
  const workspaces = inventory.data ?? emptyWorkspaces

  useEffect(() => {
    const stoppable = new Set(
      workspaces.filter(canStopWorkspace).map((workspace) => workspace.id)
    )
    // The scheduler can stop a selected workspace between refreshes.
    setRowSelection((selected) => {
      const active = Object.entries(selected).filter(([id]) =>
        stoppable.has(id)
      )
      return active.length === Object.keys(selected).length
        ? selected
        : Object.fromEntries(active)
    })
  }, [workspaces])

  const stop = useMutation({
    mutationFn: async (request: StopRequest) => {
      const results = await Promise.allSettled(
        request.ids.map(async (id) => {
          const { data } = await api.post<{ success: boolean }>(
            `${adminWorkspacePath}/${id}/stop`,
            undefined,
            { skipErrorHandler: true }
          )
          if (!data.success) {
            throw createServerError(data, t('Unable to stop workspace.'))
          }
        })
      )
      return request.ids.filter(
        (_, index) => results[index].status === 'rejected'
      )
    },
    onSuccess: async (failed, request) => {
      setRowSelection((selected) => {
        const updated = { ...selected }
        for (const id of request.ids) {
          if (!failed.includes(id)) {
            delete updated[id]
          }
        }
        return updated
      })
      setStopRequest(
        failed.length > 0 ? { ...request, ids: failed } : undefined
      )
      await queryClient.invalidateQueries({ queryKey: workspaceQueryKey })
    },
    meta: { errorToast: false },
  })
  const { reset: resetStop } = stop
  const showStopDialog = useCallback(
    (ids: string[], bulk = false) => {
      resetStop()
      setStopRequest({ ids, bulk })
    },
    [resetStop]
  )
  const { columns, statuses } = useWorkspaceColumns(
    inventory.dataUpdatedAt,
    canManage,
    showStopDialog
  )
  const { table } = useDataTable({
    data: workspaces,
    columns,
    columnFilters,
    onColumnFiltersChange: setColumnFilters,
    globalFilter,
    onGlobalFilterChange: setGlobalFilter,
    globalFilterFn: 'includesString',
    getRowId: (workspace) => workspace.id,
    enableRowSelection: (row) => canManage && canStopWorkspace(row.original),
    rowSelection,
    onRowSelectionChange: setRowSelection,
  })
  const stoppableSelection = table
    .getFilteredSelectedRowModel()
    .rows.filter((row) => row.getCanSelect())
    .map((row) => row.id)
  const stopLabel = stopRequest?.bulk
    ? t('Stop selected workspaces')
    : t('Stop workspace')
  const activeInventory = showInstances ? instances : inventory
  const nodeFilter = table.getColumn('node_name')?.getFilterValue()
  const workspaceList = inventory.isError ? (
    <ErrorState
      title={t('Paseo is unavailable.')}
      onRetry={() => void inventory.refetch()}
    />
  ) : (
    <DataTablePage
      table={table}
      columns={columns}
      isLoading={inventory.isPending}
      emptyTitle={t('No workspaces yet.')}
      renderRow={(row, helpers) => (
        <WorkspaceTableRows key={row.id} row={row} helpers={helpers} />
      )}
      toolbarProps={{
        hideViewOptions: true,
        additionalSearch: typeof nodeFilter === 'string' && (
          <Badge variant='outline'>
            {t('Node Name')} {nodeFilter}
          </Badge>
        ),
        filters: [
          {
            columnId: 'state',
            title: t('Status'),
            options: Object.entries(statuses).map(([value, status]) => ({
              value,
              label: status.label,
            })),
          },
        ],
      }}
      hideMobile
      className='min-w-0'
      showPagination={!showInstances}
      bulkActions={
        canManage && (
          <DataTableBulkActions table={table} entityName={t('workspace')}>
            <Button
              size='sm'
              variant='destructive'
              disabled={stoppableSelection.length === 0 || stop.isPending}
              onClick={() => showStopDialog(stoppableSelection, true)}
            >
              <PowerOff aria-hidden='true' />
              {t('Stop selected workspaces')}
            </Button>
          </DataTableBulkActions>
        )
      }
    />
  )

  return (
    <>
      <SectionPageLayout fixedContent>
        <SectionPageLayout.Title>{t('Workspaces')}</SectionPageLayout.Title>
        <SectionPageLayout.Actions>
          <Button
            variant='outline'
            size='sm'
            onClick={() => void activeInventory.refetch()}
            disabled={activeInventory.isFetching}
          >
            <RefreshCw aria-hidden='true' />
            {t('Refresh')}
          </Button>
        </SectionPageLayout.Actions>
        <SectionPageLayout.Content>
          {canManage ? (
            <Tabs
              className='h-full min-w-0'
              value={activeTab}
              onValueChange={setActiveTab}
            >
              <TabsList aria-label={t('Paseo')}>
                <TabsTrigger ref={workspacesTab} value='workspaces'>
                  {t('Workspaces')}
                </TabsTrigger>
                <TabsTrigger value='instances'>{t('Instances')}</TabsTrigger>
              </TabsList>
              <TabsContent value='workspaces' className='min-h-0 min-w-0'>
                {workspaceList}
              </TabsContent>
              <TabsContent
                value='instances'
                className='min-h-0 min-w-0 overflow-y-auto'
                aria-busy={instances.isFetching}
              >
                <InstanceInventory
                  query={instances}
                  onViewWorkspaces={(nodeName) => {
                    setColumnFilters([{ id: 'node_name', value: nodeName }])
                    setGlobalFilter('')
                    table.setPageIndex(0)
                    setActiveTab('workspaces')
                    workspacesTab.current?.focus()
                  }}
                />
              </TabsContent>
            </Tabs>
          ) : (
            workspaceList
          )}
        </SectionPageLayout.Content>
      </SectionPageLayout>
      {canManage && (
        <ConfirmDialog
          open={!!stopRequest}
          onOpenChange={(open) => {
            if (!open && !stop.isPending) setStopRequest(undefined)
          }}
          title={stopLabel}
          desc={t('Stopping ends current tasks and keeps the workspace files.')}
          confirmText={stopLabel}
          destructive
          isLoading={stop.isPending}
          handleConfirm={() => {
            if (stopRequest) stop.mutate(stopRequest)
          }}
        >
          {stopRequest?.bulk ? (
            <p className='text-sm'>
              {t('{{count}} selected', { count: stopRequest.ids.length })}
            </p>
          ) : (
            <p className='font-mono text-sm'>{stopRequest?.ids[0]}</p>
          )}
          {!!stop.data?.length && (
            <p role='alert' className='text-destructive text-sm'>
              {stopRequest?.bulk
                ? t(
                    'Some workspaces could not be stopped. Try again to stop those workspaces.'
                  )
                : t('Unable to stop workspace.')}
            </p>
          )}
        </ConfirmDialog>
      )}
    </>
  )
}
