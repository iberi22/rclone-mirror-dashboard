import { useCallback, useEffect, useMemo, useState } from 'react'

type Folder = { name: string; local: number; remote: number; pct: number; missing: number; extra: number }
type Account = { email: string; quotaUsed: number; quotaTotal: number; quotaFree: number; error?: string }
type Status = {
  overall: number
  folders: Folder[]
  running: boolean
  paused: boolean
  pid: number
  updated: number
  log: string[]
  errors: number
  pending: number
  account: Account
}

const GB = 1073741824
const MB = 1048576

function fmt(bytes: number) {
  if (bytes >= GB) return `${(bytes / GB).toFixed(2)} GB`
  return `${(bytes / MB).toFixed(1)} MB`
}

function barColor(pct: number) {
  return pct >= 99 ? 'var(--color-accent)' : pct >= 80 ? 'var(--color-warn)' : 'var(--color-bad)'
}

function Ring({ value, size = 118 }: { value: number; size?: number }) {
  const stroke = 9
  const r = (size - stroke) / 2
  const c = 2 * Math.PI * r
  const off = c - (Math.min(100, value) / 100) * c
  const color = value >= 99 ? 'var(--color-accent)' : value >= 80 ? 'var(--color-warn)' : 'var(--color-bad)'
  return (
    <div className="relative grid place-items-center" style={{ width: size, height: size }}>
      <svg width={size} height={size} className="-rotate-90">
        <circle cx={size / 2} cy={size / 2} r={r} stroke="#1f1f24" strokeWidth={stroke} fill="none" />
        <circle cx={size / 2} cy={size / 2} r={r} stroke={color} strokeWidth={stroke} fill="none"
          strokeLinecap="round" strokeDasharray={c} strokeDashoffset={off}
          style={{ transition: 'stroke-dashoffset 800ms cubic-bezier(.2,.7,.2,1)' }} />
      </svg>
      <div className="absolute text-center">
        <div className="text-[26px] font-semibold leading-none tracking-tight">{value}%</div>
        <div className="mt-1 text-[10px] muted">mirrored</div>
      </div>
    </div>
  )
}

function Pill({ tone, children }: { tone: 'ok' | 'warn' | 'bad' | 'info'; children: React.ReactNode }) {
  const map = {
    ok: 'text-emerald-300 border-emerald-500/30 bg-emerald-500/10',
    warn: 'text-amber-300 border-amber-500/30 bg-amber-500/10',
    bad: 'text-red-300 border-red-500/30 bg-red-500/10',
    info: 'text-sky-300 border-sky-500/30 bg-sky-500/10',
  } as const
  return <span className={`inline-flex items-center gap-1.5 rounded-full border px-2 py-0.5 text-[10px] font-medium ${map[tone]}`}>{children}</span>
}

type Tab = 'overview' | 'folders' | 'activity' | 'health'

