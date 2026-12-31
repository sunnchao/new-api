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
import { AlertTriangle, CheckCircle2 } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Dialog } from '@/components/dialog'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import type { User } from '@/features/users/types'
import { toIntlLocale } from '@/i18n/languages'
import { formatCurrencyFromUSD } from '@/lib/currency'
import { handleServerError } from '@/lib/handle-server-error'
import { cn } from '@/lib/utils'

import {
  adjustAdminUserTopupCampaignTier,
  getAdminUserTopupCampaignProgress,
  type AdminTopupCampaignEventItem,
  type AdminTopupCampaignTierStatus,
  type AdminTopupCampaignUserProgressData,
} from './topup-campaign-admin-api'
import {
  topupCampaignDraftStatus,
  type TopupCampaignDraftStatus,
} from './topup-campaign-form'
import type { TopupCampaignPeriodFormValues } from './topup-campaign-schema'
import { TopupCampaignUserPicker } from './topup-campaign-user-picker'

const MAX_REASON_LENGTH = 200

function periodStatusLabel(
  status: TopupCampaignDraftStatus,
  t: (key: string) => string
): string {
  if (status === 'live') return t('Campaign live')
  if (status === 'day') return t('Bonus day')
  if (status === 'upcoming') return t('Campaign upcoming')
  return t('Campaign ended')
}

function periodStatusVariant(
  status: TopupCampaignDraftStatus
): 'default' | 'secondary' | 'outline' {
  if (status === 'live') return 'default'
  if (status === 'day') return 'secondary'
  return 'outline'
}

function eventSourceLabel(
  source: AdminTopupCampaignEventItem['source'],
  t: (key: string) => string
): string {
  if (source === 'admin') return t('Admin adjustment')
  if (source === 'redemption') return t('Redemption')
  return t('Top-up')
}

function formatEventTime(
  unixSeconds: number,
  locale: string | undefined
): string {
  return new Intl.DateTimeFormat(locale, {
    timeZone: 'Asia/Shanghai',
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    hour12: false,
  }).format(new Date(unixSeconds * 1000))
}

function formatTierName(
  tierIndex: number,
  t: (key: string, options?: Record<string, unknown>) => string
): string {
  if (tierIndex <= 0) return t('No tier yet')
  return t('Tier {{index}}', { index: tierIndex })
}

