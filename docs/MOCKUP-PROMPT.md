# Interactive Mockup — Master Prompt

Reuse this for any project. Fill in every `[BRACKET]`, then paste the whole thing
into your AI coding agent.

---

You are a senior product designer and full-stack engineer. Build an **interactive,
clickable web mockup** of [PRODUCT NAME] — [ONE-SENTENCE PURPOSE].

This must be a working application with realistic behavior, **not a static dashboard
or a stack of screen images**. Every visible control must do something; every page must
read and write a shared in-memory state so actions on one page visibly affect others.

## Scope — pages to build

[PAGES, e.g.: Overview, Inbox, Detail Workspace, Builder/Editor, History,
Settings, Admin — one line each describing the key interaction]

## Domain model

[LIST CORE OBJECTS + FIELDS + STATUSES, e.g.: Ticket(id, title, priority P1–P4,
status new→open→resolved→closed, assignee, tags, timeline, attachments…) and
their lifecycle transitions]

## User roles (for RBAC demo)

[ROLES, e.g.: admin / operator / approver / viewer — what each may and may not do.
Include a login screen with prefilled demo accounts so each role can be tried.]

## Non-negotiable quality rules

- Never present a dead control. Every button, toggle, filter, row-click and menu works.
- Simulated async everywhere: long-running processes advance step-by-step on timers
  (states: queued → running → [pauses/waiting] → completed/failed), updating live
  across all open pages.
- Clearly label anything simulated or synthetic (badge like "SIM" / "mockup data").
  Never imply live integrations exist.
- Deterministic seeded synthetic data (seeded PRNG) so reloads look stable.
- No lorem ipsum: realistic domain content (real-sounding names, IDs, timestamps
  relative to now, mono font for IDs/technical values).

## Stack

- React 19 + Vite + TypeScript **strict** (fix all `tsc` errors; noUnusedLocals on)
- Tailwind CSS v4 with semantic CSS-variable tokens (`--bg, --panel, --panel-2,
  --sidebar, --border, --fg, --fg-muted, --fg-subtle, --accent`) mapped through
  `@theme inline` so classes like `bg-panel text-fg-muted` auto-switch themes
- Zustand for app/UI state (stores with **actions**, not just setters)
- TanStack Query installed and wired (used for at least one polling view) so the
  mock layer can later be swapped for a real API without page rewrites
- React Router; Lucide icons; clsx; Recharts for charts; self-hosted Inter +
  JetBrains Mono via @fontsource-variable packages
- [ADD DOMAIN LIBS IF NEEDED, e.g.: React Flow for node/workflow editors]

## Design system (professional enterprise, 60-30-10)

- Dark: dominant `#0F1117`, panels `#202633`, sidebar `#0F1117`, accent `#6366F1`
- Light: dominant `#F8FAFC`, panels `#FFFFFF`, accent `#4F46E5`
- Base font-size 14px; dense tables (13px rows); `text-[11px]` meta text
- Restrained semantic colors (muted red/orange/amber/sky/emerald badges with
  `/15` opacity fills + `/30` borders — no neon, no glow, no decorative gradients,
  no oversized cards, animation only for state transitions)
- Persisted dark/light toggle; thin scrollbars; consistent 4px spacing rhythm

## Architecture

```
src/
├─ mock/        # typed synthetic data + generators (seeded PRNG), shaped 1:1
│               # like future API DTOs; domain constants (statuses, catalogs)
├─ stores/      # zustand: ui store (theme, sidebar, session, toasts, notifications,
│               # search) + data store (collections + actions that mutate, toast,
│               # notify, and append to an audit trail)
├─ components/  # ui.tsx primitives (Button/Badge/Modal/Drawer/Tabs/Toggle/StatCard/
│               # Progress/KV/LogConsole/EmptyState/Avatar), DataTable (sortable
│               # columns, dense), shell/ (Sidebar, Topbar, AppShell, GlobalSearch)
├─ features/    # one folder per page
└─ lib/         # cn(), relative/absolute time formatters, duration, download(), uid()
```

- Mock layer must be a clean boundary: pages consume stores only, so replacing
  `mock/` with an API client later changes nothing else.
- App shell: collapsible sidebar (grouped nav, live count badges), topbar with
  ⌘K global search overlay (search across all objects, keyboard navigable),
  notification center with unread badge, theme toggle, user menu.
- Toast system + notification feed; every mutation produces both.

## Interaction patterns to implement

1. Master–detail: dense filterable table/list + detail drawer or split pane with
   tabs (details / related items / activity timeline / raw JSON in mono).
2. Write flows: create, assign, comment, status transitions, close — each writes
   to the store, appends a timeline + audit entry, fires a toast.
3. If the domain has a flow/pipeline/editor: node canvas with palette (drag or
   double-click to add), typed connection validation + cycle prevention, select-node
   config panel generated from field schemas, variable insertion from upstream nodes,
   validation panel with clickable errors, undo/redo via snapshot stack (Ctrl+Z /
   Ctrl+Shift+Z), export/import JSON, and a **simulation mode** that walks the graph
   in topological order animating node states with a streaming log console and an
   "inject failure" toggle to demo error paths.
4. Live processes view: running/paused items with progress (e.g. "5/9 nodes"),
   status chips, cancel/retry actions that actually change state.
5. Detail logs: terminal-style log console (mono, colored levels, secret-redaction
   notes) — logs must correspond to the visible state transitions.
6. Charts only from real store-derived aggregates; label estimates as estimates.
7. History/audit page: append-only, hash-chained look, filterable, admin-only.

## Build order (do not skip ahead)

1. Scaffold + tokens/index.css + lib/utils
2. Design-system primitives + DataTable + shell + login
3. Mock data layer + stores with actions
4. Feature pages one by one (each compiling before the next)
5. `tsc` build passes with **zero errors**
6. Playwright headless smoke test: login, visit every route, perform one core
   interaction per page → **zero console/page errors** (fix until true)
7. Capture screenshots of the 4–5 flagship pages
8. README with a "Try this" table per page + run instructions

## Acceptance statement

Finish with: build output, smoke-test output, screenshot paths, and the list of
interactions that are fully wired vs. intentionally out of scope.
