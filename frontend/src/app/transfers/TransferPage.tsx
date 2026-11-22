import { CopyPanel } from '../../features/transfers/CopyPanel'

export function TransferPage() {
  return (
    <main className="explorer">
      <header className="window-title">
        <span className="item-icon folder-icon" aria-hidden="true" />
        <h1>Painel rsync</h1>
      </header>
      <CopyPanel />
    </main>
  )
}
