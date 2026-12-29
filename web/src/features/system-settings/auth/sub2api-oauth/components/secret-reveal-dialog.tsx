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
import { useTranslation } from 'react-i18next'

import { CopyButton } from '@/components/copy-button'
import { Dialog } from '@/components/dialog'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'

export function SecretRevealDialog(props: {
  open: boolean
  onOpenChange: (open: boolean) => void
  clientId: string
  clientSecret: string
}) {
  const { t } = useTranslation()

  return (
    <Dialog
      open={props.open}
      onOpenChange={props.onOpenChange}
      title={t('Save client credentials now')}
      description={t(
        'This client secret is shown only once. Store it safely or use one-click pairing.'
      )}
      footer={
        <Button type='button' onClick={() => props.onOpenChange(false)}>
          {t('Done')}
        </Button>
      }
    >
      <div className='space-y-4 text-sm'>
        <Alert>
          <AlertDescription>
            {t(
              'After closing this dialog, the plaintext secret cannot be viewed again. You can reset it later if needed.'
            )}
          </AlertDescription>
        </Alert>
        <div className='space-y-1.5'>
          <div className='text-muted-foreground text-xs font-medium'>
            {t('Client ID')}
          </div>
          <div className='bg-muted flex items-center justify-between gap-2 rounded-md px-3 py-2'>
            <code className='font-mono text-xs break-all'>
              {props.clientId}
            </code>
            <CopyButton
              value={props.clientId}
              size='icon'
              className='size-7'
              tooltip={t('Copy Client ID')}
              aria-label={t('Copy Client ID')}
            />
          </div>
        </div>
        <div className='space-y-1.5'>
          <div className='text-muted-foreground text-xs font-medium'>
            {t('Client Secret')}
          </div>
          <div className='bg-muted flex items-center justify-between gap-2 rounded-md px-3 py-2'>
            <code className='font-mono text-xs break-all'>
              {props.clientSecret}
            </code>
            <CopyButton
              value={props.clientSecret}
              size='icon'
              className='size-7'
              tooltip={t('Copy Client Secret')}
              aria-label={t('Copy Client Secret')}
            />
          </div>
        </div>
      </div>
    </Dialog>
  )
}
