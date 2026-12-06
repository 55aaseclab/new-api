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
import { toast } from 'sonner'

import { SettingsSwitchField } from '../components/settings-form-layout'
import { handleServerError } from '@/lib/handle-server-error'

import { useUpdateOption } from '../hooks/use-update-option'

type FinanceSectionProps = {
  enabled: boolean
}

export function FinanceSection(props: FinanceSectionProps) {
  const { t } = useTranslation()
  const updateOption = useUpdateOption()
  const [isEnabled, setIsEnabled] = useState(props.enabled)

  const handleToggleEnabled = async (checked: boolean) => {
    try {
      await updateOption.mutateAsync({
        key: 'console_setting.finance_enabled',
        value: checked,
      })
      setIsEnabled(checked)
      toast.success(t('Setting saved'))
    } catch (error) {
      handleServerError(error, t('Failed to update setting'))
      setIsEnabled(props.enabled)
    }
  }

  return (
    <div className='flex flex-col gap-3'>
      <SettingsSwitchField
        checked={isEnabled}
        onCheckedChange={handleToggleEnabled}
        label={t('Enabled')}
      />
    </div>
  )
}
