import { useEffect } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { api, scheduleSessionExpiry, setCSRF } from './api'
import { Login } from './auth'
import { Setup } from './setup'
import { Dashboard } from './dashboard'
import { SharedFilePage } from './shares'

type Session = { email: string; csrf_token: string; expires_at: string }

export function App() {
  return location.pathname === '/s/' ? <SharedFilePage /> : <OwnerApp />
}
function OwnerApp() {
  const queryClient = useQueryClient()
  const setup = useQuery({
    queryKey: ['setup'],
    queryFn: () => api<{ configured: boolean }>('/setup/status'),
  })
  const session = useQuery({
    queryKey: ['session'],
    queryFn: async () => {
      const value = await api<Session>('/auth/session')
      setCSRF(value.csrf_token)
      return value
    },
    retry: false,
    enabled: setup.data?.configured === true,
  })
  useEffect(() => {
    if (!session.data?.expires_at) return
    return scheduleSessionExpiry(session.data.expires_at)
  }, [session.data?.expires_at])
  if (setup.isLoading || session.isLoading)
    return <div className="loading">Загрузка Pentaract…</div>
  if (setup.isError)
    return (
      <div className="loading" role="alert">
        Не удалось проверить настройки приложения.
      </div>
    )
  if (!setup.data?.configured)
    return (
      <Setup
        onDone={() => {
          setup.refetch()
          session.refetch()
        }}
      />
    )
  if (!session.data) return <Login onDone={() => session.refetch()} />
  return (
    <Dashboard
      email={session.data.email}
      onLogout={async () => {
        await api('/auth/session', { method: 'DELETE' })
        setCSRF('')
        queryClient.clear()
        location.reload()
      }}
    />
  )
}
