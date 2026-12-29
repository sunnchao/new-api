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
import { z } from 'zod'

export interface Sub2APIOAuthSettings {
  issuer: string
  configured: boolean
  using_legacy_env: boolean
  legacy_env_detected: boolean
  legacy_env_issuer?: string
  legacy_env_client_id?: string
  legacy_env_redirect_uri?: string
  site_name: string
  logo_raw: string
  logo_url: string
  server_address: string
  quota_per_unit_decimal: string
}

export interface Sub2APIOAuthApp {
  id: number
  name: string
  client_id: string
  client_secret_hint: string
  target_origin: string
  redirect_uri: string
  enabled: boolean
  allow_profile: boolean
  allow_login_link: boolean
  allow_balance_read: boolean
  allow_balance_migrate: boolean
  config_version: number
  secret_version: number
  imported_from_env: boolean
  created_by: number
  created_at: number
  updated_at: number
}

export interface Sub2APIPairingCode {
  pairing_code: string
  expires_at: number
  issuer: string
  app_id: number
  app_name: string
  target_origin: string
  redirect_uri: string
}

export interface Sub2APIGrantView {
  grant_id: string
  app_id: number
  app_name: string
  target_origin: string
  user_id: number
  username: string
  display_name: string
  grant_category: 'identity' | 'balance'
  token_hint: string
  scopes: string[]
  last_intent: string
  status: 'active' | 'revoked' | 'expired'
  expires_at: number
  last_used_at: number
  revoked_at: number
  revoked_reason?: string
  created_at: number
}

export interface Sub2APIBalanceMigration {
  id: number
  migration_id: string
  app_id: number
  idempotency_key: string
  client_id: string
  app_name: string
  iss: string
  target_origin: string
  user_id: number
  preferred_username: string
  grant_id: string
  amount_quota: number
  quota_per_unit_decimal: string
  amount_usd: string
  balance_before_quota: number
  balance_after_quota: number
  target_account_id: string
  target_account_username: string
  note: string
  status: string
  confirmed_at: number
  created_at: number
  completed_at: number
}

export interface Sub2APIApiResponse<T> {
  success: boolean
  message: string
  data?: T
}

export const sub2APIAppFormSchema = z
  .object({
    mode: z.enum(['generate', 'import']),
    name: z.string().trim().min(1, 'Name is required').max(128),
    target_origin: z.url({ protocol: /^https?$/ }),
    redirect_uri: z.url({ protocol: /^https?$/ }),
    enabled: z.boolean(),
    allow_profile: z.boolean(),
    allow_login_link: z.boolean(),
    allow_balance_read: z.boolean(),
    allow_balance_migrate: z.boolean(),
    client_id: z.string().max(256).optional(),
    client_secret: z.string().max(512).optional(),
  })
  .superRefine((values, ctx) => {
    if (values.allow_balance_migrate && !values.allow_balance_read) {
      ctx.addIssue({
        code: 'custom',
        path: ['allow_balance_read'],
        message: 'Balance read is required when balance migration is enabled',
      })
    }
    if (values.mode === 'import') {
      if (!values.client_id?.trim()) {
        ctx.addIssue({
          code: 'custom',
          path: ['client_id'],
          message: 'Client ID is required',
        })
      }
      if (!values.client_secret?.trim()) {
        ctx.addIssue({
          code: 'custom',
          path: ['client_secret'],
          message: 'Client Secret is required',
        })
      }
    }
  })

export type Sub2APIAppFormValues = z.infer<typeof sub2APIAppFormSchema>
