---
PLAN: "refactor!: appkit sides by folder (BUILD D34)"
---

> Read AGENTS.md at the repo root before any change. Moved here when BUILD_DESTINATIONS_MASTER_PLAN closed (2026-12-07).

`gotest` reports 3 `sides` warnings: `browser/notices_wasm.go` and `browser/notices.go` (a platform pair) and `render_ssr.go`.
Per D34 and its clarification (2026-12-07): the pair becomes one implementation; code that imports `syscall/js` goes to
`frontend/`, the rest of `browser/` compiles on both platforms and needs no special folder. The package name `browser` is not
one of the sides (root, `frontend/`, `backend/`, `buildassets/`): rename it in this plan (consumers: generated `web/browser/main.go`
of `appkitc`, `mjosefa-cms`, `misitio`). Done when `sides` reports 0 for `appkit`.
