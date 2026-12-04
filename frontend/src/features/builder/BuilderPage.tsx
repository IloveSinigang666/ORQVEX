import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useNavigate, useSearchParams } from 'react-router-dom'
import {
  ReactFlow, Controls, MiniMap, addEdge,
  ReactFlowProvider, useReactFlow, useNodesInitialized, MarkerType,
  type Connection, type Edge, type NodeChangeset, type EdgeChangeset, type Node,
} from '@xyflow/react'
import {
  Play, Undo2, Redo2, Save, Download, Upload, TriangleAlert, Terminal, Trash2, Copy,
  CircleCheck, CircleX, X, SquareStop, LoaderCircle, Zap,
} from 'lucide-react'
import { useUi } from '../../stores/ui'
import { useNodeTypes } from '../../api/hooks'
import {
  validateGraph, createPlaybook, addPlaybookVersion, fetchPlaybookGraph, runPlaybook,
  type GraphForSave, type GraphIssue,
} from '../../api/endpoints'
import { SoarNode, CATEGORY_HEX, EDGE_COLOR, type FlowNodeData, type SimStatus } from './nodes'
import { CatalogContext, buildCatalog, CATEGORIES, useCatalog, defaultConfig } from './catalog'
import { cn, download, fmtTime, sleep } from '../../lib/utils'

type RFNode = Node<FlowNodeData>
const nodeTypes = { soar: SoarNode }

interface Snapshot { nodes: RFNode[]; edges: Edge[] }
interface SimLine { t: string; msg: string; level: 'info' | 'error' | 'success' }

let idSeq = 1
const nextKey = () => `n${idSeq++}`

export function BuilderPage() {
  return (
    <CatalogProvider>
      <ReactFlowProvider><BuilderInner /></ReactFlowProvider>
    </CatalogProvider>
  )
}

function CatalogProvider({ children }: { children: React.ReactNode }) {
  const { data } = useNodeTypes()
  const catalog = useMemo(() => buildCatalog(data?.items ?? []), [data])
  if (!data) {
    return (
      <div className="h-full flex items-center justify-center gap-2 text-fg-subtle text-[13px]">
        <LoaderCircle size={16} className="animate-spin" /> Loading node registry from server...
      </div>
    )
  }
  return <CatalogContext.Provider value={catalog}>{children}</CatalogContext.Provider>
}

// Convert RF state to the server GraphInput wire format (nodes + edges only —
// metadata travels at the top level of create requests).
function toGraph(nodes: RFNode[], edges: Edge[]): GraphForSave {
  return {
    nodes: nodes.map((n) => ({
      key: n.id,
      type: n.data.type,
      label: n.data.label,
      config: n.data.config,
      position: { x: n.position.x, y: n.position.y },
    })),
    edges: edges.map((e) => ({
      source: e.source,
      target: e.target,
      ...(e.sourceHandle ? { branch: e.sourceHandle } : {}),
    })),
  }
}

