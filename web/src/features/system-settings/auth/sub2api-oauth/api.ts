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
import { api } from '@/lib/api'

import type {
  Sub2APIApiResponse,
  Sub2APIBalanceMigration,
  Sub2APIGrantView,
  Sub2APIOAuthApp,
  Sub2APIOAuthSettings,
  Sub2APIPairingCode,
} from './types'

export async function getSub2APISettings(): Promise<
  Sub2APIApiResponse<Sub2APIOAuthSettings>
> {
  const res = await api.get('/api/sub2api-oauth/settings')
  return res.data
}

export async function updateSub2APISettings(
  issuer: string
): Promise<Sub2APIApiResponse<Sub2APIOAuthSettings>> {
  const res = await api.put('/api/sub2api-oauth/settings', { issuer })
  return res.data
}

export async function listSub2APIApps(): Promise<
  Sub2APIApiResponse<Sub2APIOAuthApp[]>
> {
  const res = await api.get('/api/sub2api-oauth/apps')
  return res.data
}

export interface CreateSub2APIAppPayload {
  mode: 'generate' | 'import' | 'import_legacy_env'
  name?: string
  target_origin?: string
  redirect_uri?: string
  enabled?: boolean
  allow_profile?: boolean
  allow_login_link?: boolean
  allow_balance_read?: boolean
  allow_balance_migrate?: boolean
  client_id?: string
  client_secret?: string
}

export async function createSub2APIApp(
  payload: CreateSub2APIAppPayload
): Promise<
  Sub2APIApiResponse<{ app: Sub2APIOAuthApp; client_secret?: string }>
> {
  const res = await api.post('/api/sub2api-oauth/apps', payload)
  return res.data
}

export async function updateSub2APIApp(
  id: number,
  payload: Omit<CreateSub2APIAppPayload, 'mode' | 'client_id' | 'client_secret'>
): Promise<
  Sub2APIApiResponse<{ app: Sub2APIOAuthApp; grants_revoked: boolean }>
> {
  const res = await api.put(`/api/sub2api-oauth/apps/${id}`, payload)
  return res.data
}

export async function toggleSub2APIAppStatus(
  id: number,
  enabled: boolean
): Promise<Sub2APIApiResponse<Sub2APIOAuthApp>> {
  const res = await api.post(`/api/sub2api-oauth/apps/${id}/status`, {
    enabled,
  })
  return res.data
}

export async function resetSub2APIAppSecret(
  id: number
): Promise<
  Sub2APIApiResponse<{ app: Sub2APIOAuthApp; client_secret: string }>
> {
  const res = await api.post(`/api/sub2api-oauth/apps/${id}/reset-secret`, {})
  return res.data
}

export async function deleteSub2APIApp(
  id: number
): Promise<Sub2APIApiResponse<null>> {
  const res = await api.post(`/api/sub2api-oauth/apps/${id}/delete`)
  return res.data
}

export async function createSub2APIPairingCode(
  id: number
): Promise<Sub2APIApiResponse<Sub2APIPairingCode>> {
  const res = await api.post(`/api/sub2api-oauth/apps/${id}/pairing-code`, {})
  return res.data
}

export async function listSub2APIAppGrants(
  id: number,
  status = ''
): Promise<Sub2APIApiResponse<{ items: Sub2APIGrantView[]; total: number }>> {
  const res = await api.get(`/api/sub2api-oauth/apps/${id}/grants`, {
    params: status ? { status } : undefined,
  })
  return res.data
}

export async function revokeSub2APIGrant(
  grantId: string
): Promise<Sub2APIApiResponse<null>> {
  const res = await api.post(`/api/sub2api-oauth/grants/${grantId}/revoke`)
  return res.data
}

export async function revokeAllSub2APIAppGrants(
  appId: number
): Promise<Sub2APIApiResponse<{ revoked_count: number }>> {
  const res = await api.post(
    `/api/sub2api-oauth/apps/${appId}/grants/revoke-all`
  )
  return res.data
}

export async function listSub2APIMigrations(): Promise<
  Sub2APIApiResponse<{ items: Sub2APIBalanceMigration[]; total: number }>
> {
  const res = await api.get('/api/sub2api-oauth/migrations', {
    params: { p: 1, page_size: 20 },
  })
  return res.data
}

export async function listSelfSub2APIGrants(): Promise<
  Sub2APIApiResponse<Sub2APIGrantView[]>
> {
  const res = await api.get('/api/user/oauth/sub2api/grants')
  return res.data
}

export async function revokeSelfSub2APIGrant(
  grantId: string
): Promise<Sub2APIApiResponse<null>> {
  const res = await api.post(`/api/user/oauth/sub2api/grants/${grantId}/revoke`)
  return res.data
}
