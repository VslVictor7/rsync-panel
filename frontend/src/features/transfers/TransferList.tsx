import type { UseQueryResult } from '@tanstack/react-query'
import { useState } from 'react'
import { useJobHistory } from '../../generated/api'
import type { ActiveJobs, Job } from '../../generated/api'
import { errorMessage } from './errorMessage'

const labels = {
  queued: 'Na fila',
  running: 'Copiando',
  succeeded: 'Concluída',
  failed: 'Falhou',
  interrupted: 'Interrompida',
}

export function TransferList({ active }: { active: Pick<UseQueryResult<ActiveJobs, unknown>, 'data' | 'error' | 'isPending'> }) {
  const [expanded, setExpanded] = useState(false)
  const [pages, setPages] = useState<number[]>([])
  const before = pages.at(-1)
  const history = useJobHistory(before ? { before } : {}, {
    query: { refetchInterval: !before ? 5000 : false },
  })
  const latest = history.data?.jobs[0]
  const jobs = active.data?.jobs ?? []

  return (
    <section className="copy-status" aria-labelledby="transfer-title">
      <h2 id="transfer-title">Transferências</h2>
      {active.error != null && <p role="alert">{errorMessage(active.error)}</p>}
      {active.isPending && <p role="status">Consultando…</p>}
      {jobs.map((job) => <TransferRow key={job.id} job={job} />)}
      {active.data && jobs.length === 0 && <p>Nenhuma cópia em andamento ou na fila.</p>}
      <details className="transfer-history" onToggle={(event) => {
        setExpanded(event.currentTarget.open)
        if (!event.currentTarget.open) setPages([])
      }}>
        <summary>
          Histórico
          {!expanded && latest && <> · Última cópia: {labels[latest.state].toLowerCase()} — <code>{latest.destination}/</code></>}
        </summary>
        {history.isFetching && !history.data && <p role="status">Consultando histórico…</p>}
        {history.error && <p role="alert">{errorMessage(history.error)}</p>}
        {history.data?.jobs.length === 0 && <p>Nenhuma cópia registrada.</p>}
        {history.data?.jobs.map((job) => <TransferRow key={job.id} job={job} />)}
        {(before || history.data?.next) && (
          <div className="history-pages">
            <button type="button" disabled={!before} onClick={() => setPages((previous) => previous.slice(0, -1))}>Mais recentes</button>
            <button type="button" disabled={!history.data?.next} onClick={() => {
              const next = history.data?.next
              if (next) setPages((previous) => [...previous, next])
            }}>Mais antigas</button>
          </div>
        )}
      </details>
    </section>
  )
}

function TransferRow({ job }: { job: Job }) {
  const items = job.folders ?? job.files ?? []
  const completed = job.completedFolders ?? 0
  const activeFolder = job.folders?.[completed]
  const failed = job.state === 'failed' || job.state === 'interrupted'
  const created = new Date(job.createdAt)

  return (
    <article className="transfer-row">
      <p>
        <strong>{labels[job.state]}</strong>
        {' — '}<code>Mídia/{job.destination === '.' ? '' : `${job.destination}/`}</code>
      </p>
      <p className="transfer-meta">
        <time dateTime={job.createdAt}>{created.toLocaleString('pt-BR')}</time>
        {' · '}<code>Downloads/{job.source === '.' ? '' : `${job.source}/`}</code>
      </p>
      {job.folders && job.state !== 'queued' && (
        <p>
          {completed} de {job.folders.length} {job.folders.length === 1 ? 'pasta concluída' : 'pastas concluídas'}.
          {activeFolder && job.state === 'running' && <> Copiando <strong>{activeFolder}</strong>.</>}
        </p>
      )}
      {job.state === 'running' && (
        <div className="progress">
          <progress aria-label="Progresso da cópia" max={100} value={job.progress} />
          <span>{job.progress}%</span>
        </div>
      )}
      {job.error && <p role="alert">{job.error}</p>}
      {items.length > 0 && (
        <details open={failed && !!job.folders ? true : undefined}>
          <summary>Itens selecionados ({items.length})</summary>
          <ul className="copy-paths">
            {items.map((name, index) => (
              <li key={name}>
                {name}
                {job.folders && (
                  index < completed ? ' — Concluída'
                    : index > completed || job.state === 'queued' ? ' — Não iniciada'
                      : ` — ${labels[job.state]}`
                )}
              </li>
            ))}
          </ul>
        </details>
      )}
    </article>
  )
}
