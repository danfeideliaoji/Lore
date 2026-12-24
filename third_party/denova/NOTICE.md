# Denova visual and turn-submission references

2026-12-02: the inline state ledger ports the committed-state panel, preview modes,
change digest, and signed numeric meters from Denova revision
`1e2191c2fdfd524b7757118755b4123b24b5c71a`. Sources are
'web/src/features/interactive/components/story-state/StoryStateLedger.tsx',
'ChangesSummary.tsx', 'ledger-fields.tsx', 'number-meter.ts', and the ledger styles
from 'web/src/index.css'. The port uses native DOM, this project's committed
session data and local UI preferences, and its existing actor and world fields.
The upstream Apache-2.0 license is retained alongside this notice.

2026-11-23: the inline state panel uses the preview and expansion pattern from
Denova's `web/src/features/interactive/components/story-state/StoryStateLedger.tsx`.
The panel reads the local Lore session and uses the existing workbench styles.

2026-11-10 story state fields: the six field types, actor/world distinction,
numeric bounds and enum options are informed by `internal/interactive/actor_state.go`
and the story-state UI in the local Denova checkout (Apache-2.0). The local Go
validator, journal event, Agent integration and native browser editor are separate
implementations; they do not import Denova's runtime, presets or React components.
Later additions also reference the genre preset structure in
`internal/interactive/actor_state_preset_genres.go` and numeric display ideas in
`web/src/features/interactive/components/story-state/ledger-fields.tsx`.
The three local preset field lists are simplified adaptations, not copies of the
upstream preset runtime; manually authored state edits use this project's journal.

2026-10-28 progressive lore reading: tool names, keyword any/all filtering,
index/full results, direct unique-name reads and grounding instructions in
`internal/studio/agent_lore.go` / `agent_lore_tools.go` reference
`internal/agents/tools/lore.go` and `internal/agents/prompts/interactive.go`
from the Denova repository (Apache-2.0, upstream URL and retained license below).
Local changes use the current bound-book snapshot, existing native-tool loop,
shared call budget, Unicode body pages, disabled-entry exclusion and bounded
JSON results. Only actual body pages enter the committed read set. No Denova
lore writes, Agent SDK, load-mode system, Actor State or workspace runtime is
imported.

2026-10-27 narrative openings: `internal/studio/opening.go` adapts the text
extraction approach from `internal/book/character/character_card_sanitize.go`
and preset ordering from `character_card_opening.go` in the Denova repository.
Local changes retain the source card, collect multiple gametxt blocks, decode
HTML entities, remove code fences, and persist only a stable opening ID through
this project's existing new-story journal event. The native browser picker
does not import upstream React components or execute Tavern extensions.

The existing `internal/studio/index.html` visual tokens and layout reference the
Denova project: https://github.com/alfredxw/denova . The reference source
is `web/src/index.css` and the interactive story-stage UI.
The Denova license is Apache-2.0; its full text is retained in `LICENSE` here.
No upstream NOTICE file was found in the local source root.

2026-10-13 modifications for this project: replace static sample narrative and
sample state with local service data; simplify navigation to supported Lore
operations; implement independent browser transport, pending-action recovery,
model configuration, responsive layout and safe text rendering. No Denova
Agent runtime or application SDK is imported. The page uses this project's
identity and credits Denova as a visual reference.

2026-10-24 turn submission adaptation: `internal/studio/agent_plan_sections.go`
is adapted from Denova's `internal/interactive/branch_plan_sections.go`.
The submission/ready receipt protocol and reusable document/section plan
contract in `agent_submission.go`, `agent_plan.go` and `agent_turn.go` follow
`internal/agents/tools/interactive_story.go` and
`internal/interactive/turn_submission.go` from the local Denova checkout.
Upstream: https://github.com/alfredxw/denova (Apache-2.0, license retained here).
Local changes use this project's state schema, synchronous HTTP transport,
bounded call budget, existing source validation and atomic story journal.
No Denova Agent runtime, application SDK, branch system or rule engine is imported.

2026-10-25 workbench refinement: the local HTML/CSS/JavaScript interface follows
the resource navigation, reading surface, composer and responsive panel ideas in
Denova's WorkbenchShell, InteractiveLayout, StoryStageControls and
StoryStageComposer. Local code implements accessible tabs, display preferences,
mobile drawers and existing project forms without importing React components or
the upstream runtime. Icons are local generic line drawings. The project retains
its own identity, APIs, persistence behavior and supported feature boundaries.

2026-10-27 streaming adaptation: request-local content/reasoning accumulation
and response ordinals reference `agent/definition_engine_context.go`; reasoning
replay for tool continuations references `agent/providers/builtin/registry.go`.
The SSE display boundary references `internal/api/handlers/handler_interactive_chat.go`
and `internal/api/sse/task.go`. Separate prose/thinking/tool display and animation
frame batching reference `web/src/features/interactive/components/story-stage/use-live-message-accumulator.ts`.
These paths were read from the Denova repository (upstream URL and Apache-2.0 license above).
Local implementations are `llm_stream.go`, `stream_event.go`, `action_stream_http.go`,
`action-stream.mjs` and `live-turn.mjs`, with integration in the existing Lore
Agent and browser client. They use Go net/http and native browser APIs, bounded
request cancellation and this project's original Sync commit boundary. No
upstream Task manager, event replay store, SDK, React components or agent runtime
is imported. Later versions retain bounded response diagnostics in the local story journal.
