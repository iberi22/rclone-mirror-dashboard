import { useCallback, useEffect, useMemo, useState } from 'react'

type Folder = {
  name: string; local: number; remote: number; pct: number; missing: number; extra: number; unmeasured?: boolean
  lastSync: number; pending: boolean; pendingKnown: boolean; measured: number; stale: boolean
}
type Loop = { phase: 'idle' | 'full' | 'changes'; nextFull: number; tick: number; updated: number; alive: boolean }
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
  mirrorId: string
  mirrorName: string
  pendingFolders: string[] | null
  loop?: Loop
}

const GB = 1073741824
const MB = 1048576

function fmt(bytes: number) {
  if (bytes >= GB) return `${(bytes / GB).toFixed(2)} GB`
  return `${(bytes / MB).toFixed(1)} MB`
}


function hhmm(epoch: number) {
  return epoch > 0 ? new Date(epoch * 1000).toLocaleTimeString('es-CL', { hour: '2-digit', minute: '2-digit' }) : '—'
}

function ago(epoch: number) {
  if (!epoch) return 'nunca'
  const s = Math.max(0, Math.round(Date.now() / 1000 - epoch))
  if (s < 90) return `hace ${s}s`
  if (s < 5400) return `hace ${Math.round(s / 60)} min`
  return `hace ${Math.round(s / 3600)} h`
}

// One status line per folder. Pending local changes win over the byte totals:
// a folder can be "100%" by size and still have edited files not uploaded.
function folderNote(f: Folder) {
  if (f.pending) return 'se sube en el próximo minuto'
  if (f.unmeasured) return 'not measured'
  if (f.stale) return 'tamaños de antes del último sync'
  if (f.missing > 0) return `missing ${fmt(f.missing)}`
  if (f.extra > 0) return `+${fmt(f.extra)} extra in Drive`
  return 'up to date'
}

function FolderCard({ f }: { f: Folder }) {
  return (
    <article className="card px-3 py-2.5">
      <div className="flex items-center justify-between text-[11px]">
        <span className="font-medium">{f.name}</span>
        {f.pending
          ? <Pill tone="warn">por subir</Pill>
          : <span className="tabular-nums">{f.unmeasured ? '?' : `${f.pct}%`}</span>}
      </div>
      <div className="bar mt-1.5"><span style={{ width: `${f.unmeasured ? 0 : Math.min(100, f.pct)}%`, background: f.pending ? 'var(--color-warn)' : barColor(f.pct) }} /></div>
      <div className="mt-1 flex justify-between text-[9px] muted">
        <span>{fmt(f.remote)} / {fmt(f.local)} · sync {ago(f.lastSync)}</span>
        <span className={f.pending ? 'text-amber-300' : ''}>{folderNote(f)}</span>
      </div>
    </article>
  )
}

function maskEmail(email: string) {
  const at = email.indexOf('@')
  if (at < 0) return email
  const local = email.slice(0, at)
  const domain = email.slice(at + 1)
  const keep = Math.min(4, Math.max(2, local.length - 1))
  return `${local.slice(0, keep)}•••@${domain}`
}

function barColor(pct: number) {
  if (pct < 0) return 'var(--color-muted-foreground)'
  return pct >= 99 ? 'var(--color-accent)' : pct >= 80 ? 'var(--color-warn)' : 'var(--color-bad)'
}