export function TopupCampaignAdjustTierDialog(props: {
  open: boolean
  periods: TopupCampaignPeriodFormValues[]
  initialCampaignKey: string
  onOpenChange: (open: boolean) => void
}) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const queryClient = useQueryClient()

  const money = (value: number) =>
    formatCurrencyFromUSD(value, {
      locale,
      digitsLarge: 2,
      digitsSmall: 2,
    })

  const [campaignKey, setCampaignKey] = useState(props.initialCampaignKey)
  const [selectedUser, setSelectedUser] = useState<User | null>(null)
  const [selectedTierIndex, setSelectedTierIndex] = useState<number | null>(
    null
  )
  const [grantBonus, setGrantBonus] = useState(false)
  const [reason, setReason] = useState('')

  const periodOptions = useMemo(
    () =>
      props.periods
        .filter((period) => period.campaignKey.trim() !== '')
        .map((period) => {
          const status = topupCampaignDraftStatus(period)
          return {
            value: period.campaignKey,
            label: `${period.campaignKey} (${periodStatusLabel(status, t)})`,
            status,
            period,
          }
        }),
    [props.periods, t]
  )

  const selectedPeriodOption = useMemo(
    () => periodOptions.find((option) => option.value === campaignKey),
    [periodOptions, campaignKey]
  )

  const progressQueryKey = useMemo(
    () =>
      [
        'topup-campaign',
        'admin-user-progress',
        campaignKey,
        selectedUser?.id ?? 0,
      ] as const,
    [campaignKey, selectedUser?.id]
  )

  const progressQuery = useQuery({
    queryKey: progressQueryKey,
    enabled: props.open && campaignKey !== '' && selectedUser !== null,
    meta: { errorToast: false },
    queryFn: () => {
      if (!selectedUser) {
        return Promise.reject(new Error('Target user is required'))
      }
      return getAdminUserTopupCampaignProgress(selectedUser.id, campaignKey)
    },
  })

  const data: AdminTopupCampaignUserProgressData | undefined =
    progressQuery.data

  const selectableTiers = useMemo(
    () => data?.campaign.tiers.filter((tier) => tier.selectable) ?? [],
    [data]
  )

  const selectedTier: AdminTopupCampaignTierStatus | undefined = useMemo(() => {
    if (selectedTierIndex === null) return undefined
    return data?.campaign.tiers.find(
      (tier) => tier.tier_index === selectedTierIndex && tier.selectable
    )
  }, [data, selectedTierIndex])

  const adjustMutation = useMutation({
    meta: { errorToast: false },
    mutationFn: adjustAdminUserTopupCampaignTier,
    onSuccess: (result) => {
      if (result.progress) {
        queryClient.setQueryData(progressQueryKey, result.progress)
      }
      void queryClient.invalidateQueries({
        queryKey: ['topup-campaign', 'admin-user-progress'],
      })
      void queryClient.invalidateQueries({ queryKey: ['topup-campaign'] })
      if (result.grant_bonus && result.wallet_credited_usd > 0) {
        toast.success(
          t('Tier adjusted and {{amount}} credited to user balance', {
            amount: money(result.wallet_credited_usd),
          })
        )
      } else {
        toast.success(t('Tier adjusted without crediting user balance'))
      }
      setSelectedTierIndex(null)
      setGrantBonus(false)
      setReason('')
    },
    onError: (error) => {
      handleServerError(error, t('Failed to adjust user tier'))
    },
  })

  const handleCampaignChange = (nextKey: string | null) => {
    if (!nextKey || nextKey === campaignKey) return
    setCampaignKey(nextKey)
    setSelectedTierIndex(null)
  }

  const handleUserChange = (user: User | null) => {
    setSelectedUser(user)
    setSelectedTierIndex(null)
  }

  const handleSubmit = (event: React.FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (!selectedUser || !data?.campaign.adjustable || !selectedTier) return
    adjustMutation.mutate({
      user_id: selectedUser.id,
      campaign_key: campaignKey,
      target_tier_index: selectedTier.tier_index,
      grant_bonus: grantBonus,
      reason: reason.trim(),
    })
  }

  const isPeriodInactive =
    selectedPeriodOption !== undefined &&
    selectedPeriodOption.status !== 'live' &&
    selectedPeriodOption.status !== 'day'

  const canSubmit =
    !adjustMutation.isPending &&
    selectedUser !== null &&
    data !== undefined &&
    data.campaign.adjustable &&
    selectedTier !== undefined

  const walletCreditAmount =
    grantBonus && selectedTier ? selectedTier.tier_bonus_delta_usd : 0

  return (
    <Dialog
      open={props.open}
      onOpenChange={(nextOpen) => {
        if (!adjustMutation.isPending) props.onOpenChange(nextOpen)
      }}
      title={t('Adjust user campaign tier')}
      description={t(
        'Manually raise a user’s cumulative progress and tier status in a running campaign period.'
      )}
      contentHeight='min(74vh, 760px)'
      showCloseButton={!adjustMutation.isPending}
      footer={
        <>
          <Button
            type='button'
            variant='outline'
            disabled={adjustMutation.isPending}
            onClick={() => props.onOpenChange(false)}
          >
            {t('Cancel')}
          </Button>
          <Button
            type='submit'
            form='topup-campaign-adjust-tier-form'
            disabled={!canSubmit}
          >
            {adjustMutation.isPending
              ? t('Adjusting...')
              : t('Confirm adjustment')}
          </Button>
        </>
      }
    >
      <form
        id='topup-campaign-adjust-tier-form'
        className='space-y-5'
        onSubmit={handleSubmit}
      >
        <div className='space-y-2'>
          <Label htmlFor='adjust-campaign-period'>{t('Campaign period')}</Label>
          <Select
            items={periodOptions}
            value={campaignKey}
            onValueChange={handleCampaignChange}
            disabled={adjustMutation.isPending}
          >
            <SelectTrigger id='adjust-campaign-period' className='w-full'>
              <SelectValue />
            </SelectTrigger>
            <SelectContent alignItemWithTrigger={false}>
              {periodOptions.map((option) => (
                <SelectItem key={option.value} value={option.value}>
                  <span className='flex items-center gap-2'>
                    <span className='font-mono text-xs'>{option.value}</span>
                    <Badge variant={periodStatusVariant(option.status)}>
                      {periodStatusLabel(option.status, t)}
                    </Badge>
                    <span className='text-muted-foreground text-xs'>
                      {option.period.start.replace('T', ' ')} –{' '}
                      {option.period.end.replace('T', ' ')}
                    </span>
                  </span>
                </SelectItem>
              ))}
            </SelectContent>
          </Select>

          {isPeriodInactive ? (
            <Alert>
              <AlertTriangle className='size-4' aria-hidden='true' />
              <AlertDescription>
                {selectedPeriodOption.status === 'upcoming'
                  ? t(
                      'This campaign period has not started yet and cannot be adjusted'
                    )
                  : t(
                      'This campaign period has already ended and cannot be adjusted'
                    )}
              </AlertDescription>
            </Alert>
          ) : null}
        </div>

        <div className='space-y-2'>
          <Label htmlFor='adjust-campaign-user'>{t('Target user')}</Label>
          <TopupCampaignUserPicker
            id='adjust-campaign-user'
            value={selectedUser}
            onChange={handleUserChange}
            disabled={adjustMutation.isPending}
          />
        </div>

        {selectedUser && progressQuery.isLoading ? (
          <div className='rounded-xl border p-4'>
            <LoadingState
              className='min-h-[120px]'
              message={t('Loading user progress...')}
            />
          </div>
        ) : null}

        {selectedUser && progressQuery.isError ? (
          <div className='rounded-xl border p-2'>
            <ErrorState
              className='min-h-[140px]'
              title={t('Failed to load user progress')}
              onRetry={() => void progressQuery.refetch()}
            />
          </div>
        ) : null}

        {data ? (
          <div className='space-y-4'>
            <div className='bg-muted/30 space-y-3 rounded-xl border p-4'>
              <div className='flex flex-wrap items-center justify-between gap-2'>
                <div>
                  <p className='text-sm font-medium'>
                    {data.user.username}{' '}
                    <span className='text-muted-foreground font-mono text-xs'>
                      #{data.user.id}
                    </span>
                  </p>
                  {data.user.email ? (
                    <p className='text-muted-foreground text-xs'>
                      {data.user.email}
                    </p>
                  ) : null}
                </div>
                {data.campaign.has_whitelist ? (
                  <Badge
                    variant={
                      data.campaign.whitelisted ? 'secondary' : 'destructive'
                    }
                  >
                    {data.campaign.whitelisted
                      ? t('Whitelisted')
                      : t('Not in whitelist')}
                  </Badge>
                ) : null}
              </div>

              <div className='grid gap-3 sm:grid-cols-3'>
                <div>
                  <p className='text-muted-foreground text-xs'>
                    {t('Cumulative top-up')}
                  </p>
                  <p className='text-base font-semibold'>
                    {money(data.progress.cumulative_amount)}
                  </p>
                </div>
                <div>
                  <p className='text-muted-foreground text-xs'>
                    {t('Current tier')}
                  </p>
                  <p className='text-base font-semibold'>
                    {formatTierName(data.progress.current_tier_number, t)}
                  </p>
                </div>
                <div>
                  <p className='text-muted-foreground text-xs'>
                    {t('Recorded tier bonus')}
                  </p>
                  <p className='text-base font-semibold'>
                    {money(data.progress.tier_bonus_granted)}
                  </p>
                </div>
              </div>

              {!data.campaign.adjustable &&
              data.campaign.unadjustable_reason ? (
                <Alert variant='destructive'>
                  <AlertTriangle className='size-4' aria-hidden='true' />
                  <AlertDescription>
                    {t(data.campaign.unadjustable_reason)}
                  </AlertDescription>
                </Alert>
              ) : null}

              <div className='space-y-2 border-t pt-3'>
                <p className='text-xs font-medium'>
                  {t('Recent campaign events')}
                </p>
                {data.events.length === 0 ? (
                  <p className='text-muted-foreground text-xs'>
                    {t('No events recorded in this period yet.')}
                  </p>
                ) : (
                  <div className='max-h-36 space-y-1.5 overflow-y-auto pr-1'>
                    {data.events.map((eventItem) => (
                      <div
                        key={eventItem.id}
                        className='bg-background flex flex-wrap items-center justify-between gap-2 rounded-lg border px-2.5 py-1.5 text-xs'
                      >
                        <div className='flex items-center gap-2'>
                          <Badge
                            variant={
                              eventItem.source === 'admin'
                                ? 'secondary'
                                : 'outline'
                            }
                          >
                            {eventSourceLabel(eventItem.source, t)}
                          </Badge>
                          <span className='font-medium'>
                            +{money(eventItem.amount_usd)}
                          </span>
                          <span className='text-muted-foreground'>
                            {t('Tier bonus')}:{' '}
                            {money(eventItem.tier_bonus_granted_usd)}
                          </span>
                        </div>
                        <span className='text-muted-foreground font-mono text-[11px]'>
                          {formatEventTime(eventItem.created_at, locale)}
                        </span>
                      </div>
                    ))}
                  </div>
                )}
              </div>
            </div>

            <div className='space-y-2'>
              <Label>{t('Target tier')}</Label>
              {selectableTiers.length === 0 ? (
                <Alert>
                  <CheckCircle2 className='size-4' aria-hidden='true' />
                  <AlertDescription>
                    {t(
                      'This user has already reached the highest tier; no adjustment is needed.'
                    )}
                  </AlertDescription>
                </Alert>
              ) : (
                <RadioGroup
                  value={
                    selectedTierIndex !== null ? String(selectedTierIndex) : ''
                  }
                  onValueChange={(value) => {
                    const parsed = Number(value)
                    if (Number.isInteger(parsed) && parsed > 0) {
                      setSelectedTierIndex(parsed)
                    }
                  }}
                >
                  {data.campaign.tiers.map((tier) => {
                    const radioId = `adjust-tier-${tier.tier_index}`
                    const tierDisabled =
                      adjustMutation.isPending ||
                      !data.campaign.adjustable ||
                      !tier.selectable
                    const isSelected =
                      selectedTier?.tier_index === tier.tier_index
                    return (
                      <label
                        key={tier.tier_index}
                        htmlFor={radioId}
                        className={cn(
                          'flex items-start gap-3 rounded-xl border p-3 transition-colors',
                          tierDisabled
                            ? 'bg-muted/40 cursor-not-allowed opacity-60'
                            : 'hover:bg-accent/40 cursor-pointer',
                          isSelected && 'border-primary bg-primary/5'
                        )}
                      >
                        <RadioGroupItem
                          id={radioId}
                          value={String(tier.tier_index)}
                          disabled={tierDisabled}
                          className='mt-0.5'
                        />
                        <div className='min-w-0 flex-1 space-y-1'>
                          <div className='flex flex-wrap items-center justify-between gap-2'>
                            <div className='flex items-center gap-2'>
                              <span className='text-sm font-medium'>
                                {t('Tier {{index}}', {
                                  index: tier.tier_index,
                                })}
                              </span>
                              <span className='text-muted-foreground text-xs'>
                                {t('Threshold')}: {money(tier.min_amount)}
                              </span>
                            </div>
                            {!tier.selectable ? (
                              <Badge variant='outline'>{t('Reached')}</Badge>
                            ) : null}
                          </div>
                          <div className='text-muted-foreground flex flex-wrap gap-x-4 gap-y-1 text-xs'>
                            <span>
                              {t('Single-tier bonus')}:{' '}
                              {money(tier.bonus_amount)}
                            </span>
                            <span>
                              {t('Cumulative tier bonus')}:{' '}
                              {money(tier.cumulative_bonus_amount)}
                            </span>
                            {tier.selectable ? (
                              <span className='text-foreground font-medium'>
                                {t('Delta')}: +{money(tier.amount_delta_usd)} /{' '}
                                {t('Bonus delta')}:{' '}
                                {money(tier.tier_bonus_delta_usd)}
                              </span>
                            ) : null}
                          </div>
                        </div>
                      </label>
                    )
                  })}
                </RadioGroup>
              )}
            </div>

            <div className='space-y-2 rounded-xl border p-3.5'>
              <div className='flex items-center justify-between gap-3'>
                <Label htmlFor='adjust-grant-bonus' className='cursor-pointer'>
                  {t('Also grant the tier bonus delta to the user’s balance')}
                </Label>
                <Switch
                  id='adjust-grant-bonus'
                  checked={grantBonus}
                  onCheckedChange={setGrantBonus}
                  disabled={adjustMutation.isPending}
                />
              </div>
              <p className='text-muted-foreground text-xs'>
                {grantBonus
                  ? t(
                      'Enabled: the newly unlocked tier bonus delta will be credited directly to the user’s balance and logged in top-up history. Bonus day percentage rewards are never triggered.'
                    )
                  : t(
                      'Disabled: only raises campaign progress and marks reached tier bonuses as claimed so future top-ups cannot claim them again. User balance is unchanged.'
                    )}
              </p>
            </div>

            {selectedTier ? (
              <div className='space-y-3 rounded-xl border p-4'>
                <p className='text-sm font-medium'>{t('Adjustment preview')}</p>
                <div className='grid gap-3 text-xs sm:grid-cols-2'>
                  <div>
                    <p className='text-muted-foreground'>
                      {t('Cumulative top-up')}
                    </p>
                    <p className='mt-0.5 text-sm font-medium'>
                      {money(data.progress.cumulative_amount)} →{' '}
                      {money(
                        data.progress.cumulative_amount +
                          selectedTier.amount_delta_usd
                      )}
                    </p>
                  </div>
                  <div>
                    <p className='text-muted-foreground'>{t('Tier')}</p>
                    <p className='mt-0.5 text-sm font-medium'>
                      {formatTierName(data.progress.current_tier_number, t)} →{' '}
                      {formatTierName(selectedTier.tier_index, t)}
                    </p>
                  </div>
                  <div>
                    <p className='text-muted-foreground'>
                      {t('Recorded tier bonus')}
                    </p>
                    <p className='mt-0.5 text-sm font-medium'>
                      {money(data.progress.tier_bonus_granted)} →{' '}
                      {money(
                        data.progress.tier_bonus_granted +
                          selectedTier.tier_bonus_delta_usd
                      )}
                    </p>
                  </div>
                  <div
                    className={cn(
                      'rounded-lg border px-3 py-2',
                      walletCreditAmount > 0
                        ? 'border-amber-500/40 bg-amber-500/10'
                        : 'bg-muted/40'
                    )}
                  >
                    <p className='text-muted-foreground'>
                      {t('Actual balance credit')}
                    </p>
                    <p
                      className={cn(
                        'mt-0.5 text-base font-bold',
                        walletCreditAmount > 0
                          ? 'text-amber-700 dark:text-amber-300'
                          : 'text-muted-foreground'
                      )}
                    >
                      {walletCreditAmount > 0
                        ? `+${money(walletCreditAmount)}`
                        : money(0)}
                    </p>
                    <p className='text-muted-foreground text-[11px]'>
                      {walletCreditAmount > 0
                        ? t('Will be credited to user balance')
                        : t('No wallet credit')}
                    </p>
                  </div>
                </div>
              </div>
            ) : null}

            <div className='space-y-2'>
              <div className='flex items-center justify-between'>
                <Label htmlFor='adjust-reason'>{t('Reason (optional)')}</Label>
                <span className='text-muted-foreground text-xs'>
                  {reason.length}/{MAX_REASON_LENGTH}
                </span>
              </div>
              <Textarea
                id='adjust-reason'
                rows={2}
                maxLength={MAX_REASON_LENGTH}
                value={reason}
                onChange={(event) => setReason(event.target.value)}
                disabled={adjustMutation.isPending}
                placeholder={t(
                  'For example: manual grant for direct subscription'
                )}
              />
            </div>
          </div>
        ) : null}
      </form>
    </Dialog>
  )
}