export default function App() {
  const [status, setStatus] = useState<Status | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [tab, setTab] = useState<Tab>('overview')

  const load = useCallback(async () => {
    try {
      const r = await fetch('/api/status')
      if (!r.ok) throw new Error(`HTTP ${r.status}`)
      setStatus(await r.json())
      setError(null)
    } catch (e) {
      setError(String(e))
    }
  }, [])

  useEffect(() => {
    load()
    const t = setInterval(load, 10_000)
    return () => clearInterval(t)
  }, [load])

  const act = async (action: string) => {
    try {
      await fetch('/api/action', { method: 'POST', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ action }) })
      await new Promise((r) => setTimeout(r, 700))
      await load()
    } finally {
    }
  }

  const folders = useMemo(() => status?.folders ?? [], [status])
  const done = folders.filter((f) => f.pct >= 99).length
  const worst = useMemo(() => [...folders].sort((a, b) => a.pct - b.pct)[0], [folders])
  const acc = status?.account
  const quotaPct = acc && acc.quotaTotal > 0 ? Math.round((100 * acc.quotaUsed) / acc.quotaTotal) : 0

  const Tabs = (
    <div className="grid grid-cols-4 gap-1 rounded-xl border border-[var(--color-border)] bg-[var(--color-card)] p-1">
      {(['overview', 'folders', 'activity', 'health'] as Tab[]).map((t) => (
        <button key={t} onClick={() => setTab(t)}
          className={`rounded-lg px-2 py-1.5 text-[11px] font-medium capitalize transition-colors ${
            tab === t ? 'bg-[var(--color-muted)] text-[var(--color-foreground)]' : 'muted hover:text-[var(--color-foreground)]'
          }`}>
          {t}
        </button>
      ))}
    </div>
  )

  return (
    <div className="mx-auto flex h-full w-full max-w-[440px] flex-col gap-3 px-3 py-3">
      {/* Top: health + account */}
      <header className="card p-4">
        <div className="flex items-center justify-between">
          <div className="flex items-center gap-2">
            <div className="grid h-8 w-8 place-items-center rounded-xl border border-[var(--color-border)] bg-[var(--color-muted)]">
              <svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" className="text-emerald-400">
                <path d="M21 12a9 9 0 1 1-3-6.7" /><path d="M21 3v6h-6" />
              </svg>
            </div>
            <div>
              <div className="text-[13px] font-semibold tracking-tight">rclone · mirror</div>
              <div className="text-[10px] muted">push only · agent-first</div>
            </div>
          </div>
          <div className="flex items-center gap-1.5">
            <Pill tone={status?.running ? (status.paused ? 'warn' : 'ok') : 'info'}>
              <span className={`h-1.5 w-1.5 rounded-full ${status?.running ? (status.paused ? 'bg-amber-400' : 'bg-emerald-400 pulse') : 'bg-sky-400'}`} />
              {status?.running ? (status.paused ? 'paused' : 'active') : 'idle'}
            </Pill>
            <button onClick={() => act('refresh')} title="Recalcular"
              className="grid h-7 w-7 place-items-center rounded-lg border border-[var(--color-border)] bg-[var(--color-card)] hover:bg-[var(--color-muted)]">
              <svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round">
                <path d="M21 12a9 9 0 1 1-3-6.7" /><path d="M21 3v6h-6" />
              </svg>
            </button>
            <button onClick={() => act(status?.running ? (status.paused ? 'resume' : 'pause') : 'sync')}
              className="rounded-lg border border-[var(--color-border)] bg-[var(--color-card)] px-2 py-1 text-[10px] font-medium hover:bg-[var(--color-muted)]">
              {status?.running ? (status.paused ? 'Resume' : 'Pause') : 'Sync'}
            </button>
            <button onClick={() => act('close')} title="Close panel (reopen from the bar)"
              className="grid h-7 w-7 place-items-center rounded-lg border border-[var(--color-border)] bg-[var(--color-card)] text-[13px] leading-none hover:bg-[var(--color-muted)]">
              ×
            </button>
          </div>
        </div>

        {/* Account + quota */}
        <div className="mt-3 rounded-xl border border-[var(--color-border)] bg-[var(--color-muted)]/40 p-2.5">
          <div className="flex items-center justify-between gap-2">
            <div className="flex min-w-0 items-center gap-2">
              <span className="grid h-5 w-5 shrink-0 place-items-center rounded-full bg-emerald-500/15 text-[10px] font-semibold text-emerald-300">G</span>
              <span className="truncate text-[11px]">{acc?.email || acc?.error || 'account unavailable'}</span>
            </div>
            <span className="shrink-0 text-[10px] muted">{acc && acc.quotaTotal > 0 ? `${fmt(acc.quotaFree)} free` : ''}</span>
          </div>
          {acc && acc.quotaTotal > 0 && (
            <>
              <div className="bar mt-2"><span style={{ width: `${quotaPct}%`, background: quotaPct > 90 ? 'var(--color-bad)' : 'var(--color-info)' }} /></div>
              <div className="mt-1 flex justify-between text-[9px] muted">
                <span>{fmt(acc.quotaUsed)} used</span><span>{fmt(acc.quotaTotal)} total</span>
              </div>
            </>
          )}
        </div>

        {/* Health strip */}
        <div className="mt-2 grid grid-cols-3 gap-1.5 text-[10px]">
          <div className="rounded-lg border border-[var(--color-border)] bg-[var(--color-muted)]/30 px-2 py-1.5">
            <div className="muted">Process</div>
            <div className="mt-0.5 font-medium">{status?.running ? (status.paused ? 'paused' : `pid ${status.pid}`) : 'detenido'}</div>
          </div>
          <div className="rounded-lg border border-[var(--color-border)] bg-[var(--color-muted)]/30 px-2 py-1.5">
            <div className="muted">Errors</div>
            <div className={`mt-0.5 font-medium ${status && status.errors > 0 ? 'text-red-300' : ''}`}>{status?.errors ?? 0}</div>
          </div>
          <div className="rounded-lg border border-[var(--color-border)] bg-[var(--color-muted)]/30 px-2 py-1.5">
            <div className="muted">Measured</div>
            <div className="mt-0.5 font-medium">{status ? new Date(status.updated * 1000).toLocaleTimeString('es-CL', { hour: '2-digit', minute: '2-digit' }) : '—'}</div>
          </div>
        </div>
      </header>

      {Tabs}

      {error && <div className="rounded-xl border border-red-500/30 bg-red-500/10 px-3 py-2 text-[11px] text-red-300">API: {error}</div>}

      {/* Tab content */}
      <main className="min-h-0 flex-1 overflow-y-auto pr-0.5">
        {tab === 'overview' && (
          <div className="space-y-3">
            <div className="card flex items-center gap-4 p-4">
              <Ring value={status?.overall ?? 0} />
              <div className="min-w-0 flex-1">
                <div className="text-[10px] muted">Pending upload</div>
                <div className="text-[20px] font-semibold tracking-tight">{fmt(status?.pending ?? 0)}</div>
                <div className="mt-2 flex flex-wrap gap-1.5">
                  <Pill tone={done === folders.length ? 'ok' : 'warn'}>{done}/{folders.length} complete</Pill>
                  {worst && <Pill tone="info">worst: {worst.name} {worst.pct}%</Pill>}
                </div>
              </div>
            </div>
            <div className="space-y-2">
              {folders.slice(0, 6).map((f) => (
                <article key={f.name} className="card px-3 py-2.5">
                  <div className="flex items-center justify-between text-[11px]">
                    <span className="font-medium">{f.name}</span>
                    <span className="tabular-nums">{f.pct}%</span>
                  </div>
                  <div className="bar mt-1.5"><span style={{ width: `${Math.min(100, f.pct)}%`, background: barColor(f.pct) }} /></div>
                  <div className="mt-1 flex justify-between text-[9px] muted">
                    <span>{fmt(f.remote)} / {fmt(f.local)}</span>
                    <span>{f.missing > 0 ? `missing ${fmt(f.missing)}` : f.extra > 0 ? `+${fmt(f.extra)} extra in Drive` : 'up to date'}</span>
                  </div>
                </article>
              ))}
              {folders.length > 6 && (
                <button onClick={() => setTab('folders')} className="w-full rounded-xl border border-[var(--color-border)] bg-[var(--color-card)] py-2 text-[10px] muted hover:bg-[var(--color-muted)]">
                  view all {folders.length} folders
                </button>
              )}
            </div>
          </div>
        )}

        {tab === 'folders' && (
          <div className="space-y-2">
            {folders.map((f) => (
              <article key={f.name} className="card px-3 py-2.5">
                <div className="flex items-center justify-between text-[11px]">
                  <span className="font-medium">{f.name}</span>
                  <span className="tabular-nums">{f.pct}%</span>
                </div>
                <div className="bar mt-1.5"><span style={{ width: `${Math.min(100, f.pct)}%`, background: barColor(f.pct) }} /></div>
                <div className="mt-1 flex justify-between text-[9px] muted">
                  <span>{fmt(f.remote)} / {fmt(f.local)}</span>
                  <span>{f.missing > 0 ? `missing ${fmt(f.missing)}` : f.extra > 0 ? `+${fmt(f.extra)} extra in Drive` : 'up to date'}</span>
                </div>
              </article>
            ))}
          </div>
        )}

        {tab === 'activity' && (
          <div className="card p-3">
            <div className="space-y-1 font-mono text-[9.5px] leading-4">
              {(status?.log ?? []).slice(-28).map((l, i) => (
                <div key={i} className="truncate text-zinc-400"><span className="text-zinc-600">›</span> {l}</div>
              ))}
              {(!status?.log || status.log.length === 0) && <div className="muted">Sin actividad.</div>}
            </div>
          </div>
        )}

        {tab === 'health' && (
          <div className="card p-3">
            <ul className="space-y-2 text-[11px]">
              <li className="flex justify-between"><span className="muted">Drive account</span><span className="max-w-[220px] truncate">{acc?.email || '—'}</span></li>
              <li className="flex justify-between"><span className="muted">Storage used</span><span>{acc && acc.quotaTotal > 0 ? `${fmt(acc.quotaUsed)} / ${fmt(acc.quotaTotal)}` : '—'}</span></li>
              <li className="flex justify-between"><span className="muted">rclone process</span><span>{status?.running ? (status.paused ? 'paused' : `pid ${status.pid}`) : 'detenido'}</span></li>
              <li className="flex justify-between"><span className="muted">Errors (log)</span><span className={status && status.errors > 0 ? 'text-red-300' : ''}>{status?.errors ?? 0}</span></li>
              <li className="flex justify-between"><span className="muted">Last measured</span><span>{status ? new Date(status.updated * 1000).toLocaleString('es-CL') : '—'}</span></li>
              <li className="flex justify-between"><span className="muted">Agent</span><span className="text-emerald-300">MCP · 45 tools</span></li>
              <li className="flex justify-between"><span className="muted">Mode</span><span>push only (no two-way)</span></li>
              {acc?.error && <li className="text-[10px] text-red-300">cuenta: {acc.error}</li>}
            </ul>
          </div>
        )}
      </main>

      <footer className="flex items-center justify-between text-[9px] muted">
        <span>data: 15 min cache · real rclone</span>
        <span>{status?.running ? 'sync running' : 'idle'}</span>
      </footer>
    </div>
  )
}
