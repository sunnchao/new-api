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
import { useMutation, useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { api } from '@/lib/api'

const consentURL = '/api/sso/sub2api/consent'
const consentSchema = z.object({
  username: z.string().min(1),
  client_origin: z.url({ protocol: /^https?$/ }),
  csrf_token: z.string().min(1),
  app_name: z.string().optional(),
  target_origin: z.string().optional(),
  user_id: z.number().optional(),
  display_name: z.string().optional(),
  intent: z
    .enum(['login', 'link', 'balance_read', 'balance_migrate'])
    .optional(),
  grant_category: z.enum(['identity', 'balance']).optional(),
  requested_scopes: z.array(z.string()).optional(),
  existing_granted_scopes: z.array(z.string()).optional(),
  new_scopes: z.array(z.string()).optional(),
  site_name: z.string().optional(),
  site_logo_url: z.string().optional(),
})

type ConsentPreview = z.infer<typeof consentSchema>

function scopeLabelKey(scope: string): string {
  switch (scope) {
    case 'profile':
      return 'Read basic profile (site origin, user ID and username)'
    case 'login':
      return 'Sign in or link this account by site identity'
    case 'balance:read':
      return 'Read your available account balance'
    case 'balance:migrate':
      return 'Migrate confirmed balance amounts from this account'
    default:
      return scope
  }
}

function resolveConsentTitle(
  preview: ConsentPreview,
  t: (key: string, options?: Record<string, string>) => string
): string {
  const appName = preview.app_name || 'Sub2API'
  switch (preview.intent) {
    case 'link':
      return t('Link {{app}} to {{username}}?', {
        app: appName,
        username: preview.username,
      })
    case 'balance_read':
      return t('Allow {{app}} to read {{username}} balance?', {
        app: appName,
        username: preview.username,
      })
    case 'balance_migrate':
      return t('Allow {{app}} to migrate {{username}} balance?', {
        app: appName,
        username: preview.username,
      })
    default:
      return t('Sign in to Sub2API as {{username}}?', {
        username: preview.username,
      })
  }
}

export function Sub2APIConsent(props: { requestID: string }) {
  const { t } = useTranslation()
  const embedded = window.top !== window.self
  const consent = useQuery({
    queryKey: ['sub2api-consent', props.requestID],
    queryFn: async () => {
      const response = await api.get(consentURL, {
        params: { request: props.requestID },
      })
      return consentSchema.parse(response.data)
    },
    enabled: !embedded,
    gcTime: 0,
    retry: false,
    meta: { errorToast: false },
  })
  const decision = useMutation({
    mutationFn: async (action: 'approve' | 'cancel') => {
      const response = await api.post<{ redirect_uri: string }>(
        consentURL,
        {
          request: props.requestID,
          csrf_token: consent.data?.csrf_token,
          action,
        },
        { singleUseAuthorization: true }
      )
      const callback = new URL(response.data.redirect_uri)
      if (callback.origin !== consent.data?.client_origin) {
        throw new Error('Invalid Sub2API callback origin')
      }
      window.location.replace(callback.href)
    },
    retry: false,
    gcTime: 0,
    meta: { errorToast: false },
  })

  if (embedded || consent.isError || decision.isError) {
    return <ErrorState title={t('Start a new sign-in request from Sub2API.')} />
  }
  if (!consent.data) return <LoadingState />

  const preview = consent.data
  const busy = decision.isPending || decision.isSuccess
  const requestedScopes = preview.requested_scopes ?? []
  const existingScopes = new Set(preview.existing_granted_scopes ?? [])
  const hasBalanceMigrate = requestedScopes.includes('balance:migrate')
  const appName = preview.app_name || 'Sub2API'
  const origin = preview.target_origin || preview.client_origin

  return (
    <ConfirmDialog
      open
      title={resolveConsentTitle(preview, t)}
      desc={
        preview.intent
          ? t(
              '{{app}} ({{origin}}) is requesting the permissions below for account {{username}}.',
              { app: appName, origin, username: preview.username }
            )
          : t(
              'For this sign-in, Sub2API ({{origin}}) will receive your New API site address, user ID and username.',
              { origin: preview.client_origin }
            )
      }
      className='wrap-anywhere'
      confirmText={t('Authorize')}
      handleConfirm={() => decision.mutate('approve')}
      onOpenChange={(open) => {
        if (!open && !busy) decision.mutate('cancel')
      }}
      isLoading={busy}
    >
      {requestedScopes.length > 0 ? (
        <div className='space-y-3 text-sm'>
          <div className='space-y-2 rounded-md border p-3'>
            <div className='text-muted-foreground text-xs font-medium'>
              {t('Requested permissions')}
            </div>
            <ul className='space-y-2'>
              {requestedScopes.map((scope) => (
                <li
                  key={scope}
                  className='flex items-start justify-between gap-2'
                >
                  <span>{t(scopeLabelKey(scope))}</span>
                  <Badge variant='outline' className='shrink-0'>
                    {existingScopes.has(scope)
                      ? t('Already granted')
                      : t('New')}
                  </Badge>
                </li>
              ))}
            </ul>
          </div>
          {hasBalanceMigrate ? (
            <Alert variant='destructive'>
              <AlertTitle>{t('Balance migration permission')}</AlertTitle>
              <AlertDescription>
                {t(
                  'Granting this permission allows the app to execute balance deductions only after you confirm each amount on the target site. Ordinary sign-in never grants this permission.'
                )}
              </AlertDescription>
            </Alert>
          ) : null}
        </div>
      ) : null}
    </ConfirmDialog>
  )
}
