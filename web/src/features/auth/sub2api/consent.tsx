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
import { api } from '@/lib/api'

const consentURL = '/api/sso/sub2api/consent'
const consentSchema = z.object({
  username: z.string().min(1),
  client_origin: z.url({ protocol: /^https?$/ }),
  csrf_token: z.string().min(1),
})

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

  const busy = decision.isPending || decision.isSuccess
  return (
    <ConfirmDialog
      open
      title={t('Sign in to Sub2API as {{username}}?', {
        username: consent.data.username,
      })}
      desc={t(
        'For this sign-in, Sub2API ({{origin}}) will receive your New API site address, user ID and username.',
        { origin: consent.data.client_origin }
      )}
      className='wrap-anywhere'
      confirmText={t('Authorize')}
      handleConfirm={() => decision.mutate('approve')}
      onOpenChange={(open) => {
        if (!open && !busy) decision.mutate('cancel')
      }}
      isLoading={busy}
    />
  )
}
