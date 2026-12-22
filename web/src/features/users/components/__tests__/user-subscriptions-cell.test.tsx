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
import assert from 'node:assert/strict'
import { after, test } from 'node:test'

import { Window } from 'happy-dom'
import type React from 'react'

const dom = new Window({ url: 'http://localhost/' })
for (const key of [
  'window',
  'document',
  'navigator',
  'HTMLElement',
  'HTMLInputElement',
  'SVGElement',
  'Node',
  'Element',
  'Event',
  'CustomEvent',
  'MutationObserver',
  'requestAnimationFrame',
  'cancelAnimationFrame',
  'getComputedStyle',
  'localStorage',
  'sessionStorage',
] as const) {
  Object.defineProperty(globalThis, key, {
    configurable: true,
    value: dom[key],
  })
}

const { act } = await import('react')
const { createRoot } = await import('react-dom/client')
const { createInstance } = await import('i18next')
const { I18nextProvider, initReactI18next } = await import('react-i18next')
const { UserSubscriptionsCell } = await import('../user-subscriptions-cell')

const i18n = createInstance()
await i18n.use(initReactI18next).init({
  lng: 'en',
  resources: {
    en: {
      translation: {
        'No Subscription': 'No Subscription',
      },
    },
  },
})
;(
  globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT: boolean }
).IS_REACT_ACT_ENVIRONMENT = true
after(() => dom.close())

async function renderCell(
  subscriptions: React.ComponentProps<
    typeof UserSubscriptionsCell
  >['subscriptions']
) {
  const container = document.createElement('div')
  document.body.append(container)
  const root = createRoot(container)
  await act(async () => {
    root.render(
      <I18nextProvider i18n={i18n}>
        <UserSubscriptionsCell subscriptions={subscriptions} />
      </I18nextProvider>
    )
  })
  return { container, root }
}

test('shows empty state when user has no active subscriptions', async () => {
  const rendered = await renderCell([])
  assert.match(rendered.container.textContent || '', /No Subscription/)
  await act(async () => rendered.root.unmount())
  rendered.container.remove()
})

test('renders each subscription as a soft pill that can wrap', async () => {
  const futureEnd = Math.floor(Date.now() / 1000) + 3600
  const rendered = await renderCell([
    {
      subscription_id: 1,
      plan_id: 10,
      title: '日卡',
      price_amount: 0,
      end_time: futureEnd,
    },
    {
      subscription_id: 2,
      plan_id: 11,
      title: 'Pro',
      price_amount: 9.99,
      end_time: futureEnd,
    },
  ])
  const text = rendered.container.textContent || ''
  assert.match(text, /日卡 \$0\.00/)
  assert.match(text, /Pro \$9\.99/)
  assert.doesNotMatch(text, /No Subscription/)

  const cell = rendered.container.querySelector(
    '[data-slot="user-subscriptions-cell"]'
  )
  assert.ok(cell)
  assert.match(cell?.className || '', /flex-wrap/)
  const badges = rendered.container.querySelectorAll(
    '[data-slot="status-badge"]'
  )
  assert.equal(badges.length, 2)

  await act(async () => rendered.root.unmount())
  rendered.container.remove()
})

test('hides subscriptions that are past end_time', async () => {
  const rendered = await renderCell([
    {
      subscription_id: 1,
      plan_id: 10,
      title: '日卡测试',
      price_amount: 40,
      end_time: 1,
    },
    {
      subscription_id: 2,
      plan_id: 11,
      title: '月卡',
      price_amount: 75,
      end_time: Math.floor(Date.now() / 1000) + 3600,
    },
  ])
  const text = rendered.container.textContent || ''
  assert.doesNotMatch(text, /日卡测试/)
  assert.match(text, /月卡 \$75\.00/)
  const badges = rendered.container.querySelectorAll(
    '[data-slot="status-badge"]'
  )
  assert.equal(badges.length, 1)

  await act(async () => rendered.root.unmount())
  rendered.container.remove()
})

test('treats missing subscriptions field as empty', async () => {
  const rendered = await renderCell(undefined)
  assert.match(rendered.container.textContent || '', /No Subscription/)
  await act(async () => rendered.root.unmount())
  rendered.container.remove()
})

test('shows a paused subscription past its original end time with a paused marker', async () => {
  const rendered = await renderCell([
    {
      subscription_id: 3,
      plan_id: 12,
      title: '周卡',
      price_amount: 20,
      // 已暂停的订阅不会过期，即使原到期时间已过也应显示。
      end_time: Math.floor(Date.now() / 1000) - 3600,
      paused: true,
    },
  ])
  const text = rendered.container.textContent || ''
  assert.equal(text, '周卡 · Paused $20.00')

  await act(async () => rendered.root.unmount())
  rendered.container.remove()
})