function BuilderInner() {
  const catalog = useCatalog()
  const { toast } = useUi()
  const navigate = useNavigate()
  const rf = useReactFlow()
  const wrapper = useRef<HTMLDivElement>(null)
  const [params, setParams] = useSearchParams()

  const [nodes, setNodes] = useState<RFNode[]>([])
  const [edges, setEdges] = useState<Edge[]>([])
  const [selectedId, setSelectedId] = useState<string | null>(null)
  const [name, setName] = useState('Untitled playbook')
  const [description, setDescription] = useState('')
  const [playbookId, setPlaybookId] = useState<string | null>(params.get('playbook'))
  const [version, setVersion] = useState(0)
  const [saveBusy, setSaveBusy] = useState(false)
  const [issuesOpen, setIssuesOpen] = useState(false)
  const [serverIssues, setServerIssues] = useState<GraphIssue[]>([])
  const [injectFailure, setInjectFailure] = useState(false)
  const [simLines, setSimLines] = useState<SimLine[]>([])
  const [simRunning, setSimRunning] = useState(false)
  const [simResult, setSimResult] = useState<'done' | 'failed' | null>(null)
  const [statuses, setStatuses] = useState<Record<string, SimStatus | 'skipped'>>({})
  const [activeField, setActiveField] = useState<string | null>(null)
  const [loaded, setLoaded] = useState(playbookId === null)

  const past = useRef<Snapshot[]>([])
  const future = useRef<Snapshot[]>([])
  const [, forceHist] = useState(0)

  // Fit a graph that was loaded from the server once its nodes are measured.
  const nodesInitialized = useNodesInitialized()
  const fitted = useRef(false)
  useEffect(() => {
    if (fitted.current || !nodesInitialized || nodes.length === 0) return
    fitted.current = true
    if (params.get('playbook')) rf.fitView({ padding: 0.2, maxZoom: 1 })
  }, [nodesInitialized, nodes.length, params, rf])

  // Load an existing playbook graph from the server.
  useEffect(() => {
    const id = params.get('playbook')
    if (!id || loaded) return
    void (async () => {
      try {
        const res = await fetchPlaybookGraph(id)
        setPlaybookId(id)
        setName(res.playbook.name)
        setDescription(res.playbook.description)
        setVersion(res.version)
        setNodes(res.graph.nodes.map((n) => ({
          id: n.key, type: 'soar', position: n.position,
          data: { type: n.type, label: n.label, config: n.config } as FlowNodeData,
        })))
        setEdges(res.graph.edges.map((e) => ({
          id: `${e.source}-${e.branch ?? 'out'}-${e.target}`,
          source: e.source, target: e.target,
          ...(e.branch ? { sourceHandle: e.branch } : {}),
          markerEnd: { type: MarkerType.ArrowClosed, width: 13, height: 13, color: EDGE_COLOR },
        })))
        setLoaded(true)
        idSeq = res.graph.nodes.length + 1
      } catch (err) {
        toast(err instanceof Error ? err.message : 'Failed to load playbook', 'error')
        setLoaded(true)
      }
    })()
  }, [params, loaded, toast])

  const snapshot = (): Snapshot => ({ nodes: structuredClone(nodes), edges: structuredClone(edges) })
  const commit = () => { past.current.push(snapshot()); if (past.current.length > 80) past.current.shift(); future.current = []; forceHist((v) => v + 1) }

  const undo = useCallback(() => {
    const prev = past.current.pop()
    if (!prev) return
    future.current.push(snapshot())
    setNodes(prev.nodes); setEdges(prev.edges)
    forceHist((v) => v + 1)
  }, [nodes, edges])

  const redo = useCallback(() => {
    const next = future.current.pop()
    if (!next) return
    past.current.push(snapshot())
    setNodes(next.nodes); setEdges(next.edges)
    forceHist((v) => v + 1)
  }, [nodes, edges])

  useEffect(() => {
    const fn = (e: KeyboardEvent) => {
      const t = e.target as HTMLElement
      if (t && (t.tagName === 'INPUT' || t.tagName === 'TEXTAREA' || t.isContentEditable)) return
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'z') { e.preventDefault(); e.shiftKey ? redo() : undo() }
    }
    window.addEventListener('keydown', fn)
    return () => window.removeEventListener('keydown', fn)
  }, [undo, redo])

  const onNodesChange = (cs: NodeChangeset<RFNode>) => setNodes((nds) => cs.applyTo(nds))
  const onEdgesChange = (cs: EdgeChangeset) => setEdges((eds) => cs.applyTo(eds))

  const onSelectionChange = useCallback(({ nodes: sel }: { nodes: RFNode[] }) => {
    setSelectedId(sel.length === 1 ? sel[0].id : null)
  }, [])

  const wouldCycle = (source: string, target: string): boolean => {
    const adj = new Map<string, string[]>()
    for (const e of edges) { if (!adj.has(e.source)) adj.set(e.source, []); adj.get(e.source)!.push(e.target) }
    const stack = [target]; const seen = new Set<string>()
    while (stack.length) {
      const id = stack.pop()!
      if (id === source) return true
      if (seen.has(id)) continue
      seen.add(id)
      stack.push(...(adj.get(id) ?? []))
    }
    return false
  }

  const isValidConnection = useCallback((conn: Connection | Edge) => {
    if (conn.source === conn.target) return false
    const src = nodes.find((n) => n.id === conn.source)
    const tgt = nodes.find((n) => n.id === conn.target)
    if (!src || !tgt) return false
    const sd = catalog.def(src.data.type); const td = catalog.def(tgt.data.type)
    if (!sd || !td) return false
    if (sd.outputs === 0 || td.inputs === 0) return false
    if ((conn.sourceHandle === 'true' || conn.sourceHandle === 'false') && sd.outputs < 2) return false
    if (wouldCycle(conn.source, conn.target)) return false
    return true
  }, [nodes, edges, catalog])

  const lastConnectResult = useRef('never called')
  const onConnect = useCallback((p: Connection) => {
    if (!isValidConnection(p)) {
      lastConnectResult.current = `rejected ${p.source}->${p.target} (nodes seen: ${nodes.length})`
      toast('Invalid connection - cycle or port violation', 'error')
      return
    }
    lastConnectResult.current = `accepted ${p.source}->${p.target}`
    commit()
    setEdges((eds) => addEdge({ ...p, markerEnd: { type: MarkerType.ArrowClosed, width: 13, height: 13, color: EDGE_COLOR } }, eds))
  }, [isValidConnection, toast, nodes])

  // Automation seam: E2E tests drive the same app-level connect path
  // (validation + cycle check + state) as a manual handle drag.
  useEffect(() => {
    const w = window as unknown as {
      __soarConnect?: (source: string, target: string, sourceHandle?: string) => void
      __soarDebug?: () => { nodeIds: string[]; edgeIds: string[]; lastConnect: string }
    }
    w.__soarConnect = (source: string, target: string, sourceHandle?: string) =>
      onConnect({ source, target, sourceHandle: sourceHandle ?? null, targetHandle: null })
    w.__soarDebug = () => ({
      nodeIds: nodes.map((n) => n.id),
      edgeIds: edges.map((e) => e.id),
      lastConnect: lastConnectResult.current,
    })
  }, [onConnect, nodes, edges])

  const onDragOver = useCallback((e: React.DragEvent) => { e.preventDefault(); e.dataTransfer.dropEffect = 'move' }, [])

  const dropOffset = useRef(0)
  function addNodeAt(type: string, pos: { x: number; y: number }, cascade = true) {
    const def = catalog.def(type)
    if (!def) return
    commit()
    const key = nextKey()
    // Cascade repeated drops so nodes never stack invisibly.
    const spread = cascade
      ? { x: pos.x + (dropOffset.current % 6) * 36, y: pos.y + (dropOffset.current % 6) * 26 }
      : pos
    dropOffset.current++
    setNodes((nds) => [...nds, { id: key, type: 'soar', position: spread, data: { type, label: def.label, config: defaultConfig(def) } }])
    setSelectedId(key)
  }

  const onDrop = useCallback((e: React.DragEvent) => {
    e.preventDefault()
    const type = e.dataTransfer.getData('application/soar-node')
    if (!catalog.def(type)) return
    const pos = rf.screenToFlowPosition({ x: e.clientX, y: e.clientY })
    addNodeAt(type, pos)
  }, [rf, catalog])

  function addFromPalette(type: string) {
    const rect = wrapper.current?.getBoundingClientRect()
    const origin = rect
      ? rf.screenToFlowPosition({ x: rect.left + 24, y: rect.top + 24 })
      : { x: 0, y: 0 }
    // Anchor the palette grid to the graph (not the viewport) so it stays
    // aligned when the inspector opens and resizes the canvas.
    const base = nodes.length
      ? {
          x: Math.min(...nodes.map((n) => n.position.x)),
          y: Math.min(...nodes.map((n) => n.position.y)),
        }
      : origin
    const W = 250
    const H = 180
    const overlaps = (p: { x: number; y: number }) =>
      nodes.some((n) => Math.abs(n.position.x - p.x) < 210 && Math.abs(n.position.y - p.y) < 150)
    let pos = base
    for (let i = 0; i < 60; i++) {
      const cand = { x: base.x + (i % 2) * W, y: base.y + Math.floor(i / 2) * H }
      if (!overlaps(cand)) { pos = cand; break }
    }
    addNodeAt(type, pos, false)
  }

  function deleteNode(id: string) {
    commit()
    setNodes((nds) => nds.filter((n) => n.id !== id))
    setEdges((eds) => eds.filter((e) => e.source !== id && e.target !== id))
    setSelectedId(null)
  }

  function duplicateNode(id: string) {
    const n = nodes.find((x) => x.id === id)
    if (!n) return
    commit()
    const key = nextKey()
    setNodes((nds) => [...nds, { ...structuredClone(n), id: key, selected: false, position: { x: n.position.x + 40, y: n.position.y + 40 } }])
    setSelectedId(key)
  }

  const updateConfig = (id: string, key: string, value: unknown) => {
    setNodes((nds) => nds.map((n) => (n.id === id ? { ...n, data: { ...n.data, config: { ...n.data.config, [key]: value } } } : n)))
  }
  const updateLabel = (id: string, label: string) => {
    setNodes((nds) => nds.map((n) => (n.id === id ? { ...n, data: { ...n.data, label } } : n)))
  }

  // ---- server validation + save + run --------------------------------------

  const graph = () => toGraph(nodes, edges)

  const localIssues = useMemo(() => {
    const out: GraphIssue[] = []
    const triggers = nodes.filter((n) => catalog.def(n.data.type)?.category === 'trigger')
    if (nodes.length > 0 && triggers.length === 0) out.push({ level: 'warn', msg: 'No trigger node - the workflow can never start' })
    for (const n of nodes) {
      if (!edges.some((e) => e.source === n.id)) out.push({ nodeKey: n.id, level: 'warn', msg: `"${n.data.label}" has no outgoing connection` })
      const def = catalog.def(n.data.type)
      if (def && def.inputs > 0 && !edges.some((e) => e.target === n.id)) out.push({ nodeKey: n.id, level: 'warn', msg: `"${n.data.label}" is unreachable` })
    }
    return out
  }, [nodes, edges, catalog])

  const issues = [...serverIssues, ...localIssues]
  const errorCount = issues.filter((i) => i.level === 'error').length

  const runValidation = async () => {
    setIssuesOpen(true)
    try {
      const res = await validateGraph(graph())
      setServerIssues(res.valid ? [] : res.issues)
    } catch (err) {
      setServerIssues([{ level: 'error', msg: err instanceof Error ? err.message : 'validation request failed' }])
    }
  }

  const save = async () => {
    if (nodes.length === 0) { toast('Canvas is empty - add nodes first', 'error'); return }
    setSaveBusy(true)
    try {
      if (playbookId) {
        const res = await addPlaybookVersion(playbookId, graph())
        setVersion(res.version)
        toast(`${name} saved as v${res.version} - compiled & activated`)
      } else {
        const res = await createPlaybook({ name, description, category: 'custom', graph: graph() })
        setPlaybookId(res.id)
        setVersion(res.version)
        setParams({ playbook: res.id })
        toast(`${name} created - compiled as v${res.version}`)
      }
      void name; void description
      setIssuesOpen(false)
      setServerIssues([])
    } catch (err) {
      const msg = err instanceof Error ? err.message : 'save failed'
      setServerIssues([{ level: 'error', msg }])
      setIssuesOpen(true)
      toast('Save failed - see validation panel', 'error')
    } finally {
      setSaveBusy(false)
    }
  }

  const run = async () => {
    if (!playbookId) { toast('Save the playbook first', 'info'); return }
    try {
      const execId = await runPlaybook(playbookId)
      toast(`Execution ${execId.slice(0, 8)} queued - opening history`)
      navigate('/executions')
    } catch (err) {
      toast(err instanceof Error ? err.message : 'run failed', 'error')
    }
  }

  const exportGraph = () => {
    download(`${name.toLowerCase().replace(/\s+/g, '-')}-graph.json`,
      JSON.stringify({ name, description, category: 'custom', ...graph() }, null, 2))
    toast('Graph exported - re-importable 1:1 via Import')
  }

  const importGraph = (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    if (!file) return
    const reader = new FileReader()
    reader.onload = () => {
      try {
        const parsed = JSON.parse(String(reader.result)) as GraphForSave
        if (!Array.isArray(parsed.nodes) || !Array.isArray(parsed.edges)) throw new Error('missing nodes/edges')
        commit()
        if (parsed.name) setName(parsed.name)
        if (parsed.description) setDescription(parsed.description)
        setPlaybookId(null); setVersion(0); setLoaded(true); setParams({})
        setNodes(parsed.nodes.map((n) => ({
          id: n.key, type: 'soar', position: n.position,
          data: { type: n.type, label: n.label, config: n.config } as FlowNodeData,
        })))
        setEdges(parsed.edges.map((ed) => ({
          id: `${ed.source}-${ed.branch ?? 'out'}-${ed.target}`,
          source: ed.source, target: ed.target,
          ...(ed.branch ? { sourceHandle: ed.branch } : {}),
          markerEnd: { type: MarkerType.ArrowClosed, width: 13, height: 13, color: EDGE_COLOR },
        })))
        idSeq = parsed.nodes.length + 1
        toast(`Imported ${parsed.name ?? file.name} - save to compile & activate`)
      } catch (err) {
        toast(err instanceof Error ? `Import failed: ${err.message}` : 'Import failed', 'error')
      }
    }
    reader.readAsText(file)
    e.target.value = ''
  }

  // ---- client-side simulation (design-time feedback) ------------------------

  const topoOrder = (): RFNode[] => {
    const indeg = new Map<string, number>()
    const adj = new Map<string, string[]>()
    for (const n of nodes) { indeg.set(n.id, 0); adj.set(n.id, []) }
    for (const e of edges) {
      if (indeg.has(e.target)) {
        indeg.set(e.target, (indeg.get(e.target) ?? 0) + 1)
        adj.get(e.source)?.push(e.target)
      }
    }
    const q = nodes.filter((n) => (indeg.get(n.id) ?? 0) === 0).map((n) => n.id)
    const order: string[] = []
    while (q.length) {
      const id = q.shift()!
      order.push(id)
      for (const t of adj.get(id) ?? []) {
        const d = (indeg.get(t) ?? 1) - 1
        indeg.set(t, d)
        if (d === 0) q.push(t)
      }
    }
    const byId = Object.fromEntries(nodes.map((n) => [n.id, n]))
    const seen = new Set(order)
    return [...order.map((id) => byId[id]), ...nodes.filter((n) => !seen.has(n.id))]
  }

  const simulate = async () => {
    if (errorCount > 0) { setIssuesOpen(true); toast('Fix validation errors first (server compile errors included)', 'error'); return }
    const order = topoOrder()
    const failId = injectFailure ? order.find((n) => catalog.def(n.data.type)?.category === 'collection')?.id : undefined
    const start = Date.now()
    setSimRunning(true); setSimResult(null); setSimLines([]); setStatuses({})
    const log = (msg: string, level: SimLine['level'] = 'info') => setSimLines((l) => [...l, { t: fmtTime(Date.now()), msg, level }])

    log(`client-side simulation - ${order.length} nodes (deterministic; the real engine runs via Save + Run)`)
    for (const n of order) {
      const def = catalog.def(n.data.type)
      if (failId && n.id === failId) {
        setStatuses((s) => ({ ...s, [n.id]: 'running' }))
        log(`node "${n.data.label}" started (attempt 1)`)
        await sleep(600)
        setStatuses((s) => ({ ...s, [n.id]: 'failed' }))
        log(`node "${n.data.label}" FAILED - upstream timeout after 10s (retry policy exhausted)`, 'error')
        for (const m of order.slice(order.indexOf(n) + 1)) setStatuses((s) => ({ ...s, [m.id]: 'skipped' }))
        setSimResult('failed'); setSimRunning(false)
        toast('Simulation finished with failures', 'error')
        return
      }
      setStatuses((s) => ({ ...s, [n.id]: 'running' }))
      log(`node "${n.data.label}" started (${def?.category ?? 'unknown'})`)
      await sleep(400 + Math.random() * 450)
      setStatuses((s) => ({ ...s, [n.id]: 'succeeded' }))
      if (def?.category === 'response') log('  -> SIMULATED action recorded (no live system contacted)', 'success')
    }
    log(`simulation completed in ${((Date.now() - start) / 1000).toFixed(1)}s - all nodes succeeded`, 'success')
    setSimResult('done'); setSimRunning(false)
    toast('Simulation passed - Save then Run for a real engine execution', 'success')
  }

  const stopSim = () => {
    setSimRunning(false); setSimResult(null); setStatuses({})
    setSimLines((l) => [...l, { t: fmtTime(Date.now()), msg: 'simulation aborted by user', level: 'error' }])
  }

  // ---- upstream variables for the config panel ------------------------------

  const upstream = useMemo(() => {
    if (!selectedId) return []
    const incoming: string[] = []
    const walk = (id: string, depth: number) => {
      if (depth > 6) return
      for (const e of edges.filter((x) => x.target === id)) {
        if (!incoming.includes(e.source)) incoming.push(e.source)
        walk(e.source, depth + 1)
      }
    }
    walk(selectedId, 0)
    return incoming.map((id) => nodes.find((n) => n.id === id)).filter((n): n is RFNode => !!n)
  }, [selectedId, edges, nodes])

  const selected = nodes.find((n) => n.id === selectedId) ?? null

  function insertVar(key: string, template: string) {
    if (!selectedId) return
    const cur = String(nodes.find((n) => n.id === selectedId)?.data.config[key] ?? '')
    updateConfig(selectedId, key, cur + template)
  }

  return (
    <div className="flex flex-col h-full">
      {/* Toolbar */}
      <div className="h-12 shrink-0 border-b border-border bg-panel flex items-center gap-2 px-3">
        <input value={name} onChange={(e) => setName(e.target.value)} data-testid="builder-name"
          className="bg-transparent font-semibold text-[13.5px] outline-none focus:bg-panel-2 rounded px-1.5 py-1 w-56 border border-transparent focus:border-border" />
        <input value={description} onChange={(e) => setDescription(e.target.value)} placeholder="description..." data-testid="builder-desc"
          className="bg-transparent text-[12px] text-fg-muted outline-none focus:bg-panel-2 rounded px-1.5 py-1 w-44 border border-transparent focus:border-border hidden xl:block" />
        <span className="chip border-border bg-panel-2 text-fg-muted id-mono" data-testid="builder-version">
          {playbookId ? `v${version || 1} saved` : 'draft (unsaved)'}
        </span>
        <span className={cn('chip border', errorCount === 0 && nodes.length > 0 ? 'bg-[color:var(--sev-success-bg)] text-[color:var(--sev-success-fg)] border-[color:var(--sev-success-border)]' : errorCount > 0 ? 'bg-[color:var(--sev-critical-bg)] text-[color:var(--sev-critical-fg)] border-[color:var(--sev-critical-border)]' : 'border-border bg-panel-2 text-fg-muted')}>
          {errorCount === 0 && nodes.length > 0 ? <CircleCheck size={11} /> : errorCount > 0 ? <CircleX size={11} /> : <Zap size={11} />}
          {errorCount === 0 && nodes.length > 0 ? 'valid DAG' : errorCount > 0 ? `${errorCount} error${errorCount > 1 ? 's' : ''}` : `${nodes.length} nodes`}
        </span>

        <div className="mx-1 h-5 border-l border-border" />

        <button className="btn btn-ghost btn-xs" onClick={() => { void runValidation(); setIssuesOpen(true) }}><TriangleAlert size={13} /> Validate</button>
        <button className="btn btn-ghost btn-xs" onClick={undo} disabled={past.current.length === 0} title="Undo (Ctrl+Z)"><Undo2 size={13} /></button>
        <button className="btn btn-ghost btn-xs" onClick={redo} disabled={future.current.length === 0} title="Redo (Ctrl+Shift+Z)"><Redo2 size={13} /></button>

        <div className="ml-auto flex items-center gap-2">
          <label className="flex items-center gap-1.5 text-[11px] text-fg-muted cursor-pointer select-none" title="Deterministic failure injection in client-side simulation">
            <input type="checkbox" checked={injectFailure} onChange={(e) => setInjectFailure(e.target.checked)} className="accent-[var(--accent)]" />
            inject failure
          </label>
          <button className="btn btn-secondary" onClick={exportGraph}><Download size={13} /> Export</button>
          <label className="btn btn-secondary cursor-pointer"><Upload size={13} /> Import<input type="file" accept=".json" className="hidden" onChange={importGraph} data-testid="builder-import" /></label>
          <button className="btn btn-secondary" disabled={saveBusy} onClick={() => void save()} data-testid="builder-save">
            {saveBusy ? <LoaderCircle size={13} className="animate-spin" /> : <Save size={13} />}
            {playbookId ? 'Save version' : 'Create & compile'}
          </button>
          {playbookId && <button className="btn btn-primary" onClick={() => void run()}><Play size={13} /> Run</button>}
          {simRunning
            ? <button className="btn btn-danger" onClick={stopSim}><SquareStop size={13} /> Stop</button>
            : <button className="btn btn-ghost" onClick={() => void simulate()}><Zap size={13} /> Simulate</button>}
        </div>
      </div>

      <div className="flex-1 flex min-h-0">
        {/* Palette (server registry) */}
        <div className="w-56 shrink-0 border-r border-border bg-sidebar overflow-y-auto py-3">
          {catalog.groups.map((g) => (
            <div key={g.category} className="mb-1">
              <div className="px-4 pt-1.5 pb-1 text-[10px] font-semibold uppercase tracking-wider text-fg-subtle flex items-center gap-1.5">
                <span className={cn('w-1.5 h-1.5 rounded-full', CATEGORIES[g.category]?.dot ?? 'bg-[color:var(--sev-neutral)]')} />{g.label}
              </div>
              {g.items.map((d) => (
                <div key={d.type} draggable
                  onDragStart={(e) => { e.dataTransfer.setData('application/soar-node', d.type); e.dataTransfer.effectAllowed = 'move' }}
                  onDoubleClick={() => addFromPalette(d.type)}
                  title={`${d.desc} - Drag onto canvas or double-click to add`}
                  className="mx-3 px-2.5 py-1.5 rounded-md flex items-center gap-2 cursor-grab active:cursor-grabbing hover:bg-hover group">
                  <span className={cn('flex items-center justify-center w-5 h-5 rounded border shrink-0', CATEGORIES[d.category]?.chip ?? '')}>
                    {(() => { const I = catalog.iconFor(d.type); return <I size={11} /> })()}
                  </span>
                  <span className="text-[13px] font-medium truncate group-hover:text-fg text-fg-muted">{d.label}</span>
                </div>
              ))}
            </div>
          ))}
        </div>

        {/* Canvas */}
        <div className="flex-1 relative min-w-0 canvas-dots" ref={wrapper}>
          <ReactFlow
            nodes={nodes.map((n) => ({ ...n, data: { ...n.data, status: statuses[n.id] } }))}
            edges={edges}
            onNodesChange={onNodesChange}
            onEdgesChange={onEdgesChange}
            onConnect={onConnect}
            onSelectionChange={onSelectionChange}
            isValidConnection={isValidConnection}
            onDrop={onDrop}
            onDragOver={onDragOver}
            nodeTypes={nodeTypes}
            deleteKeyCode={['Delete', 'Backspace']}
            minZoom={0.2}
            maxZoom={2}
            defaultEdgeOptions={{ markerEnd: { type: MarkerType.ArrowClosed, width: 13, height: 13, color: EDGE_COLOR } }}
            proOptions={{ hideAttribution: true }}
          >
            <Controls showInteractive={false} />
            {nodes.length > 0 && (
              <MiniMap pannable zoomable
                nodeColor={(n) => CATEGORY_HEX[catalog.def((n.data as FlowNodeData).type)?.category ?? 'utility']}
                maskColor="color-mix(in srgb, var(--bg) 70%, transparent)"
                style={{ width: 140, height: 92 }} />
            )}
          </ReactFlow>

          {nodes.length === 0 && loaded && (
            <div className="absolute inset-0 flex items-center justify-center pointer-events-none">
              <div className="text-center text-fg-subtle">
                <p className="text-[13px] font-medium">Drag nodes from the server registry to build the workflow</p>
                <p className="text-[11.5px] mt-1">Start with a trigger - Save compiles it against the real DAG validator</p>
              </div>
            </div>
          )}

          {/* Simulation console */}
          {(simRunning || simLines.length > 0) && (
            <div className="absolute left-3 right-3 bottom-3 z-10 glass-pop rounded-md">
              <div className="flex items-center gap-2 px-3 py-1.5 border-b border-border">
                <Terminal size={12} className="text-fg-subtle" />
                <span className="text-[11px] font-semibold">Simulation console</span>
                <span className={cn('chip border', simResult === 'failed' ? 'bg-[color:var(--sev-critical-bg)] text-[color:var(--sev-critical-fg)] border-[color:var(--sev-critical-border)]' : simResult === 'done' ? 'bg-[color:var(--sev-success-bg)] text-[color:var(--sev-success-fg)] border-[color:var(--sev-success-border)]' : 'bg-[color:var(--sev-info-bg)] text-[color:var(--sev-info-fg)] border-[color:var(--sev-info-border)]')}>
                  {simRunning ? 'running...' : simResult === 'failed' ? 'finished with failures' : simResult === 'done' ? 'passed' : ''}
                </span>
                <button className="ml-auto text-fg-subtle hover:text-fg cursor-pointer" onClick={() => { setSimLines([]); setSimResult(null); setStatuses({}) }} aria-label="Close console"><X size={13} /></button>
              </div>
              <div className="max-h-[150px] overflow-y-auto px-3 py-2 font-mono text-[11px] leading-[1.6]">
                {simLines.map((l, i) => (
                  <div key={i} className={cn(l.level === 'error' ? 'text-[color:var(--sev-critical-fg)]' : l.level === 'success' ? 'text-[color:var(--sev-success-fg)]' : 'text-fg-muted')}>
                    <span className="text-fg-subtle">[{l.t}]</span> {l.msg}
                  </div>
                ))}
              </div>
            </div>
          )}
        </div>

        {/* Right panel */}
        <div className="w-80 shrink-0 border-l border-border bg-sidebar overflow-y-auto">
          {issuesOpen && <IssuesPanel issues={issues} onClose={() => { setIssuesOpen(false); setServerIssues([]) }}
            onSelect={(id) => { setSelectedId(id); rf.fitView({ nodes: [{ id }], duration: 300, maxZoom: 1.2 }) }} />}
          {selected ? (
            <ConfigPanel node={selected} upstream={upstream} activeField={activeField} setActiveField={setActiveField}
              onChangeLabel={updateLabel} onChangeConfig={updateConfig} onDelete={deleteNode} onDuplicate={duplicateNode} onInsertVar={insertVar} />
          ) : (
            <div className="p-4 text-[12px] text-fg-subtle leading-5">
              <p className="font-medium text-fg-muted mb-2">Node inspector</p>
              <p>The palette mirrors the server node registry exactly. Save compiles the graph server-side - cycles, missing fields and invalid branches are rejected before activation.</p>
              <p className="mt-3 font-medium text-fg-muted mb-1.5">Shortcuts</p>
              <ul className="space-y-1">
                <li><kbd className="chip border-border">Drag</kbd> from palette to canvas (or double-click)</li>
                <li><kbd className="chip border-border">Del</kbd> remove selected node</li>
                <li><kbd className="chip border-border">Ctrl+Z</kbd> undo / <kbd className="chip border-border">Shift+Z</kbd> redo</li>
              </ul>
              <p className="mt-3 font-medium text-fg-muted mb-1.5">Simulate vs Run</p>
              <p><b>Simulate</b> walks the graph client-side for design feedback. <b>Run</b> (after save) enqueues the compiled DAG on the Redis Streams engine - real incident writes, real notifications, simulated responses audited.</p>
            </div>
          )}
        </div>
      </div>
    </div>
  )
}

