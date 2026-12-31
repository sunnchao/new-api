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
import { useQuery } from '@tanstack/react-query'
import { Check, ChevronsUpDown, X } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { LoadingState } from '@/components/loading-state'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Command,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from '@/components/ui/command'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import { searchUsers } from '@/features/users/api'
import type { User } from '@/features/users/types'
import { useDebounce } from '@/hooks/use-debounce'
import { requireServerSuccess } from '@/lib/server-error-message'
import { cn } from '@/lib/utils'

export function TopupCampaignUserPicker(props: {
  id?: string
  value: User | null
  onChange: (user: User | null) => void
  disabled?: boolean
}) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const [search, setSearch] = useState('')
  const keyword = useDebounce(search.trim(), 250)

  const usersQuery = useQuery({
    queryKey: ['topup-campaign', 'admin-user-search', keyword],
    enabled: open,
    queryFn: async () => {
      const response = requireServerSuccess(
        await searchUsers({
          keyword,
          p: 1,
          page_size: 20,
        })
      )
      return (response.data?.items ?? []).filter((user) => !user.DeletedAt)
    },
  })

  const users = useMemo(() => usersQuery.data ?? [], [usersQuery.data])

  const selectedLabel = props.value
    ? `${props.value.username} (#${props.value.id})`
    : t('Search by username, email, or user ID')

  return (
    <div className='flex items-center gap-2'>
      <Popover open={open} onOpenChange={setOpen}>
        <PopoverTrigger
          render={
            <Button
              id={props.id}
              type='button'
              variant='outline'
              role='combobox'
              aria-expanded={open}
              disabled={props.disabled}
              className={cn(
                'min-w-0 flex-1 justify-between font-normal',
                !props.value && 'text-muted-foreground'
              )}
            />
          }
        >
          <span className='truncate'>{selectedLabel}</span>
          <ChevronsUpDown
            className='ml-2 size-4 shrink-0 opacity-50'
            aria-hidden='true'
          />
        </PopoverTrigger>
        <PopoverContent align='start' className='w-80 p-0 sm:w-96'>
          <Command shouldFilter={false}>
            <CommandInput
              value={search}
              onValueChange={setSearch}
              placeholder={t('Search by username, email, or user ID')}
            />
            <CommandList>
              {usersQuery.isFetching ? (
                <div className='py-4 text-center'>
                  <LoadingState inline size='sm' message={t('Searching...')} />
                </div>
              ) : null}
              {!usersQuery.isFetching && usersQuery.isError ? (
                <div className='text-destructive py-4 text-center text-xs'>
                  {t('Failed to search users')}
                </div>
              ) : null}
              {!usersQuery.isFetching &&
              !usersQuery.isError &&
              users.length === 0 ? (
                <CommandEmpty>{t('No matching users found')}</CommandEmpty>
              ) : null}
              {!usersQuery.isFetching &&
              !usersQuery.isError &&
              users.length > 0 ? (
                <CommandGroup>
                  {users.map((user) => {
                    const isSelected = props.value?.id === user.id
                    const hasDisplayName =
                      user.display_name && user.display_name !== user.username
                    return (
                      <CommandItem
                        key={user.id}
                        value={String(user.id)}
                        onSelect={() => {
                          props.onChange(user)
                          setOpen(false)
                        }}
                        className='items-start py-2'
                      >
                        <Check
                          className={cn(
                            'mt-0.5 size-4 shrink-0',
                            isSelected ? 'opacity-100' : 'opacity-0'
                          )}
                          aria-hidden='true'
                        />
                        <div className='min-w-0 flex-1 space-y-0.5'>
                          <div className='flex flex-wrap items-center gap-1.5'>
                            <span className='truncate font-medium'>
                              {user.username}
                            </span>
                            {hasDisplayName ? (
                              <span className='text-muted-foreground truncate text-xs'>
                                ({user.display_name})
                              </span>
                            ) : null}
                            <span className='text-muted-foreground font-mono text-xs'>
                              #{user.id}
                            </span>
                            {user.group ? (
                              <Badge
                                variant='secondary'
                                className='text-[10px]'
                              >
                                {user.group}
                              </Badge>
                            ) : null}
                          </div>
                          {user.email ? (
                            <p className='text-muted-foreground truncate text-xs'>
                              {user.email}
                            </p>
                          ) : null}
                        </div>
                      </CommandItem>
                    )
                  })}
                </CommandGroup>
              ) : null}
            </CommandList>
          </Command>
        </PopoverContent>
      </Popover>

      {props.value ? (
        <Button
          type='button'
          variant='ghost'
          size='icon'
          disabled={props.disabled}
          aria-label={t('Clear selected user')}
          onClick={() => props.onChange(null)}
        >
          <X className='size-4' />
        </Button>
      ) : null}
    </div>
  )
}
