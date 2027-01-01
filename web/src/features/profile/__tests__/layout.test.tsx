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

For commercial licensing, please contact [REDACTED]
*/
import { cleanup, render, screen } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { Profile } from '../index'

const mocks = vi.hoisted(() => ({
  status: null as Record<string, unknown> | null,
  sidebarSettings: false,
}))

vi.mock('@/components/layout', () => ({
  Main: ({ children }: { children: ReactNode }) => <div>{children}</div>,
}))

vi.mock('@/components/page-transition', () => ({
  CardStaggerContainer: ({
    children,
    className,
  }: {
    children: ReactNode
    className?: string
  }) => <div className={className}>{children}</div>,
  CardStaggerItem: ({ children }: { children: ReactNode }) => (
    <div>{children}</div>
  ),
}))

vi.mock('@/hooks/use-status', () => ({
  useStatus: () => ({ status: mocks.status }),
}))

vi.mock('@/stores/auth-store', () => ({
  useAuthStore: (
    selector: (state: {
      auth: { user: { permissions: { sidebar_settings: boolean } } }
    }) => unknown
  ) =>
    selector({
      auth: {
        user: { permissions: { sidebar_settings: mocks.sidebarSettings } },
      },
    }),
}))

vi.mock('../hooks', () => ({
  useProfile: () => ({
    profile: undefined,
    loading: false,
    refreshProfile: vi.fn(),
  }),
}))

vi.mock('../components/profile-header', () => ({
  ProfileHeader: () => <div data-testid='profile-header' />,
}))
vi.mock('../components/profile-settings-card', () => ({
  ProfileSettingsCard: () => <div data-testid='settings-card' />,
}))
vi.mock('../components/language-preferences-card', () => ({
  LanguagePreferencesCard: () => <div data-testid='language-card' />,
}))
vi.mock('../components/checkin-calendar-card', () => ({
  CheckinCalendarCard: () => <div data-testid='checkin-card' />,
}))
vi.mock('../components/sidebar-modules-card', () => ({
  SidebarModulesCard: () => <div data-testid='sidebar-card' />,
}))

afterEach(() => {
  cleanup()
  mocks.status = null
  mocks.sidebarSettings = false
})

function profileGrid() {
  const grid = screen.getByTestId('settings-card').closest('div.grid')
  expect(grid).not.toBeNull()
  return grid as HTMLElement
}

describe('profile layout', () => {
  it('uses one column when check-in and sidebar modules are unavailable', () => {
    mocks.status = { checkin_enabled: false }
    mocks.sidebarSettings = false
    render(<Profile />)

    expect(screen.queryByTestId('checkin-card')).not.toBeInTheDocument()
    expect(screen.queryByTestId('sidebar-card')).not.toBeInTheDocument()
    expect(profileGrid()).not.toHaveClass(
      'xl:grid-cols-[minmax(0,1fr)_minmax(360px,0.46fr)]'
    )
  })

  it('keeps the right column when check-in is enabled', () => {
    mocks.status = { checkin_enabled: true }
    mocks.sidebarSettings = false
    render(<Profile />)

    expect(screen.getByTestId('checkin-card')).toBeInTheDocument()
    expect(screen.queryByTestId('sidebar-card')).not.toBeInTheDocument()
    expect(profileGrid()).toHaveClass(
      'xl:grid-cols-[minmax(0,1fr)_minmax(360px,0.46fr)]'
    )
  })

  it('keeps the right column when sidebar modules are configurable', () => {
    mocks.status = { checkin_enabled: false }
    mocks.sidebarSettings = true
    render(<Profile />)

    expect(screen.queryByTestId('checkin-card')).not.toBeInTheDocument()
    expect(screen.getByTestId('sidebar-card')).toBeInTheDocument()
    expect(profileGrid()).toHaveClass(
      'xl:grid-cols-[minmax(0,1fr)_minmax(360px,0.46fr)]'
    )
  })

  it('hides the right column when sidebar modules have no status', () => {
    mocks.status = null
    mocks.sidebarSettings = true
    render(<Profile />)

    expect(screen.queryByTestId('sidebar-card')).not.toBeInTheDocument()
    expect(profileGrid()).not.toHaveClass(
      'xl:grid-cols-[minmax(0,1fr)_minmax(360px,0.46fr)]'
    )
  })
})