// ---- issues panel ---------------------------------------------------------------

function IssuesPanel({ issues, onClose, onSelect }: { issues: GraphIssue[]; onClose: () => void; onSelect: (id: string) => void }) {
  return (
    <div className="border-b border-border bg-panel">
      <div className="flex items-center gap-2 px-3 py-2 border-b border-border">
        <TriangleAlert size={13} className="text-[color:var(--sev-warning-fg)]" />
        <span className="text-[12px] font-semibold">Validation</span>
        <span className="text-[11px] text-fg-subtle">{issues.filter((i) => i.level === 'error').length} errors - {issues.filter((i) => i.level === 'warn').length} warnings</span>
        <button className="ml-auto text-fg-subtle hover:text-fg cursor-pointer" onClick={onClose} aria-label="Close"><X size={13} /></button>
      </div>
      <div className="max-h-[200px] overflow-y-auto">
        {issues.length === 0 && <div className="px-3 py-2.5 text-[12px] text-[color:var(--sev-success-fg)] flex items-center gap-1.5"><CircleCheck size={13} /> Server compile passed - DAG accepted</div>}
        {issues.map((i, idx) => (
          <button key={idx} onClick={() => i.nodeKey && onSelect(i.nodeKey)}
            className="w-full text-left px-3 py-1.5 text-[11.5px] leading-4 flex gap-2 cursor-pointer hover:bg-hover">
            <span className={i.level === 'error' ? 'text-[color:var(--sev-critical-fg)]' : 'text-[color:var(--sev-warning-fg)]'}>
              {i.level === 'error' ? <CircleX size={12} className="mt-0.5" /> : <TriangleAlert size={12} className="mt-0.5" />}
            </span>
            <span className="text-fg-muted">{i.msg}</span>
          </button>
        ))}
      </div>
    </div>
  )
}

