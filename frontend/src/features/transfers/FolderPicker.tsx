import type { UseQueryResult } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import type { BrowseParams, ErrorModel, FoldersOutputBody } from '../../generated/api'
import { errorMessage } from './errorMessage'

interface Props {
  side: BrowseParams['side']
  path: string
  listing: Pick<UseQueryResult<FoldersOutputBody, ErrorModel>, 'data' | 'error' | 'isPending' | 'isFetching' | 'refetch'>
  onNavigate: (path: string) => void
  selection?: { files: string[]; toggle: (name: string) => void }
  footer: ReactNode
}

export function FolderPicker({ side, path, listing, onNavigate, selection, footer }: Props) {
  const { data, error, isPending, isFetching, refetch } = listing
  const entries = data?.entries
    .filter((entry) => side === 'source' || entry.kind === 'folder')
    .sort((a, b) => Number(b.kind === 'folder') - Number(a.kind === 'folder'))
  const isSource = side === 'source'
  const title = isSource ? 'Origem' : 'Destino'
  const root = isSource ? 'Downloads' : 'Mídia'
  const parts = path === '.' ? [] : path.split('/')
  const crumbs = [root, ...parts]

  return (
    <section className="folder-picker" aria-labelledby={`${side}-title`}>
      <header className="pane-heading">
        <h2 id={`${side}-title`}>{title}</h2>
        <span>{isSource ? 'Somente leitura' : 'Local da cópia'}</span>
      </header>
      <div className="pane-toolbar">
        <button type="button" disabled={path === '.'} onClick={() => onNavigate(parts.slice(0, -1).join('/') || '.')}>
          <span aria-hidden="true">↑ </span>Subir um nível
        </button>
        <button type="button" disabled={isFetching} onClick={() => void refetch()}>
          <span aria-hidden="true">↻ </span>Atualizar
        </button>
      </div>
      <nav className="breadcrumb" aria-label={`Caminho: ${title}`}>
        {crumbs.map((part, i) => (
          <span key={i}>
            {i > 0 && <span className="crumb-divider" aria-hidden="true">›</span>}
            {i === crumbs.length - 1
              ? <span aria-current="location">{part}</span>
              : <button type="button" onClick={() => onNavigate(parts.slice(0, i).join('/') || '.')}>{part}</button>}
          </span>
        ))}
      </nav>
      <div className="list-heading" aria-hidden="true">Nome</div>
      <div className="list-body">
        {isPending && <p role="status">Carregando pasta…</p>}
        {error && (
          <div className="listing-error">
            <p role="alert">{errorMessage(error)}</p>
            {path !== '.' && <button type="button" onClick={() => onNavigate('.')}>Voltar à raiz</button>}
          </div>
        )}
        {entries?.length === 0 && <p>{isSource ? 'Esta pasta está vazia.' : 'Não há subpastas neste local.'}</p>}
        {!!entries?.length && (
          <ul className="entries" aria-label={`Conteúdo: ${title}`}>
            {entries.map(({ name, kind }) => (
              <li key={name}>
                {kind === 'folder' ? (
                  <button className="entry" type="button" onClick={() => onNavigate(path === '.' ? name : `${path}/${name}`)}>
                    <span className="item-icon folder-icon" aria-hidden="true" />
                    {name}
                  </button>
                ) : selection ? (
                  <label className="entry" data-selected={selection.files.includes(name)}>
                    <input
                      type="checkbox"
                      checked={selection.files.includes(name)}
                      onChange={() => selection.toggle(name)}
                    />
                    <span className="item-icon file-icon" aria-hidden="true" />
                    {name}
                  </label>
                ) : (
                  <span className="entry">
                    <span className="item-icon file-icon" aria-hidden="true" />
                    {name}
                  </span>
                )}
              </li>
            ))}
          </ul>
        )}
      </div>
      <div className="pane-footer">{footer}</div>
    </section>
  )
}
