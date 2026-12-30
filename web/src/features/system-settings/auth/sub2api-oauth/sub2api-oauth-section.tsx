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
import { KeyRound, Plus, QrCode, Users } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { StaticDataTable } from '@/components/data-table/static/static-data-table'
import { StaticRowActions } from '@/components/data-table/static/static-row-actions'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { StatusBadge } from '@/components/status-badge'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { toIntlLocale } from '@/i18n/languages'
import { formatNumber } from '@/lib/format'

import { SettingsSection } from '../../components/settings-section'
import { Sub2APIAppFormDialog } from './components/app-form-dialog'
import { AppGrantsDialog } from './components/app-grants-dialog'
import { PairingCodeDialog } from './components/pairing-code-dialog'
import { SecretRevealDialog } from './components/secret-reveal-dialog'
import {
  useCreateSub2APIApp,
  useCreateSub2APIPairingCode,
  useDeleteSub2APIApp,
  useResetSub2APIAppSecret,
  useSaveSub2APISettings,
  useSub2APIApps,
  useSub2APIMigrations,
  useSub2APISettings,
  useToggleSub2APIAppStatus,
} from './hooks/use-sub2api-oauth'
import type { Sub2APIOAuthApp, Sub2APIPairingCode } from './types'

export function Sub2APIOAuthSection(props: { serverAddress: string }) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const timeFormatter = useMemo(
    () =>
      new Intl.DateTimeFormat(locale, {
        dateStyle: 'medium',
        timeStyle: 'short',
      }),
    [locale]
  )

  const settingsQuery = useSub2APISettings()
  const appsQuery = useSub2APIApps()
  const migrationsQuery = useSub2APIMigrations()
  const saveSettings = useSaveSub2APISettings()
  const createApp = useCreateSub2APIApp()
  const toggleStatus = useToggleSub2APIAppStatus()
  const resetSecret = useResetSub2APIAppSecret()
  const deleteApp = useDeleteSub2APIApp()
  const createPairing = useCreateSub2APIPairingCode()

  const [issuerDraft, setIssuerDraft] = useState<string | null>(null)
  const [formOpen, setFormOpen] = useState(false)
  const [editingApp, setEditingApp] = useState<Sub2APIOAuthApp | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<Sub2APIOAuthApp | null>(null)
  const [resetTarget, setResetTarget] = useState<Sub2APIOAuthApp | null>(null)
  const [grantsApp, setGrantsApp] = useState<Sub2APIOAuthApp | null>(null)
  const [revealedSecret, setRevealedSecret] = useState<{
    clientId: string
    clientSecret: string
  } | null>(null)
  const [pairing, setPairing] = useState<Sub2APIPairingCode | null>(null)

  const issuerInput = issuerDraft ?? settingsQuery.data?.issuer ?? ''

  if (settingsQuery.isLoading || appsQuery.isLoading) {
    return (
      <SettingsSection title={t('Sub2API OAuth Apps')}>
        <LoadingState size='sm' className='min-h-40' />
      </SettingsSection>
    )
  }
  if (settingsQuery.isError || appsQuery.isError || !settingsQuery.data) {
    return (
      <SettingsSection title={t('Sub2API OAuth Apps')}>
        <ErrorState
          title={t('Failed to load Sub2API OAuth configuration')}
          onRetry={() => {
            void settingsQuery.refetch()
            void appsQuery.refetch()
          }}
        />
      </SettingsSection>
    )
  }

  const settings = settingsQuery.data
  const apps = appsQuery.data ?? []
  const migrations = migrationsQuery.data ?? []

  const handleImportLegacy = async () => {
    await createApp.mutateAsync({
      mode: 'import_legacy_env',
      enabled: true,
      allow_profile: true,
      allow_login_link: true,
      allow_balance_read: false,
      allow_balance_migrate: false,
    })
  }

  const handleCreatePairing = async (app: Sub2APIOAuthApp) => {
    const res = await createPairing.mutateAsync(app.id)
    if (res.success && res.data) {
      setPairing(res.data)
    }
  }

  return (
    <SettingsSection title={t('Sub2API OAuth Apps')}>
      <Card>
        <CardHeader>
          <div className='flex items-center justify-between gap-3'>
            <div className='min-w-0'>
              <CardTitle>{t('Provider settings')}</CardTitle>
              <CardDescription>
                {t(
                  'Configure the public issuer origin used for Sub2API OAuth pairing, identity binding, and balance migration.'
                )}
              </CardDescription>
            </div>
            {settings.logo_url ? (
              <img
                src={settings.logo_url}
                alt={settings.site_name || t('Logo')}
                className='size-10 shrink-0 rounded-md border object-cover'
              />
            ) : null}
          </div>
        </CardHeader>
        <CardContent className='space-y-4'>
          <div className='flex flex-col gap-2 sm:flex-row sm:items-end'>
            <div className='min-w-0 flex-1 space-y-1.5'>
              <Label htmlFor='sub2api-issuer'>
                {t('Public issuer origin')}
              </Label>
              <Input
                id='sub2api-issuer'
                value={issuerInput}
                onChange={(event) => setIssuerDraft(event.target.value)}
                placeholder='https://api.example.com'
              />
            </div>
            {props.serverAddress && !issuerInput ? (
              <Button
                type='button'
                variant='outline'
                onClick={() => setIssuerDraft(props.serverAddress)}
              >
                {t('Use Site URL')}
              </Button>
            ) : null}
            <Button
              type='button'
              disabled={saveSettings.isPending}
              onClick={() =>
                saveSettings.mutate(issuerInput.trim(), {
                  onSuccess: (res) => {
                    if (res.success) setIssuerDraft(null)
                  },
                })
              }
            >
              {t('Save')}
            </Button>
          </div>
          <div className='text-muted-foreground flex flex-wrap items-center gap-x-4 gap-y-1 text-xs'>
            <span>
              {t('Quota per USD')}:{' '}
              <code>{settings.quota_per_unit_decimal}</code>
            </span>
            <span>
              {t('Site Logo URL')}:{' '}
              <code className='break-all'>{settings.logo_url}</code>
            </span>
          </div>
          {settings.legacy_env_detected && !settings.configured ? (
            <Alert>
              <AlertTitle>{t('Legacy environment SSO detected')}</AlertTitle>
              <AlertDescription className='flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between'>
                <span>
                  {t(
                    'Legacy client {{clientId}} is currently active from environment variables. Import it into the database or save settings to manage apps here.',
                    { clientId: settings.legacy_env_client_id || '' }
                  )}
                </span>
                <div className='flex shrink-0 gap-2'>
                  <Button
                    size='sm'
                    variant='outline'
                    onClick={handleImportLegacy}
                    disabled={createApp.isPending}
                  >
                    {t('Import from environment')}
                  </Button>
                  <Button
                    size='sm'
                    variant='ghost'
                    onClick={() =>
                      saveSettings.mutate(issuerInput.trim(), {
                        onSuccess: (res) => {
                          if (res.success) setIssuerDraft(null)
                        },
                      })
                    }
                    disabled={saveSettings.isPending}
                  >
                    {t('Disable legacy fallback')}
                  </Button>
                </div>
              </AlertDescription>
            </Alert>
          ) : null}
        </CardContent>
      </Card>

      <div className='flex items-center justify-between gap-2'>
        <p className='text-muted-foreground text-sm'>
          {t(
            'Manage authorized Sub2API applications, pairing codes, and permissions.'
          )}
        </p>
        <Button
          size='sm'
          onClick={() => {
            setEditingApp(null)
            setFormOpen(true)
          }}
        >
          <Plus className='mr-1.5 h-4 w-4' />
          {t('Add App')}
        </Button>
      </div>

      <StaticDataTable
        data={apps}
        getRowKey={(app) => app.id}
        emptyContent={t('No Sub2API OAuth applications configured yet.')}
        columns={[
          {
            id: 'name',
            header: t('Application'),
            cell: (app) => (
              <div className='min-w-0'>
                <div className='truncate font-medium'>{app.name}</div>
                <div className='text-muted-foreground truncate font-mono text-xs'>
                  {app.client_id}
                </div>
                <div className='text-muted-foreground font-mono text-xs'>
                  {app.client_secret_hint}
                </div>
              </div>
            ),
          },
          {
            id: 'target',
            header: t('Target & Callback'),
            cell: (app) => (
              <div className='max-w-xs min-w-0 space-y-0.5 text-xs'>
                <div className='truncate font-medium'>{app.target_origin}</div>
                <div className='text-muted-foreground truncate font-mono'>
                  {app.redirect_uri}
                </div>
              </div>
            ),
          },
          {
            id: 'permissions',
            header: t('Permissions'),
            cell: (app) => (
              <div className='flex flex-wrap gap-1'>
                {app.allow_profile ? (
                  <Badge variant='secondary'>{t('Profile')}</Badge>
                ) : null}
                {app.allow_login_link ? (
                  <Badge variant='secondary'>{t('Login')}</Badge>
                ) : null}
                {app.allow_balance_read ? (
                  <Badge variant='outline'>{t('Balance read')}</Badge>
                ) : null}
                {app.allow_balance_read && app.allow_balance_migrate ? (
                  <Badge variant='destructive'>{t('Balance migration')}</Badge>
                ) : null}
              </div>
            ),
          },
          {
            id: 'enabled',
            header: t('Status'),
            cell: (app) => (
              <Switch
                aria-label={t('Toggle {{name}} status', { name: app.name })}
                checked={app.enabled}
                disabled={toggleStatus.isPending}
                onCheckedChange={(checked) =>
                  toggleStatus.mutate({ id: app.id, enabled: checked })
                }
              />
            ),
          },
          {
            id: 'actions',
            header: t('Actions'),
            className: 'text-right',
            cellClassName: 'text-right',
            cell: (app) => (
              <div className='flex items-center justify-end gap-1'>
                <Button
                  size='icon-sm'
                  variant='ghost'
                  aria-label={t('Generate pairing code')}
                  title={t('Generate pairing code')}
                  disabled={!app.enabled || createPairing.isPending}
                  onClick={() => void handleCreatePairing(app)}
                >
                  <QrCode className='size-4' />
                </Button>
                <Button
                  size='icon-sm'
                  variant='ghost'
                  aria-label={t('Authorized users')}
                  title={t('Authorized users')}
                  onClick={() => setGrantsApp(app)}
                >
                  <Users className='size-4' />
                </Button>
                <Button
                  size='icon-sm'
                  variant='ghost'
                  aria-label={t('Reset secret')}
                  title={t('Reset secret')}
                  onClick={() => setResetTarget(app)}
                >
                  <KeyRound className='size-4' />
                </Button>
                <StaticRowActions
                  editLabel={t('Edit')}
                  deleteLabel={t('Delete')}
                  menuLabel={t('Open menu')}
                  onEdit={() => {
                    setEditingApp(app)
                    setFormOpen(true)
                  }}
                  onDelete={() => setDeleteTarget(app)}
                />
              </div>
            ),
          },
        ]}
      />

      <Card>
        <CardHeader>
          <CardTitle>{t('Recent balance migrations')}</CardTitle>
          <CardDescription>
            {t('Immutable ledger of user-confirmed balance deductions.')}
          </CardDescription>
        </CardHeader>
        <CardContent>
          <StaticDataTable
            data={migrations}
            getRowKey={(row) => row.migration_id}
            emptyContent={t('No balance migrations recorded yet.')}
            columns={[
              {
                id: 'id',
                header: t('Migration ID'),
                cellClassName: 'font-mono text-xs',
                cell: (row) => row.migration_id,
              },
              {
                id: 'user',
                header: t('User'),
                cell: (row) => `${row.preferred_username} (#${row.user_id})`,
              },
              {
                id: 'app',
                header: t('Application'),
                cell: (row) => row.app_name,
              },
              {
                id: 'amount',
                header: t('Amount'),
                cell: (row) => (
                  <div className='text-xs'>
                    <div className='font-medium'>${row.amount_usd}</div>
                    <div className='text-muted-foreground'>
                      {formatNumber(row.amount_quota, locale)}
                    </div>
                  </div>
                ),
              },
              {
                id: 'status',
                header: t('Status'),
                cell: (row) => (
                  <StatusBadge
                    label={row.status}
                    variant={row.status === 'succeeded' ? 'success' : 'neutral'}
                    copyable={false}
                  />
                ),
              },
              {
                id: 'time',
                header: t('Completed'),
                cell: (row) =>
                  timeFormatter.format(new Date(row.completed_at * 1000)),
              },
            ]}
          />
        </CardContent>
      </Card>

      <Sub2APIAppFormDialog
        open={formOpen}
        onOpenChange={(open) => {
          setFormOpen(open)
          if (!open) setEditingApp(null)
        }}
        app={editingApp}
        onSecretCreated={(clientId, clientSecret) =>
          setRevealedSecret({ clientId, clientSecret })
        }
      />

      <SecretRevealDialog
        open={revealedSecret !== null}
        onOpenChange={(open) => !open && setRevealedSecret(null)}
        clientId={revealedSecret?.clientId || ''}
        clientSecret={revealedSecret?.clientSecret || ''}
      />

      <PairingCodeDialog
        open={pairing !== null}
        onOpenChange={(open) => !open && setPairing(null)}
        pairing={pairing}
      />

      <AppGrantsDialog
        open={grantsApp !== null}
        onOpenChange={(open) => !open && setGrantsApp(null)}
        app={grantsApp}
      />

      <ConfirmDialog
        open={resetTarget !== null}
        onOpenChange={(open) => !open && setResetTarget(null)}
        title={t('Reset client secret?')}
        desc={t(
          'Resetting the secret for {{name}} immediately invalidates all active authorization grants and unconsumed pairing codes.',
          { name: resetTarget?.name || '' }
        )}
        confirmText={t('Reset secret')}
        destructive
        isLoading={resetSecret.isPending}
        handleConfirm={async () => {
          if (!resetTarget) return
          const res = await resetSecret.mutateAsync(resetTarget.id)
          setResetTarget(null)
          if (res.success && res.data) {
            setRevealedSecret({
              clientId: res.data.app.client_id,
              clientSecret: res.data.client_secret,
            })
          }
        }}
      />

      <ConfirmDialog
        open={deleteTarget !== null}
        onOpenChange={(open) => !open && setDeleteTarget(null)}
        title={t('Delete Sub2API OAuth App?')}
        desc={t(
          'Deleting {{name}} revokes its active authorization grants while keeping historical balance migration records.',
          { name: deleteTarget?.name || '' }
        )}
        confirmText={t('Delete')}
        destructive
        isLoading={deleteApp.isPending}
        handleConfirm={async () => {
          if (!deleteTarget) return
          await deleteApp.mutateAsync(deleteTarget.id)
          setDeleteTarget(null)
        }}
      />
    </SettingsSection>
  )
}
