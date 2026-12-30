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
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import { Sub2APIConsent } from '../consent'

const requestID = 'a'.repeat(43)
const callbackOrigin = 'https://sub.example'

function renderConsent() {
  const client = new QueryClient({
    defaultOptions: {
      queries: { retry: false, gcTime: 0 },
      mutations: { retry: false, gcTime: 0 },
    },
  })
  render(
    <QueryClientProvider client={client}>
      <Sub2APIConsent requestID={requestID} />
    </QueryClientProvider>
  )
  return client
}

function mockPreview() {
  vi.spyOn(api, 'get').mockResolvedValue({
    data: {
      username: 'test-user',
      client_origin: callbackOrigin,
      csrf_token: 'csrf-one-use',
    },
  })
}

function mockBrowser(embedded = false) {
  const realWindow = window
  const replace = vi.fn()
  vi.stubGlobal(
    'window',
    new Proxy(realWindow, {
      get(target, property) {
        if (property === 'location') return { ...target.location, replace }
        if (property === 'top' && embedded) return {}
        return Reflect.get(target, property, target)
      },
    })
  )
  return replace
}

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

it('authorizes once and navigates to the exact registered callback', async () => {
  mockPreview()
  const replace = mockBrowser()
  const post = vi.spyOn(api, 'post').mockResolvedValue({
    data: {
      redirect_uri: `${callbackOrigin}/finish?state=original&code=one-time`,
    },
  })
  renderConsent()
  await userEvent.click(
    await screen.findByRole('button', { name: 'Authorize' })
  )

  await waitFor(() =>
    expect(post).toHaveBeenCalledWith(
      '/api/sso/sub2api/consent',
      { request: requestID, csrf_token: 'csrf-one-use', action: 'approve' },
      { singleUseAuthorization: true }
    )
  )
  await waitFor(() => expect(replace).toHaveBeenCalledTimes(1))
  expect(replace).toHaveBeenCalledWith(
    `${callbackOrigin}/finish?state=original&code=one-time`
  )
})

it('cancels through the same single-use consent action and returns to the client', async () => {
  mockPreview()
  const replace = mockBrowser()
  const post = vi.spyOn(api, 'post').mockResolvedValue({
    data: {
      redirect_uri: `${callbackOrigin}/finish?state=original&error=access_denied`,
    },
  })
  renderConsent()
  await userEvent.click(await screen.findByRole('button', { name: 'Cancel' }))

  await waitFor(() =>
    expect(post).toHaveBeenCalledWith(
      '/api/sso/sub2api/consent',
      { request: requestID, csrf_token: 'csrf-one-use', action: 'cancel' },
      { singleUseAuthorization: true }
    )
  )
  await waitFor(() => expect(replace).toHaveBeenCalledTimes(1))
  expect(replace).toHaveBeenCalledWith(
    `${callbackOrigin}/finish?state=original&error=access_denied`
  )
})

it('refuses a callback URI whose origin differs from the consent preview', async () => {
  mockPreview()
  const replace = mockBrowser()
  vi.spyOn(api, 'post').mockResolvedValue({
    data: { redirect_uri: 'https://attacker.example/finish?code=stolen' },
  })
  renderConsent()
  await userEvent.click(
    await screen.findByRole('button', { name: 'Authorize' })
  )

  await screen.findByText('Start a new sign-in request from Sub2API.')
  expect(replace).not.toHaveBeenCalled()
})

it('does not show the consent dialog or spend its request when embedded', () => {
  mockPreview()
  const get = vi.mocked(api.get)
  mockBrowser(true)
  const post = vi.spyOn(api, 'post')
  renderConsent()

  expect(
    screen.getByText('Start a new sign-in request from Sub2API.')
  ).toBeVisible()
  expect(get).not.toHaveBeenCalled()
  expect(post).not.toHaveBeenCalled()
})

it('shows scope checklist and warning for balance_migrate intent', async () => {
  vi.spyOn(api, 'get').mockResolvedValue({
    data: {
      app_name: 'Sub2API Prod',
      username: 'alice',
      client_origin: callbackOrigin,
      target_origin: callbackOrigin,
      intent: 'balance_migrate',
      grant_category: 'balance',
      requested_scopes: ['profile', 'balance:read', 'balance:migrate'],
      existing_granted_scopes: ['profile'],
      csrf_token: 'csrf-mig',
    },
  })
  renderConsent()

  expect(
    await screen.findByText('Allow Sub2API Prod to migrate alice balance?')
  ).toBeVisible()
  expect(screen.getByText('Balance migration permission')).toBeVisible()
  expect(screen.getByText('Already granted')).toBeVisible()
  expect(screen.getAllByText('New')).toHaveLength(2)
})
