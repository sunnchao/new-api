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
import { zodResolver } from '@hookform/resolvers/zod'
import { useEffect } from 'react'
import { type Resolver, useForm, useWatch } from 'react-hook-form'
import { useTranslation } from 'react-i18next'

import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'

import {
  SettingsForm,
  SettingsSwitchField,
} from '../../../components/settings-form-layout'
import {
  useCreateSub2APIApp,
  useUpdateSub2APIApp,
} from '../hooks/use-sub2api-oauth'
import {
  sub2APIAppFormSchema,
  type Sub2APIAppFormValues,
  type Sub2APIOAuthApp,
} from '../types'

const FORM_ID = 'sub2api-oauth-app-form'

export function Sub2APIAppFormDialog(props: {
  open: boolean
  onOpenChange: (open: boolean) => void
  app: Sub2APIOAuthApp | null
  onSecretCreated: (clientId: string, clientSecret: string) => void
}) {
  const { t } = useTranslation()
  const isEditing = props.app !== null
  const createApp = useCreateSub2APIApp()
  const updateApp = useUpdateSub2APIApp()

  const form = useForm<Sub2APIAppFormValues>({
    resolver: zodResolver(
      sub2APIAppFormSchema
    ) as unknown as Resolver<Sub2APIAppFormValues>,
    defaultValues: {
      mode: 'generate',
      name: '',
      target_origin: '',
      redirect_uri: '',
      enabled: true,
      allow_profile: true,
      allow_login_link: true,
      allow_balance_read: false,
      allow_balance_migrate: false,
      client_id: '',
      client_secret: '',
    },
  })

  useEffect(() => {
    if (!props.open) return
    if (props.app) {
      form.reset({
        mode: 'generate',
        name: props.app.name,
        target_origin: props.app.target_origin,
        redirect_uri: props.app.redirect_uri,
        enabled: props.app.enabled,
        allow_profile: props.app.allow_profile,
        allow_login_link: props.app.allow_login_link,
        allow_balance_read: props.app.allow_balance_read,
        allow_balance_migrate: props.app.allow_balance_migrate,
        client_id: props.app.client_id,
        client_secret: '',
      })
    } else {
      form.reset({
        mode: 'generate',
        name: '',
        target_origin: '',
        redirect_uri: '',
        enabled: true,
        allow_profile: true,
        allow_login_link: true,
        allow_balance_read: false,
        allow_balance_migrate: false,
        client_id: '',
        client_secret: '',
      })
    }
  }, [props.open, props.app, form])

  const mode = useWatch({ control: form.control, name: 'mode' })
  const pending = createApp.isPending || updateApp.isPending

  const onSubmit = async (values: Sub2APIAppFormValues) => {
    if (props.app) {
      const res = await updateApp.mutateAsync({
        id: props.app.id,
        payload: {
          name: values.name,
          target_origin: values.target_origin,
          redirect_uri: values.redirect_uri,
          enabled: values.enabled,
          allow_profile: values.allow_profile,
          allow_login_link: values.allow_login_link,
          allow_balance_read: values.allow_balance_read,
          allow_balance_migrate: values.allow_balance_migrate,
        },
      })
      if (res.success) props.onOpenChange(false)
      return
    }
    const res = await createApp.mutateAsync({
      mode: values.mode,
      name: values.name,
      target_origin: values.target_origin,
      redirect_uri: values.redirect_uri,
      enabled: values.enabled,
      allow_profile: values.allow_profile,
      allow_login_link: values.allow_login_link,
      allow_balance_read: values.allow_balance_read,
      allow_balance_migrate: values.allow_balance_migrate,
      client_id: values.mode === 'import' ? values.client_id : undefined,
      client_secret:
        values.mode === 'import' ? values.client_secret : undefined,
    })
    if (res.success && res.data) {
      props.onOpenChange(false)
      if (res.data.client_secret) {
        props.onSecretCreated(res.data.app.client_id, res.data.client_secret)
      }
    }
  }

  return (
    <Dialog
      open={props.open}
      onOpenChange={props.onOpenChange}
      title={
        isEditing ? t('Edit Sub2API OAuth App') : t('Create Sub2API OAuth App')
      }
      description={t(
        'Configure the target site origin, exact callback URI, and allowed permissions.'
      )}
      footer={
        <>
          <Button
            type='button'
            variant='outline'
            onClick={() => props.onOpenChange(false)}
            disabled={pending}
          >
            {t('Cancel')}
          </Button>
          <Button type='submit' form={FORM_ID} disabled={pending}>
            {t('Save')}
          </Button>
        </>
      }
    >
      <Form {...form}>
        <SettingsForm id={FORM_ID} onSubmit={form.handleSubmit(onSubmit)}>
          {!isEditing ? (
            <FormField
              control={form.control}
              name='mode'
              render={({ field }) => (
                <FormItem data-settings-form-span='full'>
                  <FormLabel>{t('Credential mode')}</FormLabel>
                  <Select
                    value={field.value}
                    onValueChange={(value) => {
                      if (value === 'generate' || value === 'import') {
                        field.onChange(value)
                      }
                    }}
                  >
                    <FormControl>
                      <SelectTrigger>
                        <SelectValue />
                      </SelectTrigger>
                    </FormControl>
                    <SelectContent>
                      <SelectGroup>
                        <SelectItem value='generate'>
                          {t('Generate new Client ID and secret')}
                        </SelectItem>
                        <SelectItem value='import'>
                          {t('Import existing Client ID and secret')}
                        </SelectItem>
                      </SelectGroup>
                    </SelectContent>
                  </Select>
                </FormItem>
              )}
            />
          ) : null}

          <FormField
            control={form.control}
            name='name'
            render={({ field }) => (
              <FormItem data-settings-form-span='full'>
                <FormLabel>{t('Application name')}</FormLabel>
                <FormControl>
                  <Input
                    {...field}
                    placeholder={t('Sub2API Production')}
                    maxLength={128}
                  />
                </FormControl>
                <FormMessage />
              </FormItem>
            )}
          />

          <FormField
            control={form.control}
            name='target_origin'
            render={({ field }) => (
              <FormItem data-settings-form-span='full'>
                <FormLabel>{t('Target site origin')}</FormLabel>
                <FormControl>
                  <Input {...field} placeholder='https://sub.example.com' />
                </FormControl>
                <FormDescription>
                  {t(
                    'HTTPS origin (or loopback HTTP for local testing), without path or query.'
                  )}
                </FormDescription>
                <FormMessage />
              </FormItem>
            )}
          />

          <FormField
            control={form.control}
            name='redirect_uri'
            render={({ field }) => (
              <FormItem data-settings-form-span='full'>
                <FormLabel>{t('Exact callback URI')}</FormLabel>
                <FormControl>
                  <Input
                    {...field}
                    placeholder='https://sub.example.com/newapi/callback'
                  />
                </FormControl>
                <FormDescription>
                  {t(
                    'Matched byte-for-byte on authorize, pairing, and token exchange. Changing it revokes existing grants.'
                  )}
                </FormDescription>
                <FormMessage />
              </FormItem>
            )}
          />

          {!isEditing && mode === 'import' ? (
            <>
              <FormField
                control={form.control}
                name='client_id'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('Client ID')}</FormLabel>
                    <FormControl>
                      <Input {...field} autoComplete='off' />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />
              <FormField
                control={form.control}
                name='client_secret'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('Client Secret')}</FormLabel>
                    <FormControl>
                      <Input
                        {...field}
                        type='password'
                        autoComplete='new-password'
                      />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />
            </>
          ) : null}

          <FormField
            control={form.control}
            name='enabled'
            render={({ field }) => (
              <SettingsSwitchField
                controlId='sub2api-app-enabled'
                label={t('Enabled')}
                description={t('Allow this application to authorize users.')}
                checked={field.value}
                onCheckedChange={field.onChange}
              />
            )}
          />

          <FormField
            control={form.control}
            name='allow_profile'
            render={({ field }) => (
              <SettingsSwitchField
                controlId='sub2api-app-profile'
                label={t('Basic profile')}
                description={t('Share site origin, user ID and username.')}
                checked={field.value}
                onCheckedChange={field.onChange}
              />
            )}
          />

          <FormField
            control={form.control}
            name='allow_login_link'
            render={({ field }) => (
              <SettingsSwitchField
                controlId='sub2api-app-login'
                label={t('Sign in and account link')}
                description={t('Allow identity sign-in and account linking.')}
                checked={field.value}
                onCheckedChange={field.onChange}
              />
            )}
          />

          <FormField
            control={form.control}
            name='allow_balance_read'
            render={({ field }) => (
              <SettingsSwitchField
                controlId='sub2api-app-balance-read'
                label={t('Balance read')}
                description={t('Allow authorized users to read balance.')}
                checked={field.value}
                onCheckedChange={(checked) => {
                  field.onChange(checked)
                  if (!checked) form.setValue('allow_balance_migrate', false)
                }}
              />
            )}
          />

          <FormField
            control={form.control}
            name='allow_balance_migrate'
            render={({ field }) => (
              <SettingsSwitchField
                controlId='sub2api-app-balance-migrate'
                label={t('Balance migration')}
                description={t(
                  'Allow user-confirmed balance deductions (requires balance read).'
                )}
                checked={field.value}
                onCheckedChange={(checked) => {
                  field.onChange(checked)
                  if (checked) form.setValue('allow_balance_read', true)
                }}
              />
            )}
          />
        </SettingsForm>
      </Form>
    </Dialog>
  )
}
