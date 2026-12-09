import { useState } from 'react'
import {
  DeleteOutline,
  GridView,
  Logout,
  Settings as SettingsIcon,
} from '@mui/icons-material'
import { Brand, Feedback, Intro } from '@/components/ui/workspace'
import { ThemeToggle } from '@/components/ui/theme-toggle'
import { Files } from './files'
import { useWorkspaceNavigation } from './navigation'
import { PasswordSettings } from './password-settings'
import { RecoveryStatus } from './recovery-status'
import { TelegramSettings } from './telegram-settings'
import { TotpSettings } from './totp-settings'
import { Trash } from './trash'

export function Dashboard({
  email,
  onLogout,
}: {
  email: string
  onLogout: () => void
}) {
  const navigation = useWorkspaceNavigation()
  const { tab, setTab } = navigation
  const [logoutError, setLogoutError] = useState('')
  const logout = async () => {
    try {
      await onLogout()
    } catch (e) {
      setLogoutError((e as Error).message)
    }
  }
  return (
    <div className="app">
      <aside className="sidebar">
        <Brand />
        <div className="mobile-brand">
          <span className="brand-mark">P</span>Pentaract
        </div>
        <nav className="nav" aria-label="Основная навигация">
          <button
            aria-current={tab === 'files' ? 'page' : undefined}
            onClick={() => setTab('files')}
          >
            <GridView />
            Файлы
          </button>
          <button
            aria-current={tab === 'trash' ? 'page' : undefined}
            onClick={() => setTab('trash')}
          >
            <DeleteOutline />
            Корзина
          </button>
          <button
            aria-current={tab === 'settings' ? 'page' : undefined}
            onClick={() => setTab('settings')}
          >
            <SettingsIcon />
            Настройки
          </button>
        </nav>
      </aside>
      <main className="main">
        <div className="page">
          <header className="topbar">
            <span className="topbar-label">Pentaract</span>
            <div className="topbar-user">
              <span className="topbar-email">{email}</span>
              <span className="avatar" aria-hidden="true">
                {email.slice(0, 2).toUpperCase()}
              </span>
              <ThemeToggle />
              <button
                className="logout-btn"
                onClick={logout}
                aria-label="Выйти"
              >
                <Logout />
                Выйти
              </button>
            </div>
          </header>
          {logoutError && <Feedback>{logoutError}</Feedback>}
        </div>
        {tab === 'files' ? (
          <Files
            parents={navigation.parents}
            setParents={navigation.setParents}
            search={navigation.search}
            setSearch={navigation.setSearch}
          />
        ) : tab === 'trash' ? (
          <Trash />
        ) : (
          <section className="page">
            <Intro title="Настройки" action={<RecoveryStatus />} />
            <div className="settings-panels">
              <PasswordSettings />
              <TotpSettings />
              <TelegramSettings />
            </div>
          </section>
        )}
      </main>
    </div>
  )
}
