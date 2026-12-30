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
import i18next from 'i18next'
import { toast } from 'sonner'

import { handleServerError } from '@/lib/handle-server-error'

import {
  createSub2APIApp,
  createSub2APIPairingCode,
  deleteSub2APIApp,
  getSub2APISettings,
  listSub2APIAppGrants,
  listSub2APIApps,
  listSub2APIMigrations,
  resetSub2APIAppSecret,
  revokeAllSub2APIAppGrants,
  revokeSub2APIGrant,
  toggleSub2APIAppStatus,
  updateSub2APIApp,
  updateSub2APISettings,
  type CreateSub2APIAppPayload,
} from '../api'

export const sub2APIQueryKeys = {
  settings: ['sub2api-oauth', 'settings'] as const,
  apps: ['sub2api-oauth', 'apps'] as const,
  grants: (appId: number) => ['sub2api-oauth', 'grants', appId] as const,
  migrations: ['sub2api-oauth', 'migrations'] as const,
}

export function useSub2APISettings() {
  return useQuery({
    queryKey: sub2APIQueryKeys.settings,
    queryFn: async () => {
      const res = await getSub2APISettings()
      if (!res.success || !res.data) throw res
      return res.data
    },
  })
}

export function useSub2APIApps() {
  return useQuery({
    queryKey: sub2APIQueryKeys.apps,
    queryFn: async () => {
      const res = await listSub2APIApps()
      if (!res.success) throw res
      return res.data ?? []
    },
  })
}

export function useSub2APIMigrations() {
  return useQuery({
    queryKey: sub2APIQueryKeys.migrations,
    queryFn: async () => {
      const res = await listSub2APIMigrations()
      if (!res.success) throw res
      return res.data?.items ?? []
    },
  })
}

export function useSub2APIAppGrants(appId: number | null) {
  return useQuery({
    queryKey: appId
      ? sub2APIQueryKeys.grants(appId)
      : ['sub2api-oauth', 'grants', 'none'],
    queryFn: async () => {
      if (!appId) return []
      const res = await listSub2APIAppGrants(appId)
      if (!res.success) throw res
      return res.data?.items ?? []
    },
    enabled: appId !== null,
  })
}

export function useSaveSub2APISettings() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (issuer: string) => updateSub2APISettings(issuer),
    onSuccess: (res) => {
      if (res.success) {
        toast.success(i18next.t('Sub2API OAuth settings saved'))
        queryClient.invalidateQueries({ queryKey: sub2APIQueryKeys.settings })
      } else {
        handleServerError(res)
      }
    },
    onError: (err) => handleServerError(err),
  })
}

export function useCreateSub2APIApp() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (payload: CreateSub2APIAppPayload) => createSub2APIApp(payload),
    onSuccess: (res) => {
      if (res.success) {
        toast.success(i18next.t('OAuth application created'))
        queryClient.invalidateQueries({ queryKey: sub2APIQueryKeys.apps })
        queryClient.invalidateQueries({ queryKey: sub2APIQueryKeys.settings })
      } else {
        handleServerError(res)
      }
    },
    onError: (err) => handleServerError(err),
  })
}

export function useUpdateSub2APIApp() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (args: {
      id: number
      payload: Omit<
        CreateSub2APIAppPayload,
        'mode' | 'client_id' | 'client_secret'
      >
    }) => updateSub2APIApp(args.id, args.payload),
    onSuccess: (res) => {
      if (res.success) {
        toast.success(
          res.data?.grants_revoked
            ? i18next.t(
                'OAuth application updated; existing grants were revoked'
              )
            : i18next.t('OAuth application updated')
        )
        queryClient.invalidateQueries({ queryKey: sub2APIQueryKeys.apps })
      } else {
        handleServerError(res)
      }
    },
    onError: (err) => handleServerError(err),
  })
}

export function useToggleSub2APIAppStatus() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (args: { id: number; enabled: boolean }) =>
      toggleSub2APIAppStatus(args.id, args.enabled),
    onSuccess: (res) => {
      if (res.success) {
        queryClient.invalidateQueries({ queryKey: sub2APIQueryKeys.apps })
        queryClient.invalidateQueries({ queryKey: sub2APIQueryKeys.settings })
      } else {
        handleServerError(res)
      }
    },
    onError: (err) => handleServerError(err),
  })
}

export function useResetSub2APIAppSecret() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (id: number) => resetSub2APIAppSecret(id),
    onSuccess: (res) => {
      if (res.success) {
        toast.success(
          i18next.t('Client secret reset; existing grants were revoked')
        )
        queryClient.invalidateQueries({ queryKey: sub2APIQueryKeys.apps })
      } else {
        handleServerError(res)
      }
    },
    onError: (err) => handleServerError(err),
  })
}

export function useDeleteSub2APIApp() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (id: number) => deleteSub2APIApp(id),
    onSuccess: (res) => {
      if (res.success) {
        toast.success(i18next.t('OAuth application deleted'))
        queryClient.invalidateQueries({ queryKey: sub2APIQueryKeys.apps })
        queryClient.invalidateQueries({ queryKey: sub2APIQueryKeys.settings })
      } else {
        handleServerError(res)
      }
    },
    onError: (err) => handleServerError(err),
  })
}

export function useCreateSub2APIPairingCode() {
  return useMutation({
    mutationFn: (id: number) => createSub2APIPairingCode(id),
    onSuccess: (res) => {
      if (!res.success) handleServerError(res)
    },
    onError: (err) => handleServerError(err),
  })
}

export function useRevokeSub2APIGrant(appId: number | null) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (grantId: string) => revokeSub2APIGrant(grantId),
    onSuccess: (res) => {
      if (res.success) {
        toast.success(i18next.t('Authorization grant revoked'))
        if (appId !== null) {
          queryClient.invalidateQueries({
            queryKey: sub2APIQueryKeys.grants(appId),
          })
        }
      } else {
        handleServerError(res)
      }
    },
    onError: (err) => handleServerError(err),
  })
}

export function useRevokeAllSub2APIAppGrants() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (appId: number) => revokeAllSub2APIAppGrants(appId),
    onSuccess: (res, appId) => {
      if (res.success) {
        toast.success(i18next.t('All active grants revoked'))
        queryClient.invalidateQueries({
          queryKey: sub2APIQueryKeys.grants(appId),
        })
      } else {
        handleServerError(res)
      }
    },
    onError: (err) => handleServerError(err),
  })
}
