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
import { ShieldCheck } from 'lucide-react'
import { type ReactNode, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { EmptyState } from '@/components/empty-state'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import {
  listSelfSub2APIGrants,
  revokeSelfSub2APIGrant,
} from '@/features/system-settings/auth/sub2api-oauth/api'
import type { Sub2APIGrantView } from '@/features/system-settings/auth/sub2api-oauth/types'
import { toIntlLocale } from '@/i18n/languages'
import { handleServerError } from '@/lib/handle-server-error'

const SELF_GRANTS_KEY = ['self-sub2api-grants'] as const

export function Sub2APIGrantsCard() {
  const { t, i18n } = useTranslation()
  const queryClient = useQueryClient()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const formatter = useMemo(
    () =>
      new Intl.DateTimeFormat(locale, {
        dateStyle: 'medium',
        timeStyle: 'short',
      }),
    [locale]
  )
  const [revokeTarget, setRevokeTarget] = useState<Sub2APIGrantView | null>(
    null
  )

  const grantsQuery = useQuery({
    queryKey: SELF_GRANTS_KEY,
    queryFn: async () => {
      const res = await listSelfSub2APIGrants()
      if (!res.success) throw res
      return res.data ?? []
    },
  })

  const revokeMutation = useMutation({
    mutationFn: (grantId: string) => revokeSelfSub2APIGrant(grantId),
    onSuccess: (res) => {
      if (res.success) {
        toast.success(t('Authorization grant revoked'))
        queryClient.invalidateQueries({ queryKey: SELF_GRANTS_KEY })
      } else {
        handleServerError(res)
      }
    },
    onError: (err) => handleServerError(err),
  })

  const grants = grantsQuery.data ?? []
  let content: ReactNode
  if (grantsQuery.isPending) {
    content = <LoadingState size='sm' className='min-h-24' />
  } else if (grantsQuery.isError) {
    content = (
      <ErrorState
        className='min-h-32'
        title={t('Failed to load authorized Sub2API apps')}
        onRetry={() => void grantsQuery.refetch()}
      />
    )
  } else if (grants.length === 0) {
    content = (
      <EmptyState
        title={t('No active Sub2API authorizations')}
        className='min-h-24'
      />
    )
  } else {
    content = (
      <ul className='space-y-3'>
        {grants.map((grant) => (
          <li
            key={grant.grant_id}
            className='flex flex-col gap-3 rounded-lg border p-3 sm:flex-row sm:items-center sm:justify-between'
          >
            <div className='min-w-0 space-y-1'>
              <div className='flex flex-wrap items-center gap-2'>
                <span className='font-medium'>{grant.app_name}</span>
                <Badge variant='outline'>
                  {grant.grant_category === 'balance'
                    ? t('Balance')
                    : t('Identity')}
                </Badge>
              </div>
              <div className='text-muted-foreground truncate text-xs'>
                {grant.target_origin}
              </div>
              <div className='flex flex-wrap gap-1'>
                {grant.scopes.map((scope) => (
                  <Badge key={scope} variant='secondary' className='text-xs'>
                    {scope}
                  </Badge>
                ))}
              </div>
              <div className='text-muted-foreground text-xs'>
                {t('Expires at {{time}}', {
                  time: formatter.format(new Date(grant.expires_at * 1000)),
                })}
              </div>
            </div>
            <Button
              size='sm'
              variant='outline'
              className='text-destructive shrink-0'
              onClick={() => setRevokeTarget(grant)}
            >
              {t('Revoke')}
            </Button>
          </li>
        ))}
      </ul>
    )
  }

  return (
    <>
      <Card>
        <CardHeader>
          <div className='flex items-center gap-2'>
            <ShieldCheck className='size-4' aria-hidden='true' />
            <CardTitle>{t('Authorized Sub2API Apps')}</CardTitle>
          </div>
          <CardDescription>
            {t(
              'Review and revoke external Sub2API identity and balance authorizations.'
            )}
          </CardDescription>
        </CardHeader>
        <CardContent>{content}</CardContent>
      </Card>

      <ConfirmDialog
        open={revokeTarget !== null}
        onOpenChange={(open) => !open && setRevokeTarget(null)}
        title={t('Revoke authorization?')}
        desc={t(
          '{{name}} will lose access to this {{category}} authorization immediately.',
          {
            name: revokeTarget?.app_name || '',
            category:
              revokeTarget?.grant_category === 'balance'
                ? t('Balance')
                : t('Identity'),
          }
        )}
        confirmText={t('Revoke')}
        destructive
        isLoading={revokeMutation.isPending}
        handleConfirm={async () => {
          if (!revokeTarget) return
          await revokeMutation.mutateAsync(revokeTarget.grant_id)
          setRevokeTarget(null)
        }}
      />
    </>
  )
}
