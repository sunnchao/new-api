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
import { type ReactNode, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { StaticDataTable } from '@/components/data-table/static/static-data-table'
import { Dialog } from '@/components/dialog'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { StatusBadge } from '@/components/status-badge'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { toIntlLocale } from '@/i18n/languages'

import {
  useRevokeAllSub2APIAppGrants,
  useRevokeSub2APIGrant,
  useSub2APIAppGrants,
} from '../hooks/use-sub2api-oauth'
import type { Sub2APIGrantView, Sub2APIOAuthApp } from '../types'

export function AppGrantsDialog(props: {
  open: boolean
  onOpenChange: (open: boolean) => void
  app: Sub2APIOAuthApp | null
}) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const formatter = useMemo(
    () =>
      new Intl.DateTimeFormat(locale, {
        dateStyle: 'medium',
        timeStyle: 'short',
      }),
    [locale]
  )
  const appId = props.open && props.app ? props.app.id : null
  const grantsQuery = useSub2APIAppGrants(appId)
  const revokeGrant = useRevokeSub2APIGrant(appId)
  const revokeAll = useRevokeAllSub2APIAppGrants()
  const [revokeTarget, setRevokeTarget] = useState<Sub2APIGrantView | null>(
    null
  )
  const [revokeAllOpen, setRevokeAllOpen] = useState(false)

  const rows = grantsQuery.data ?? []
  const hasActive = rows.some((row) => row.status === 'active')

  function grantStatusLabel(status: Sub2APIGrantView['status']): string {
    if (status === 'active') return t('Active')
    if (status === 'revoked') return t('Revoked')
    return t('Expired')
  }

  let body: ReactNode
  if (grantsQuery.isLoading) {
    body = <LoadingState size='sm' className='min-h-32' />
  } else if (grantsQuery.isError) {
    body = (
      <ErrorState
        title={t('Failed to load authorized users')}
        onRetry={() => void grantsQuery.refetch()}
      />
    )
  } else {
    body = (
      <StaticDataTable
        data={rows}
        getRowKey={(row) => row.grant_id}
        emptyContent={t('No authorization grants recorded yet.')}
        columns={[
          {
            id: 'user',
            header: t('User'),
            cell: (row) => (
              <div className='min-w-0'>
                <div className='truncate font-medium'>{row.username}</div>
                <div className='text-muted-foreground font-mono text-xs'>
                  #{row.user_id}
                </div>
              </div>
            ),
          },
          {
            id: 'category',
            header: t('Category'),
            cell: (row) => (
              <Badge variant='outline'>
                {row.grant_category === 'balance'
                  ? t('Balance')
                  : t('Identity')}
              </Badge>
            ),
          },
          {
            id: 'scopes',
            header: t('Permissions'),
            cell: (row) => (
              <div className='flex flex-wrap gap-1'>
                {row.scopes.map((scope) => (
                  <Badge key={scope} variant='secondary' className='text-xs'>
                    {scope}
                  </Badge>
                ))}
              </div>
            ),
          },
          {
            id: 'status',
            header: t('Status'),
            cell: (row) => (
              <StatusBadge
                label={grantStatusLabel(row.status)}
                variant={row.status === 'active' ? 'success' : 'neutral'}
                copyable={false}
              />
            ),
          },
          {
            id: 'expires',
            header: t('Expires'),
            cell: (row) => formatter.format(new Date(row.expires_at * 1000)),
          },
          {
            id: 'actions',
            header: t('Actions'),
            className: 'text-right',
            cellClassName: 'text-right',
            cell: (row) =>
              row.status === 'active' ? (
                <Button
                  size='sm'
                  variant='ghost'
                  className='text-destructive'
                  onClick={() => setRevokeTarget(row)}
                >
                  {t('Revoke')}
                </Button>
              ) : null,
          },
        ]}
      />
    )
  }

  return (
    <>
      <Dialog
        open={props.open}
        onOpenChange={props.onOpenChange}
        title={t('Authorized users for {{name}}', {
          name: props.app?.name || '',
        })}
        description={t(
          'Identity grants and balance grants are isolated and can be revoked independently.'
        )}
        contentClassName='sm:max-w-4xl'
        footer={
          <div className='flex w-full items-center justify-between gap-2'>
            <Button
              type='button'
              variant='destructive'
              disabled={!hasActive || revokeAll.isPending || !props.app}
              onClick={() => setRevokeAllOpen(true)}
            >
              {t('Revoke all active grants')}
            </Button>
            <Button
              type='button'
              variant='outline'
              onClick={() => props.onOpenChange(false)}
            >
              {t('Close')}
            </Button>
          </div>
        }
      >
        {body}
      </Dialog>

      <ConfirmDialog
        open={revokeTarget !== null}
        onOpenChange={(open) => !open && setRevokeTarget(null)}
        title={t('Revoke grant?')}
        desc={t(
          'This immediately invalidates the selected authorization grant for {{username}}.',
          { username: revokeTarget?.username || '' }
        )}
        confirmText={t('Revoke')}
        destructive
        isLoading={revokeGrant.isPending}
        handleConfirm={async () => {
          if (!revokeTarget) return
          await revokeGrant.mutateAsync(revokeTarget.grant_id)
          setRevokeTarget(null)
        }}
      />

      <ConfirmDialog
        open={revokeAllOpen}
        onOpenChange={setRevokeAllOpen}
        title={t('Revoke all active grants?')}
        desc={t(
          'All users will need to authorize {{name}} again before accessing its features.',
          { name: props.app?.name || '' }
        )}
        confirmText={t('Revoke all active grants')}
        destructive
        isLoading={revokeAll.isPending}
        handleConfirm={async () => {
          if (!props.app) return
          await revokeAll.mutateAsync(props.app.id)
          setRevokeAllOpen(false)
        }}
      />
    </>
  )
}
