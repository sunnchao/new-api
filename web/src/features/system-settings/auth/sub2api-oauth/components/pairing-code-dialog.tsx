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
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

import { CopyButton } from '@/components/copy-button'
import { Dialog } from '@/components/dialog'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { toIntlLocale } from '@/i18n/languages'

import type { Sub2APIPairingCode } from '../types'

export function PairingCodeDialog(props: {
  open: boolean
  onOpenChange: (open: boolean) => void
  pairing: Sub2APIPairingCode | null
}) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const formatter = useMemo(
    () =>
      new Intl.DateTimeFormat(locale, {
        dateStyle: 'medium',
        timeStyle: 'medium',
      }),
    [locale]
  )

  return (
    <Dialog
      open={props.open}
      onOpenChange={props.onOpenChange}
      title={t('One-click pairing code')}
      description={t(
        'Enter this site origin and pairing code on Sub2API within 5 minutes. It can only be used once.'
      )}
      footer={
        <Button type='button' onClick={() => props.onOpenChange(false)}>
          {t('Done')}
        </Button>
      }
    >
      {props.pairing ? (
        <div className='space-y-4 text-sm'>
          <Alert>
            <AlertDescription>
              {t('Expires at {{time}}', {
                time: formatter.format(
                  new Date(props.pairing.expires_at * 1000)
                ),
              })}
            </AlertDescription>
          </Alert>
          <div className='space-y-1.5'>
            <div className='text-muted-foreground text-xs font-medium'>
              {t('Public issuer origin')}
            </div>
            <div className='bg-muted flex items-center justify-between gap-2 rounded-md px-3 py-2'>
              <code className='font-mono text-xs break-all'>
                {props.pairing.issuer}
              </code>
              <CopyButton
                value={props.pairing.issuer}
                size='icon'
                className='size-7'
                tooltip={t('Copy issuer origin')}
                aria-label={t('Copy issuer origin')}
              />
            </div>
          </div>
          <div className='space-y-1.5'>
            <div className='text-muted-foreground text-xs font-medium'>
              {t('Pairing code')}
            </div>
            <div className='bg-muted flex items-center justify-between gap-2 rounded-md px-3 py-2'>
              <code className='font-mono text-xs break-all'>
                {props.pairing.pairing_code}
              </code>
              <CopyButton
                value={props.pairing.pairing_code}
                size='icon'
                className='size-7'
                tooltip={t('Copy pairing code')}
                aria-label={t('Copy pairing code')}
              />
            </div>
          </div>
          <div className='text-muted-foreground space-y-1 text-xs'>
            <div>
              {t('Target site origin')}: {props.pairing.target_origin}
            </div>
            <div className='break-all'>
              {t('Exact callback URI')}: {props.pairing.redirect_uri}
            </div>
          </div>
        </div>
      ) : null}
    </Dialog>
  )
}
