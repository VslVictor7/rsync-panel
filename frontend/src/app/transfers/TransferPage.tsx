import { CopyPanel } from '../../features/transfers/CopyPanel'

export function TransferPage() {
  return (
    <main>
      <h1>Painel rsync</h1>
      <p>Copie pastas ou arquivos entre os dois destinos NFS. A origem não será alterada.</p>
      <CopyPanel />
    </main>
  )
}
