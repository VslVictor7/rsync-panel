import { useBrowse } from '../../generated/api'
import type { BrowseParams } from '../../generated/api'
import { errorMessage } from './errorMessage'

interface Props {
  side: BrowseParams['side']
  path: string
  onNavigate: (path: string) => void
  selection?: { files: string[]; toggle: (name: string) => void }
}

export function FolderPicker({ side, path, onNavigate, selection }: Props) {
  const { data, error, isPending, isFetching, refetch } = useBrowse({ side, path })
  const entries = data?.entries.filter((entry) => entry.kind === 'folder' || selection) ?? []
  const parts = path === '.' ? [] : path.split('/')

  return (
    <fieldset>
      <legend>{side === 'source' ? 'Origem' : 'Destino'}</legend>
      <nav className="breadcrumb" aria-label={`Caminho de ${side === 'source' ? 'origem' : 'destino'}`}>
        <button type="button" onClick={() => onNavigate('.')} disabled={path === '.'}>Raiz</button>
        {parts.map((part, i) => (
          <span key={i}>
            {' / '}
            <button
              type="button"
              disabled={i === parts.length - 1}
              onClick={() => onNavigate(parts.slice(0, i + 1).join('/'))}
            >
              {part}
            </button>
          </span>
        ))}
      </nav>
      <button type="button" disabled={isFetching} onClick={() => void refetch()}>Atualizar lista</button>
      {isPending && <p role="status">Carregando…</p>}
      {error && <p role="alert">{errorMessage(error)}</p>}
      {data && entries.length === 0 && <p>Nenhum item disponível nesta pasta.</p>}
      {entries.length > 0 && (
        <ul className="entries">
          {entries.map(({ name, kind }) => (
            <li key={name}>
              {kind === 'folder' ? (
                <button type="button" onClick={() => onNavigate(path === '.' ? name : `${path}/${name}`)}>
                  {name}/
                </button>
              ) : selection && (
                <label>
                  <input
                    type="checkbox"
                    checked={selection.files.includes(name)}
                    onChange={() => selection.toggle(name)}
                  />
                  {name}
                </label>
              )}
            </li>
          ))}
        </ul>
      )}
    </fieldset>
  )
}
