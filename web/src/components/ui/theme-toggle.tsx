import { useEffect, useState } from 'react'
import { Moon, Sun } from 'lucide-react'
import './theme-toggle.css'

const darkPreference = '(prefers-color-scheme: dark)'

export function ThemeToggle() {
  const root = document.documentElement
  const [dark, setDark] = useState(() => {
    const theme = root.dataset.theme
    return theme ? theme === 'dark' : window.matchMedia(darkPreference).matches
  })

  useEffect(() => {
    const preference = window.matchMedia(darkPreference)
    const sync = () => {
      if (!root.dataset.theme) setDark(preference.matches)
    }
    preference.addEventListener('change', sync)
    sync()
    return () => preference.removeEventListener('change', sync)
  }, [root])

  function toggle() {
    const nextDark = !dark
    root.dataset.theme = nextDark ? 'dark' : 'light'
    setDark(nextDark)

    const background = getComputedStyle(root).backgroundColor
    document.querySelectorAll<HTMLMetaElement>('meta[name="theme-color"]').forEach(meta => {
      meta.content = background
    })
  }

  return (
    <button
      className="theme-toggle"
      type="button"
      aria-label="Тёмная тема"
      aria-pressed={dark}
      title={dark ? 'Включить светлую тему' : 'Включить тёмную тему'}
      onClick={toggle}
    >
      <span className="theme-toggle-thumb" aria-hidden="true" />
      <Sun className="theme-toggle-sun" aria-hidden="true" />
      <Moon className="theme-toggle-moon" aria-hidden="true" />
    </button>
  )
}