// With local changes not yet uploaded the byte % is not the truth (edits barely
// move folder totals), so the ring shows how many folders are waiting instead.
function Ring({ value, pending = 0, size = 118 }: { value: number; pending?: number; size?: number }) {
  const stroke = 9
  const r = (size - stroke) / 2
  const c = 2 * Math.PI * r
  const off = c - (Math.min(100, value) / 100) * c
  const color = pending > 0 ? 'var(--color-warn)' : value >= 99 ? 'var(--color-accent)' : value >= 80 ? 'var(--color-warn)' : 'var(--color-bad)'
  return (
    <div className="relative grid place-items-center" style={{ width: size, height: size }}>
      <svg width={size} height={size} className="-rotate-90">
        <circle cx={size / 2} cy={size / 2} r={r} stroke="#1f1f24" strokeWidth={stroke} fill="none" />
        <circle cx={size / 2} cy={size / 2} r={r} stroke={color} strokeWidth={stroke} fill="none"
          strokeLinecap="round" strokeDasharray={c} strokeDashoffset={off}
          style={{ transition: 'stroke-dashoffset 800ms cubic-bezier(.2,.7,.2,1)' }} />
      </svg>
      <div className="absolute text-center">
        {pending > 0 ? (
          <>
            <div className="text-[26px] font-semibold leading-none tracking-tight text-amber-300">↑{pending}</div>
            <div className="mt-1 text-[10px] muted">{pending === 1 ? 'carpeta por subir' : 'carpetas por subir'}</div>
          </>
        ) : (
          <>
            <div className="text-[26px] font-semibold leading-none tracking-tight">{value}%</div>
            <div className="mt-1 text-[10px] muted">mirrored</div>
          </>
        )}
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

type Mirror = {
  id: string; name: string; remoteName: string; root: string; remoteDir: string
  filter: string; script: string; log: string; cache: string; folders: string[]; ttlSeconds: number
}
type AppConfig = { active: string; mirrors: Mirror[] }
type ConnectJob = { state: string; name: string; url: string; message: string; started: number }
type Remote = { name: string; type: string; hasToken: boolean; quotaUsed: number; quotaTotal: number; error?: string }

function Field({ label, value, onChange, placeholder }: { label: string; value: string; onChange: (v: string) => void; placeholder?: string }) {
  return (
    <label className="block">
      <span className="mb-0.5 block text-[9px] uppercase tracking-wide muted">{label}</span>
      <input value={value} placeholder={placeholder} onChange={(e) => onChange(e.target.value)}
        className="w-full rounded-lg border border-[var(--color-border)] bg-[var(--color-muted)]/40 px-2 py-1 text-[11px] outline-none focus:border-emerald-500/50" />
    </label>
  )
}

type Tab = 'overview' | 'folders' | 'activity' | 'health' | 'settings'

export default function App() {
  const [status, setStatus] = useState<Status | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [tab, setTab] = useState<Tab>('overview')
  const [config, setConfig] = useState<AppConfig | null>(null)
  const [draft, setDraft] = useState<Mirror | null>(null)
  const [remotes, setRemotes] = useState<Remote[]>([])
  const [saved, setSaved] = useState<string | null>(null)
  const [connName, setConnName] = useState('')
  const [conn, setConn] = useState<ConnectJob | null>(null)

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

  const loadConfig = useCallback(async () => {
    try {
      const r = await fetch('/api/config')
      const d = await r.json()
      setConfig(d.config)
      const active = d.config.mirrors.find((m: Mirror) => m.id === d.config.active) || d.config.mirrors[0]
      setDraft(active)
    } catch {}
  }, [])

  const loadRemotes = useCallback(async () => {
    try {
      const r = await fetch('/api/remotes')
      const d = await r.json()
      setRemotes(d.remotes || [])
    } catch {}
  }, [])

  useEffect(() => {
    load(); loadConfig(); loadRemotes()
    const t = setInterval(load, 10_000)
    return () => clearInterval(t)
  }, [load, loadConfig, loadRemotes])

  const pollConnect = useCallback(async () => {
    const r = await fetch('/api/connect/status')
    const j = await r.json()
    setConn(j)
    if (j.state === 'done') { loadRemotes(); }
    return j
  }, [loadRemotes])

  const startConnectFor = async (name: string, mode: 'create' | 'update' = 'create') => {
    const r = await fetch('/api/connect', { method: 'POST', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ name, mode }) })
    if (!r.ok) { setConn({ state: 'error', name, url: '', message: await r.text(), started: Date.now() }); return }
    setConn(await r.json())
    const t = setInterval(async () => {
      const j = await pollConnect()
      if (j.state !== 'waiting') clearInterval(t)
    }, 2000)
  }

  const startConnect = async () => {
    const name = (connName || 'gdrive-new').trim()
    const r = await fetch('/api/connect', { method: 'POST', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ name }) })
    if (!r.ok) { setConn({ state: 'error', name, url: '', message: await r.text(), started: Date.now() }); return }
    setConn(await r.json())
    const t = setInterval(async () => {
      const j = await pollConnect()
      if (j.state !== 'waiting') clearInterval(t)
    }, 2000)
  }

  const cancelConnect = async () => {
    await fetch('/api/connect/cancel', { method: 'POST' })
    pollConnect()
  }

  const saveMirror = async (next?: Mirror) => {
    const m = next || draft
    if (!m || !config) return
    const mirrors = config.mirrors.map((x) => (x.id === m.id ? m : x))
    const r = await fetch('/api/config', { method: 'POST', headers: { 'content-type': 'application/json' },
      body: JSON.stringify({ active: config.active, mirrors }) })
    const d = await r.json()
    setConfig(d.config); setDraft(d.config.mirrors.find((x: Mirror) => x.id === d.config.active) || d.config.mirrors[0])
    setSaved('saved'); setTimeout(() => setSaved(null), 1500)
    load(); loadRemotes()
  }

  const addMirror = async () => {
    if (!config) return
    const id = 'm' + Date.now()
    const m: Mirror = { id, name: 'new mirror', remoteName: remotes[0]?.name || 'gdrive', root: '', remoteDir: 'gdrive:', filter: '', script: '', log: '', cache: '', folders: [], ttlSeconds: 900 }
    const mirrors = [...config.mirrors, m]
    const r = await fetch('/api/config', { method: 'POST', headers: { 'content-type': 'application/json' },
      body: JSON.stringify({ active: id, mirrors }) })
    const d = await r.json(); setConfig(d.config); setDraft(d.config.mirrors.find((x: Mirror) => x.id === id)); load()
  }

  const deleteMirror = async () => {
    if (!config || !draft || config.mirrors.length < 2) return
    const mirrors = config.mirrors.filter((x) => x.id !== draft.id)
    const r = await fetch('/api/config', { method: 'POST', headers: { 'content-type': 'application/json' },
      body: JSON.stringify({ active: mirrors[0].id, mirrors }) })
    const d = await r.json(); setConfig(d.config); setDraft(d.config.mirrors[0]); load()
  }

  const selectMirror = async (id: string) => {
    if (!config) return
    const r = await fetch('/api/config', { method: 'POST', headers: { 'content-type': 'application/json' },
      body: JSON.stringify({ active: id, mirrors: config.mirrors }) })
    const d = await r.json(); setConfig(d.config); setDraft(d.config.mirrors.find((x: Mirror) => x.id === id) || d.config.mirrors[0]); load()
  }

  const detectFolders = async () => {
    if (!draft) return
    const r = await fetch('/api/detect?path=' + encodeURIComponent(draft.root))
    if (!r.ok) return
    const d = await r.json()
    setDraft({ ...draft, folders: d.folders })
  }

  const act = async (action: string) => {
    try {
      await fetch('/api/action', { method: 'POST', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ action }) })
      await new Promise((r) => setTimeout(r, 700))
      await load()
    } finally {
    }
  }

  // Escape closes the panel. Inside a form field the first Escape only leaves
  // the field, so an edit in Settings is not lost by accident.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape' || e.repeat || e.isComposing) return
      const el = document.activeElement
      if (el instanceof HTMLInputElement || el instanceof HTMLTextAreaElement || el instanceof HTMLSelectElement) {
        el.blur()
        return
      }
      e.preventDefault()
      fetch('/api/action', { method: 'POST', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ action: 'close' }) })
        .catch(() => {})
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])

  const folders = useMemo(() => [...(status?.folders ?? [])].sort((a, b) => Number(b.pending) - Number(a.pending)), [status])
  const pendingNames = status?.pendingFolders ?? []
  const done = folders.filter((f) => f.pct >= 99 && !f.pending).length
  const loop = status?.loop
  const loopLabel = !loop ? 'sin loop' : !loop.alive ? 'loop caído' : loop.phase === 'idle'
    ? `espera · completo ${hhmm(loop.nextFull)}` : loop.phase === 'full' ? 'ciclo completo' : 'subiendo cambios'
  const worst = useMemo(() => folders.filter((f) => !f.unmeasured).sort((a, b) => a.pct - b.pct)[0], [folders])
  const acc = status?.account
  const quotaPct = acc && acc.quotaTotal > 0 ? Math.round((100 * acc.quotaUsed) / acc.quotaTotal) : 0

  const Tabs = (
    <div className="grid grid-cols-5 gap-1 rounded-xl border border-[var(--color-border)] bg-[var(--color-card)] p-1">
      {(['overview', 'folders', 'activity', 'health', 'settings'] as Tab[]).map((t) => (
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
              <div className="text-[10px] muted">{status?.mirrorName ? `mirror: ${status.mirrorName}` : 'push only · agent-first'}</div>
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
            <button onClick={() => act('close')} title="Close panel (Esc) — reopen from the bar"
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
              <span className="truncate text-[11px]">{acc?.email ? maskEmail(acc.email) : (acc?.error || 'account unavailable')}</span>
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
            <div className="muted">Loop</div>
            <div className={`mt-0.5 truncate font-medium ${loop && !loop.alive ? 'text-red-300' : ''}`} title={loop ? `busca cambios cada ${loop.tick}s` : ''}>
              {status?.running ? (status.paused ? 'paused' : `sync pid ${status.pid}`) : loopLabel}
            </div>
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
              <Ring value={status?.overall ?? 0} pending={pendingNames.length} />
              <div className="min-w-0 flex-1">
                <div className="text-[10px] muted">Pending upload</div>
                <div className="text-[20px] font-semibold tracking-tight">
                  {pendingNames.length > 0 ? 'cambios locales' : fmt(status?.pending ?? 0)}
                </div>
                <div className="mt-2 flex flex-wrap gap-1.5">
                  <Pill tone={done === folders.length ? 'ok' : 'warn'}>{done}/{folders.length} in sync</Pill>
                  {pendingNames.length > 0 && <Pill tone="warn">sin subir: {pendingNames.join(', ')}</Pill>}
                  {worst && pendingNames.length === 0 && <Pill tone="info">worst: {worst.name} {worst.pct}%</Pill>}
                </div>
              </div>
            </div>
            <div className="space-y-2">
              {folders.slice(0, 6).map((f) => <FolderCard key={f.name} f={f} />)}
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
            {folders.map((f) => <FolderCard key={f.name} f={f} />)}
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
              <li className="flex justify-between"><span className="muted">Drive account</span><span className="max-w-[220px] truncate">{acc?.email ? maskEmail(acc.email) : '—'}</span></li>
              <li className="flex justify-between"><span className="muted">Storage used</span><span>{acc && acc.quotaTotal > 0 ? `${fmt(acc.quotaUsed)} / ${fmt(acc.quotaTotal)}` : '—'}</span></li>
              <li className="flex justify-between"><span className="muted">Sync loop</span><span className={loop && !loop.alive ? 'text-red-300' : ''}>{loopLabel}</span></li>
              <li className="flex justify-between"><span className="muted">Busca cambios</span><span>{loop ? `cada ${loop.tick}s` : '—'}</span></li>
              <li className="flex justify-between"><span className="muted">Próximo ciclo completo</span><span>{loop ? hhmm(loop.nextFull) : '—'}</span></li>
              <li className="flex justify-between"><span className="muted">Cambios sin subir</span><span className={pendingNames.length ? 'text-amber-300' : ''}>{pendingNames.length ? pendingNames.join(', ') : 'ninguno'}</span></li>
              <li className="flex justify-between"><span className="muted">rclone process</span><span>{status?.running ? (status.paused ? 'paused' : `pid ${status.pid}`) : 'detenido'}</span></li>
              <li className="flex justify-between"><span className="muted">Errors (log)</span><span className={status && status.errors > 0 ? 'text-red-300' : ''}>{status?.errors ?? 0}</span></li>
              <li className="flex justify-between"><span className="muted">Last measured</span><span>{status ? new Date(status.updated * 1000).toLocaleString('es-CL') : '—'}</span></li>
              <li className="flex justify-between"><span className="muted">Agent</span><span className="text-emerald-300">MCP · 45 tools</span></li>
              <li className="flex justify-between"><span className="muted">Mode</span><span>push only (no two-way)</span></li>
              {acc?.error && <li className="text-[10px] text-red-300">cuenta: {acc.error}</li>}
            </ul>
          </div>
        )}

        {tab === 'settings' && draft && config && (
          <div className="space-y-3">
            <div className="card p-3">
              <div className="mb-2 flex items-center justify-between">
                <span className="text-[11px] font-medium">Mirror</span>
                <div className="flex gap-1">
                  <button onClick={addMirror} className="rounded-lg border border-[var(--color-border)] bg-[var(--color-card)] px-2 py-1 text-[10px] hover:bg-[var(--color-muted)]">+ Add</button>
                  <button onClick={deleteMirror} disabled={config.mirrors.length < 2}
                    className="rounded-lg border border-[var(--color-border)] bg-[var(--color-card)] px-2 py-1 text-[10px] hover:bg-[var(--color-muted)] disabled:opacity-40">Delete</button>
                </div>
              </div>
              <select value={draft.id} onChange={(e) => selectMirror(e.target.value)}
                className="w-full rounded-lg border border-[var(--color-border)] bg-[var(--color-muted)]/40 px-2 py-1.5 text-[11px] outline-none">
                {config.mirrors.map((m) => <option key={m.id} value={m.id}>{m.name || m.id}</option>)}
              </select>

              <div className="mt-2 space-y-2">
                <Field label="Name" value={draft.name} onChange={(v) => setDraft({ ...draft, name: v })} />
                <label className="block">
                  <span className="mb-0.5 block text-[9px] uppercase tracking-wide muted">rclone account (remote)</span>
                  <select value={draft.remoteName} onChange={(e) => setDraft({ ...draft, remoteName: e.target.value })}
                    className="w-full rounded-lg border border-[var(--color-border)] bg-[var(--color-muted)]/40 px-2 py-1.5 text-[11px] outline-none">
                    {remotes.length === 0 && <option value={draft.remoteName}>{draft.remoteName}</option>}
                    {remotes.map((r) => <option key={r.name} value={r.name}>{r.name} ({r.type})</option>)}
                  </select>
                </label>
                <Field label="Local root" value={draft.root} onChange={(v) => setDraft({ ...draft, root: v })} placeholder="/home/you/sync" />
                <Field label="Remote dir" value={draft.remoteDir} onChange={(v) => setDraft({ ...draft, remoteDir: v })} placeholder="gdrive:backup" />
                <Field label="Filter file (optional)" value={draft.filter} onChange={(v) => setDraft({ ...draft, filter: v })} placeholder="/home/you/sync/ignore.txt" />
                <Field label="Sync script (optional)" value={draft.script} onChange={(v) => setDraft({ ...draft, script: v })} placeholder="/home/you/sync/sync.sh" />
                <Field label="Log file" value={draft.log} onChange={(v) => setDraft({ ...draft, log: v })} />
                <Field label="Cache file" value={draft.cache} onChange={(v) => setDraft({ ...draft, cache: v })} />
                <Field label="Refresh TTL (seconds)" value={String(draft.ttlSeconds)} onChange={(v) => setDraft({ ...draft, ttlSeconds: Number(v) || 900 })} />
                <label className="block">
                  <span className="mb-0.5 flex items-center justify-between text-[9px] uppercase tracking-wide muted">
                    <span>Folders to measure (space or comma separated)</span>
                    <button onClick={detectFolders} className="rounded border border-[var(--color-border)] px-1.5 py-0.5 text-[9px] normal-case hover:bg-[var(--color-muted)]">detect</button>
                  </span>
                  <textarea value={draft.folders.join(' ')} rows={3}
                    onChange={(e) => setDraft({ ...draft, folders: e.target.value.split(/[\s,]+/).filter(Boolean) })}
                    className="w-full rounded-lg border border-[var(--color-border)] bg-[var(--color-muted)]/40 px-2 py-1 text-[11px] outline-none focus:border-emerald-500/50" />
                </label>
              </div>

              <button onClick={() => saveMirror()}
                className="mt-3 w-full rounded-lg border border-emerald-500/30 bg-emerald-500/15 py-1.5 text-[11px] font-medium text-emerald-300 hover:bg-emerald-500/20">
                {saved === 'saved' ? 'Saved ✓' : 'Save mirror'}
              </button>
            </div>

            <div className="card p-3">
              <div className="mb-2 flex items-center justify-between">
                <span className="text-[11px] font-medium">rclone accounts</span>
                <button onClick={loadRemotes} className="rounded border border-[var(--color-border)] px-1.5 py-0.5 text-[9px] hover:bg-[var(--color-muted)]">reload</button>
              </div>
              <div className="mb-2 space-y-1.5">
                <div className="flex gap-1">
                  <input value={connName} onChange={(e) => setConnName(e.target.value)} placeholder="new remote name"
                    className="min-w-0 flex-1 rounded-lg border border-[var(--color-border)] bg-[var(--color-muted)]/40 px-2 py-1 text-[11px] outline-none focus:border-emerald-500/50" />
                  <button onClick={startConnect} disabled={conn?.state === 'waiting'}
                    className="shrink-0 rounded-lg border border-emerald-500/30 bg-emerald-500/15 px-2 py-1 text-[10px] font-medium text-emerald-300 hover:bg-emerald-500/20 disabled:opacity-40">
                    Connect Google
                  </button>
                </div>
                {conn && conn.state !== 'idle' && (
                  <div className="rounded-lg border border-[var(--color-border)] bg-[var(--color-muted)]/30 px-2 py-1.5 text-[10px]">
                    <div className="flex items-center justify-between gap-2">
                      <span className={conn.state === 'error' ? 'text-red-300' : conn.state === 'done' ? 'text-emerald-300' : ''}>
                        {conn.state === 'waiting' ? 'Waiting for Google authorization…' : conn.state === 'done' ? 'Account connected ✓' : conn.message || conn.state}
                      </span>
                      {conn.state === 'waiting' && <button onClick={cancelConnect} className="rounded border border-[var(--color-border)] px-1.5 py-0.5 text-[9px]">cancel</button>}
                    </div>
                    {conn.state === 'waiting' && conn.url && (
                      <a href={conn.url} target="_blank" rel="noreferrer" className="mt-1 block truncate text-sky-300 underline">
                        Open Google consent
                      </a>
                    )}
                  </div>
                )}
              </div>
              <ul className="space-y-1.5 text-[11px]">
                {remotes.map((r) => (
                  <li key={r.name} className="flex items-center justify-between gap-2">
                    <span className="truncate">{r.name} <span className="muted text-[9px]">{r.type}</span></span>
                    <span className="flex shrink-0 items-center gap-1.5 text-[9px] muted">
                      {r.quotaTotal > 0 ? `${fmt(r.quotaUsed)} / ${fmt(r.quotaTotal)}` : r.error ? 'error' : ''}
                      {r.type === 'drive' && (
                        <button onClick={() => startConnectFor(r.name, 'update')} title="Re-authorize this account (one click)"
                          className="rounded border border-[var(--color-border)] px-1 py-0.5 text-[9px] hover:bg-[var(--color-muted)]">reconnect</button>
                      )}
                    </span>
                  </li>
                ))}
                {remotes.length === 0 && <li className="muted text-[10px]">No remotes found in rclone.conf.</li>}
              </ul>
              <p className="mt-2 text-[9px] leading-4 muted">
                Add an account in a terminal: <code>rclone config</code> → <code>n</code> (new remote) → <code>drive</code> → authorize in the browser. Then press reload and select it in the mirror above.
              </p>
            </div>
            <p className="text-[9px] muted">Config file: ~/.config/rclone-mirror-dashboard/config.json (env vars act as defaults).</p>
          </div>
        )}
      </main>

      <footer className="flex items-center justify-between text-[9px] muted">
        <span>tamaños: caché 15 min · cambios: tiempo real</span>
        <span>{status?.running ? 'sync running' : loopLabel}</span>
      </footer>
    </div>
  )
}
