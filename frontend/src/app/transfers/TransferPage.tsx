import { useState } from 'react'
import { CopyPanel } from '../../features/transfers/CopyPanel'

type Theme = 'system' | 'light' | 'dark'
const themeKey = 'rsync-panel.theme'

function restoreTheme(): Theme {
  try {
    const saved = localStorage.getItem(themeKey)
    if (saved === 'light' || saved === 'dark') return saved
  } catch {
    // The system preference still works without browser storage.
  }
  return 'system'
}

export function TransferPage() {
  const [theme, setTheme] = useState(restoreTheme)

  function changeTheme(value: Theme) {
    setTheme(value)
    try {
      localStorage.setItem(themeKey, value)
    } catch {
      // A blocked localStorage should not prevent changing the theme.
    }
  }

  return (
    <div className="desktop" data-theme={theme}>
      <main className="explorer">
        <header className="window-title">
          <span className="item-icon folder-icon" aria-hidden="true" />
          <h1>Painel rsync</h1>
          <label className="theme-picker">
            Tema
            <select value={theme} onChange={(event) => changeTheme(event.target.value as Theme)}>
              <option value="system">Sistema</option>
              <option value="light">Claro</option>
              <option value="dark">Escuro</option>
            </select>
          </label>
        </header>
        <CopyPanel />
      </main>
    </div>
  )
}
