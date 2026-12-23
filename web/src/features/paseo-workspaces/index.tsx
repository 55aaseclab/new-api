import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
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
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { ErrorState } from '@/components/error-state'
import { SectionPageLayout } from '@/components/layout'
import { LoadingState } from '@/components/loading-state'
import { Button } from '@/components/ui/button'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { api } from '@/lib/http-client'

const apiPath = '/api/paseo/admin/workspaces'
const workspaceQueryKey = ['paseo-admin-workspaces']
type WorkspaceState =
  | 'queued'
  | 'starting'
  | 'ready'
  | 'stopping'
  | 'stopped'
  | 'failed'

type Workspace = {
  id: string
  user_id: string
  state: WorkspaceState
  remainingSeconds: number
}

type WorkspaceList = {
  workspaces: Workspace[]
  limits: { maxRunning: number; maxWorkspaces: number }
}

export function PaseoWorkspaces() {
  const { t } = useTranslation()
  const workspaceStates = {
    queued: t('Queued'),
    starting: t('Starting'),
    ready: t('Running'),
    stopping: t('Stopping'),
    stopped: t('Stopped'),
    failed: t('Failed'),
  } satisfies Record<WorkspaceState, string>
  const queryClient = useQueryClient()
  const [selected, setSelected] = useState<Workspace>()
  const inventory = useQuery({
    queryKey: workspaceQueryKey,
    queryFn: async ({ signal }) => {
      const { data } = await api.get<{
        success: boolean
        data?: WorkspaceList
      }>(apiPath, {
        signal,
        skipErrorHandler: true,
      })
      if (!data.success || !data.data) {
        throw new Error(t('Paseo is unavailable.'))
      }
      return data.data
    },
    refetchInterval: 5000,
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
      if (!data.success) throw new Error(t('Unable to stop workspace.'))
    },
    onSuccess: async () => {
      setSelected(undefined)
      await queryClient.invalidateQueries({ queryKey: workspaceQueryKey })
    },
  })
  const opened = inventory.data?.workspaces
  const occupied = opened?.filter(
    ({ state }) =>
      state === 'starting' || state === 'ready' || state === 'stopping'
  ).length

  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>{t('Paseo Workspaces')}</SectionPageLayout.Title>
      <SectionPageLayout.Content>
        {inventory.isPending && <LoadingState />}
        {inventory.isError && (
          <ErrorState
            title={t('Paseo is unavailable.')}
            onRetry={() => void inventory.refetch()}
          />
        )}
        {opened && inventory.data && (
          <div className='space-y-4'>
            <div className='flex flex-wrap items-center justify-between gap-3'>
              <div className='flex flex-wrap gap-x-5 gap-y-1 text-sm'>
                <span>
                  {t('Running slots')}{' '}
                  <strong>
                    {occupied} / {inventory.data.limits.maxRunning}
                  </strong>
                </span>
                <span>
                  {t('Workspace capacity')}{' '}
                  <strong>
                    {opened.length} / {inventory.data.limits.maxWorkspaces}
                  </strong>
                </span>
              </div>
              <Button
                size='sm'
                variant='outline'
                onClick={() => void inventory.refetch()}
              >
                {t('Refresh')}
              </Button>
            </div>
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{t('Workspace ID')}</TableHead>
                  <TableHead>{t('User ID')}</TableHead>
                  <TableHead>{t('Status')}</TableHead>
                  <TableHead>{t('Remaining minutes today')}</TableHead>
                  <TableHead>{t('Actions')}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {opened.length === 0 && (
                  <TableRow>
                    <TableCell colSpan={5}>
                      {t('No Paseo workspaces yet.')}
                    </TableCell>
                  </TableRow>
                )}
                {opened.map((workspace) => (
                  <TableRow key={workspace.id}>
                    <TableCell className='font-mono'>{workspace.id}</TableCell>
                    <TableCell>{workspace.user_id}</TableCell>
                    <TableCell>
                      {workspaceStates[workspace.state] ?? t('Unknown')}
                    </TableCell>
                    <TableCell>
                      {Math.ceil(workspace.remainingSeconds / 60)}
                    </TableCell>
                    <TableCell>
                      {(workspace.state === 'queued' ||
                        workspace.state === 'starting' ||
                        workspace.state === 'ready') && (
                        <Button
                          size='sm'
                          variant='outline'
                          onClick={() => {
                            stop.reset()
                            setSelected(workspace)
                          }}
                        >
                          {t('Stop workspace')}
                        </Button>
                      )}
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </div>
        )}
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
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