// ---- config panel -----------------------------------------------------------------

function ConfigPanel({ node, upstream, activeField, setActiveField, onChangeLabel, onChangeConfig, onDelete, onDuplicate, onInsertVar }: {
  node: RFNode
  upstream: RFNode[]
  activeField: string | null
  setActiveField: (k: string | null) => void
  onChangeLabel: (id: string, label: string) => void
  onChangeConfig: (id: string, key: string, value: unknown) => void
  onDelete: (id: string) => void
  onDuplicate: (id: string) => void
  onInsertVar: (key: string, template: string) => void
}) {
  const catalog = useCatalog()
  const def = catalog.def(node.data.type)
  if (!def) return <div className="p-4 text-[12px] text-[color:var(--sev-critical-fg)]">Unknown node type</div>
  const cat = CATEGORIES[def.category] ?? CATEGORIES.utility
  const cfg = node.data.config

  return (
    <div className="p-5">
      <div className="flex items-start gap-2 mb-3">
        <span className={cn('flex items-center justify-center w-8 h-8 rounded-md border shrink-0', cat.chip)}>
          {(() => { const I = catalog.iconFor(node.data.type); return <I size={16} /> })()}
        </span>
        <div className="min-w-0 flex-1">
          <input value={node.data.label} onChange={(e) => onChangeLabel(node.id, e.target.value)}
            className="w-full bg-transparent text-[13px] font-semibold outline-none border border-transparent focus:border-border rounded px-1 py-0.5 -ml-1" />
          <div className={cn('chip mt-1', cat.chip)}>{cat.label}</div>
        </div>
      </div>
      <p className="text-[11.5px] text-fg-subtle leading-4 mb-3">{def.desc}</p>
      <div className="id-mono text-fg-subtle mb-3 flex items-center gap-1.5">
        key: <span className="text-fg-muted" title={`Node key: ${node.id}`}>{node.id}</span>
        <button className="ml-auto flex items-center gap-1 hover:text-fg cursor-pointer" onClick={() => onDuplicate(node.id)}><Copy size={11} /> duplicate</button>
        <button className="flex items-center gap-1 hover:text-[color:var(--sev-critical-fg)] cursor-pointer" onClick={() => onDelete(node.id)}><Trash2 size={11} /> delete</button>
      </div>

      {def.fields.map((f) => {
        const value = cfg[f.key]
        const set = (v: unknown) => onChangeConfig(node.id, f.key, v)
        const common = 'w-full input'
        return (
          <div key={f.key} className="mb-2.5" data-field={f.key} onFocus={() => setActiveField(f.key)} onClick={() => setActiveField(f.key)}>
            <label className="label flex items-center justify-between">
              <span>{f.label}{f.required && <span className="text-[color:var(--sev-critical-fg)] ml-0.5">*</span>}</span>
              {f.type === 'expression' && <span className="text-[9px] normal-case tracking-normal text-fg-subtle font-normal">safe expression</span>}
            </label>
            {f.type === 'select' ? (
              <select className={common} value={String(value ?? '')} onChange={(e) => set(e.target.value)}>
                {(f.options ?? []).map((o) => <option key={o} value={o}>{o}</option>)}
              </select>
            ) : f.type === 'number' ? (
              <input type="number" className={common} value={String(value ?? '')} onChange={(e) => set(e.target.value === '' ? undefined : Number(e.target.value))} />
            ) : f.type === 'textarea' ? (
              <textarea rows={3} className={common} value={String(value ?? '')} onChange={(e) => set(e.target.value)} />
            ) : (
              <input className={common} value={String(value ?? '')} onChange={(e) => set(e.target.value)} />
            )}
          </div>
        )
      })}

      {/* Variable mapping */}
      <div className="border-t border-border pt-3 mt-1">
        <p className="label">Variable mapping {activeField && <span className="normal-case font-normal text-fg-subtle">into {def.fields.find((f) => f.key === activeField)?.label ?? activeField}</span>}</p>
        {upstream.length === 0 && <p className="text-[11px] text-fg-subtle">No upstream nodes.</p>}
        <div className="space-y-1.5">
          {upstream.map((u) => (
            <div key={u.id} className="card px-2 py-1.5">
              <div className="text-[11px] font-medium text-fg-muted truncate">{u.data.label}</div>
              <div className="flex flex-wrap gap-1 mt-1">
                <button className="chip border-accent/30 bg-accent-soft text-accent font-mono cursor-pointer hover:border-accent"
                  onClick={() => activeField && onInsertVar(activeField, `{{ nodes.${u.id}.output }}`)}>
                  {`{{ nodes.${u.id}.output }}`}
                </button>
              </div>
            </div>
          ))}
        </div>
      </div>
    </div>
  )
}
