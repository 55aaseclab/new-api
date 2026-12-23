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
import { flexRender, type Row } from '@tanstack/react-table'
import { useTranslation } from 'react-i18next'

import type { DataTableRenderRowHelpers } from '@/components/data-table'
import { TableCell, TableRow } from '@/components/ui/table'
import { toIntlLocale } from '@/i18n/languages'

import type { Workspace } from './workspace-columns'
import { workspaceContainerMetrics } from './workspace-container-metrics'
import { WorkspaceContainerName } from './workspace-containers'

export function WorkspaceTableRows(props: {
  row: Row<Workspace>
  helpers: DataTableRenderRowHelpers
}) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const metrics = new Map(
    workspaceContainerMetrics(t, locale).map(({ id, value }) => [id, value])
  )
  const containers = props.row.original.containers
  const rows = containers?.length ? containers : [undefined]
  const cells = props.row.getVisibleCells()

  return rows.map((container, index) => (
    <TableRow
      key={container?.name ?? props.row.id}
      data-state={props.row.getIsSelected() ? 'selected' : undefined}
    >
      {cells.map((cell) => {
        const columnId = cell.column.id
        const metric = metrics.get(columnId)
        const isContainer = columnId === 'containers'
        const shared = !metric && !isContainer
        if (shared && index > 0) return null

        let content
        if (shared) {
          content = flexRender(cell.column.columnDef.cell, cell.getContext())
        } else if (isContainer) {
          content = container ? (
            <WorkspaceContainerName container={container} />
          ) : (
            <span className='text-muted-foreground'>
              {t('Container status unavailable')}
            </span>
          )
        } else {
          content = (container && metric?.(container)) ?? t('Unavailable')
        }
        return (
          <TableCell
            key={cell.id}
            data-column-id={columnId}
            rowSpan={shared && rows.length > 1 ? rows.length : undefined}
            className={props.helpers.getCellClassName(columnId)}
          >
            {content}
          </TableCell>
        )
      })}
    </TableRow>
  ))
}
