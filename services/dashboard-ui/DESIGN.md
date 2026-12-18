# Dashboard UI Design Guide

This guide defines the visual and design conventions for the Nuon dashboard `client/` SPA: Stratus
tokens, spacing rhythm, anti-slop rules, interaction patterns, and accessibility. The goal is UI
that is indistinguishable from the rest of the product — same components, same tokens, same spacing
rhythm, same interaction patterns. **Consistency first, cleverness never.**

This document defers to two others — do not restate or reinterpret their rules here:

- **Code conventions** (architecture, container/component pattern, stories, icons, dates, modals):
  [AGENTS.md](./AGENTS.md)
- **All user-facing copy** (voice, capitalization, buttons, modals, toasts, empty states, errors):
  [COPY_STYLE.md](./COPY_STYLE.md)

The **visual** source of truth is the Stratus Figma file (see below).

### Stratus design system (Figma)
The complete component index — every component, variant, token, and where it lives — is in the
Stratus Figma file:

> **Stratus Design System (Figma):**
> https://www.figma.com/design/K3IcokRSyYRkH2tsr1KMhV/Stratus-Design-System?node-id=11190-79898

When a user asks for a design pattern, component, or "where does X live", point them to this file so
they can see the link index and locate the exact node. If a connected Figma MCP is available, pull
the node context directly from this file instead of eyeballing.

---

## 0. Operating principles (read first)

1. **Reuse before you build.** Almost everything already exists in `components/common/` and
   `components/surfaces/`. Find the existing component/pattern and use it. Do not hand-roll a button,
   modal, table, badge, dropdown, or input.
2. **Match the nearest precedent.** Before designing a screen, find the most similar existing screen
   and mirror its structure, spacing, and component choices. Consistency with what ships beats a
   locally "nicer" one-off.
3. **Use tokens, never raw values.** Colors, spacing, radius, type, motion all come from Stratus
   tokens (see §2). Hardcoded hex, arbitrary `px`, or off-scale spacing is a defect.
4. **Less chrome.** Prefer the lightest structure that communicates hierarchy. Extra borders,
   nested cards, and boxes are usually wrong (see §4, anti-slop).
5. **Ask only when truly blocked.** Otherwise pick the option most consistent with existing
   patterns and proceed, noting the decision.
6. **Stop before a new pattern.** A new component, token, or interaction needs an explicit yes
   before it is built. Name the existing options you rejected. The index of what to copy is
   [client/components/PATTERNS.md](./client/components/PATTERNS.md).

---

## 1. Component library (use these)

Surfaces: `Modal`, `Panel`, `Toast` (`components/surfaces/`).
Common (`components/common/`), non-exhaustive: `Button`, `Card`, `Badge`, `Banner`, `Divider`,
`Dropdown`, `Menu`, `Expand`, `ShowMore`, `ToggleButton`, `Icon`, `Link`, `Text`, `Time`, `Duration`, `Cron`, `Status`,
`LabeledStatus`, `LabeledValue`, `KeyValueList`, `PropertyGrid`, `ID`, `Hash`, `ClickToCopy`, `Code`,
`CodeBlock`, `JSONViewer`, `Loading`, `EmptyState`, `Avatar`, `Group`, `HeadingGroup`, `BackLink`.

Rules:
- Prefer these over native elements. Native `<button>`, ad-hoc `<input>`, or a bespoke table is a
  smell unless the design system genuinely lacks the primitive.
- Use semantic helpers for data: `Time` for timestamps (never manual date formatting), `Duration`,
  `ID`/`Hash`/`ClickToCopy` for identifiers, `Status`/`Badge` for state, `LabelBadge` for resource
  labels (never a raw `Badge` over a `labels` map), `Code`/`JSONViewer` for payloads,
  `LabeledValue`/`PropertyGrid`/`KeyValueList` for key→value display.
- Anything using `Modal`/`Panel`/`Toast` (or `useSurfaces`) must be mounted under `SurfacesProvider`
  — including Ladle stories, or it throws. In stories, use the `ModalStory`/`PanelStory` helpers
  from `components/__stories__/helpers.tsx`.
- Code conventions for these components (container/component split, stories format, icon imports,
  date handling) live in [AGENTS.md](./AGENTS.md) — follow it rather than restating rules here.

### Rendered-string taxonomy (casing, font, chip)

Every string rendered in the UI is exactly one of three classes; the class fixes its casing, font,
and (when it's a chip) its component. Classify with the tests, then apply the treatment. Full
decision record: [UXDR 019](./.planning/ux/019-uxdr-rendered-string-taxonomy.md).

| Class | Test | Casing & font | Component |
|-------|------|---------------|-----------|
| **Identifier** — user-typed or external-system-defined (names, IDs, k8s kinds, terraform/cloud resource types, image tags, paths, versions, label keys/values) | Could a user need to copy this exact string into a terminal, config, or search? | Verbatim, never re-cased, **mono** | `ID`, `Code`, `Badge variant="code"`, `LabelBadge`, `Text family="mono"` |
| **API vocabulary** — enums our platform defines (statuses, trigger/workflow/plan/step types, ops) | Is the full value set enumerable from our Go code? | `humanize()` (snake/kebab → words → sentence case, acronyms preserved), **sans** | `Status` (lifecycle) or `Badge` default variant (static classification) |
| **UI copy** — written by us | Neither of the above | [COPY_STYLE.md](./COPY_STYLE.md) | any |

- **`humanize()` (`utils/string-utils.ts`) is the only place vocabulary gets cased** — never
  `toSentenceCase`/`toTitleCase`/hand-rolled re-casing at a call site. `Status` humanizes for you.
- **Chip pick:** value changes on its own while you watch (lifecycle) → `Status`; static
  classification (type/kind/count/version) → `Badge` (`variant="code"` iff the content is an
  identifier, default sans variant iff vocabulary); user-defined key:value label → `LabelBadge`.
- **mono ⇔ identifier.** Nothing else is mono; no identifier is sans.
- **Never re-case a string that contains a user identifier** (e.g. a step name like `Sync and plan
  some-name`) — render it verbatim. **Free-text API sentences** (`status_human_description` and
  friends) are server-authored copy → render verbatim; quality issues are fixed at the Go source,
  never client-side.

---

## 2. Stratus tokens (single source of truth)

Defined in `styles.css` via `@theme inline` and `:root` (light) + `prefers-color-scheme: dark`.
**Never introduce raw hex or off-scale values — reference these.**

### Color scales (50→950)
`primary` (purple, brand — 600 = `#8040BF`), `blue`, `green`, `orange`, `red`,
`cool-grey` (light-mode neutrals), `dark-grey` (dark-mode neutrals).

### Semantic / theme-aware tokens (preferred over picking a raw scale step)
- Page background: `--background` · neutral surface: `--background-neutral`
- Elevation fills: `--elevation-0` … `--elevation-3` (utilities `bg-elevation-0` … `bg-elevation-3`)
- Text: `--foreground`
- Border: `--border-color` (light `#dee3e7` / dark `#27252a`)
- Code surface: `--bg-code`
- Brand gradient (text): `.text-gradient`

### Surface convention (light ↔ dark must always be paired)
- Default surface: page `--background` (`--elevation-0`).
- Secondary surface (e.g. table headers, subtle fills): `bg-cool-grey-100 dark:bg-dark-grey-700`.
- Borders/separators: rely on the border token (see §4) — light `cool-grey`/dark `dark-grey` family.
- Accent / interactive text: `text-primary-600 dark:text-primary-400`.
- Focus ring (purple): `rgba(128,64,191,0.64)`.

### Elevation

A fill step, not a shadow and not a z-index. `Card`'s `shadow-sm` is unchanged. Each step moves a little away from the page — slightly darker in light mode, slightly lighter in dark mode — and stays inside the contrast of `--foreground` and `Text theme="neutral"`, and on the page side of `--border-color`, so type and dividers still read.

Only the default light and dark themes step. Classic, high contrast, and monochrome keep every step equal to the page.

| Step | Fill | Use |
| --- | --- | --- |
| `0` | Page (`--background`) | The page, `Panel`, and `Modal`. They share the page fill; the overlay, border, and shadow separate a modal or panel from the page. `Card` defaults here and paints nothing, so it inherits. |
| `1` | `--elevation-1` | A card on the page that should read as its own surface. `Card elevation="1"`. |
| `2` | `--elevation-2` | A card nested inside a step-1 card. |
| `3` | `--elevation-3` | A card nested inside a step-2 card. |

- Climb one step from the parent. Page, panel, or modal → `1`. A step-1 card → `2`. A step-2 card → `3`. A step-2 or step-3 card on the page reads as an overlay that isn't one.
- Form fields are tinted, not filled: `bg-black/6` in light mode and `bg-white/6` in dark mode, so they sit a little darker or lighter than whatever they are on. Their border is `--field-border` (`cool-grey-400` / `dark-grey-200`), darker or lighter than that tint, because the page border token sits on top of the tint and disappears. Don't give a field an opaque dark fill; on a raised surface it reads as a hole.
- Don't put a lower step inside a higher one. It cuts a hole back toward the page. Inside a panel or modal, leave cards at the default so they inherit that surface; separate them with spacing, type, or the border.
- Same-step neighbors don't separate by fill. Use spacing or a border.
- Don't fake a step with `bg-cool-grey-*` / `bg-dark-grey-*`. Use the `Card` prop or `bg-elevation-*`.

### Type
- Sans: **Inter** (`font-sans`), Mono: **Hack** (`font-mono`).
- Weights are tokens: `normal` 400, `strong` 500, `stronger` 600. Use `Text` `weight="strong"`
  etc.; do not reach for arbitrary `font-bold`/`font-semibold`.
- Use `Text` `variant` (`h1 | h2 | h3 | base | body | subtext | label`, default `body`) and `theme`
  (`default | neutral | info | warn | error | success | brand`) instead of raw size/color. For muted
  secondary text use `theme="neutral"` (there is no `tertiary` theme).

### Motion
- Easing: `ease-cubic`. Durations: `--duration-fastest` 150ms, `--duration-fast` 250ms.
- Keep transitions subtle and fast; animate opacity/transform, not layout.

**Every light-mode token you add must have its dark-mode pair.** A color that only looks right in one
theme is a defect.

---

## 3. Spacing, layout & rhythm

- Use the Tailwind spacing scale (multiples of 4px). No arbitrary values like `gap-[13px]`.
- **`Card`** defaults to `p-6` / `gap-6` (24px). If you override one, override both so padding and
  child spacing read intentionally:
  ```tsx
  <Card className="!p-4 !gap-4">…</Card>   {/* a consistent 16px rhythm */}
  ```
  Never mix `!p-4` padding with the default `gap-6` — mismatched rhythm is a slop. (`PageSection`
  is the exception: it has a `flush` prop — use it instead of `!p-0 !gap-0`, per AGENTS.md.)
- **Full-bleed dividers:** a divider inside a padded card must reach the card edges. Offset by the
  exact padding:
  ```tsx
  <Card className="!p-4 …"><hr className="-mx-4" /></Card>   {/* -mx must equal the padding */}
  ```
- Establish hierarchy with **spacing and type weight**, not with borders and boxes.

---

## 4. Anti-slop rules (do not do these)

These are the specific inconsistencies that make the UI look "off". Treat each as a bug.

1. **Don't restyle borders.** Stratus globally pins every `border*` to `--border-color` at a 1px
   width. Do not set custom border colors (`border-red-300`, `border-cool-grey-400`, …) or custom
   widths (`border-2`, `border-l-4`) for layout chrome. Borders are uniform, thin, and tokenized.
   A heavier or differently-colored side border is a slop. (Color is fine only where it is *semantic*
   state via an existing component, e.g. a `Banner`/`Status` variant.)
2. **No deviating colors.** No raw hex, no off-palette shades, no "close enough" greys. Pull the exact
   token. If you think you need a new color, you almost certainly don't — flag it for the user.
3. **No unwanted bounding boxes.** Don't wrap content in an extra `Card`/`border rounded` just to
   "group" it. Cards nested in cards, or a box around a single value, add visual noise. Use spacing,
   a `Divider`, or a `LabeledValue` instead. Add a container only when it represents a real, separable
   surface.
4. **No off-scale spacing/radius.** Stick to the spacing scale and the system's radius tokens
   (`rounded-md`, `rounded-lg`). No `rounded-[7px]`.
5. **No font ad-hocery.** No arbitrary sizes/weights; use `Text` props and the weight tokens.
6. **No layout-thrash animation / flicker.** See §7 (container queries) — labels must not flip
   between states on interaction.
7. **No orphaned dark mode.** Every surface/border/text color must be correct in both themes.
8. **Never two primary buttons on a page.** A page (or any single view/surface) has exactly one
   `variant="primary"` action — the single most important thing the user is expected to do here.
   Every other action, including the CTA in an empty state, is `secondary`/`ghost`. This holds even
   when the page's primary button is disabled — a disabled primary still counts, so don't add a
   second primary elsewhere to compensate. If two actions feel equally important, one of them isn't.
9. **No ad-hoc string casing.** Rendering a raw API enum (`{role.type}`, `{step.type}`) or
   re-casing vocabulary at a call site (`toSentenceCase`/`toTitleCase`/hand-rolled) is a slop —
   route vocabulary through `humanize()`, and see §1's rendered-string taxonomy. A new
   `Record<string, string>` display map whose entries just equal `humanize(key)` is dead weight.
   A `Badge` rendering a lifecycle status (use `Status`), a mono/`variant="code"` chip over
   vocabulary, or a sans chip over an identifier are all mis-classifications.
10. **No link slop.** A trailing `CaretRightIcon`/`ArrowRightIcon` on a link, a hand-placed
    `ArrowSquareOutIcon` next to an external link (the icon is component-owned via `isExternal`),
    a text-size class on a `Link`, a non-"View" link verb ("See"/"Open"/"Go to"), or an
    icon-only `<Button href><Icon/></Button>` used as row navigation are all slop. See §5 "Links".

---

## 5. Core interaction patterns (match these exactly)

### Collapsible header ("Show more / Show less")
Make the whole header row the control; keep it keyboard accessible. A `<div role="button">` is
acceptable here (and only in cases like this) because the control is a full row containing other
content — `Button` cannot represent it. For ordinary actions, always use `Button`. The label + icon
on the right is plain `Text` + `Icon` — copy the markup below rather than inventing new classes.
```tsx
<div
  role="button" tabIndex={0} aria-expanded={expanded}
  onClick={() => setExpanded(p => !p)}
  onKeyDown={(e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); setExpanded(p => !p) } }}
  className="flex items-center justify-between gap-3 cursor-pointer select-none rounded-md transition-colors hover:bg-black/5 dark:hover:bg-white/5 focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary-400/80"
>
  <div className="flex items-center gap-1.5 min-w-0">…</div>
  <Text as="span" variant="subtext" weight="strong" flex nowrap className="shrink-0 text-primary-600 dark:text-primary-400">
    {expanded ? 'Show less' : 'Show more'}
    <Icon variant={expanded ? 'MinusIcon' : 'PlusIcon'} size={14} />
  </Text>
</div>
{expanded && <>…</>}
```

Overflowing content with no header row — a commit message — is `ShowMore`. Wrap it, don't pass a
string; it measures its own children and only adds the toggle when the content exceeds `lines`
(default 3) or `maxHeight`. That is the commit body on the app overview. See PATTERNS.md "Choosing
a control".

### Modal
- Sizes `sm | default | lg | xl | full` (`default` when unset). Use `xl` for dense content (build
  lists, metadata, multi-field forms).
- Constrain tall content (`className="h-[80vh]"`) so it scrolls internally.
- The standard pattern is **two components** — a Modal component plus a Button component that opens
  it via `useSurfaces().addModal` (see "Modal and Panel Components" in [AGENTS.md](./AGENTS.md)).
  The `triggerButton` prop is a shortcut for trivial, single-trigger cases only.

### Select
- Use native slots: `labelProps`, `helperTextProps` — don't hand-build label/helper text.
- Helper text defaults to muted `subtext` styling — pass copy through `helperText`, don't restyle it.
- Label and helper copy follow [COPY_STYLE.md](./COPY_STYLE.md) (sentence case, "(optional)"
  suffix on the label, no repeating the label in help text).
- Represent "default / none" as the **first option in the dropdown**, not a separate reset button.

### Checkbox with description
Whole label block (title + description) must be clickable. `labelText`/`labelTextProps` are nested
inside `labelProps`:
```tsx
<CheckboxInput
  labelProps={{
    labelText: (
      <>
        <Text weight="strong">Deploy dependents</Text>
        <Text variant="subtext" theme="neutral">…</Text>
      </>
    ),
    labelTextProps: { as: 'div' },
  }}
  className="items-start"
/>
```

### Buttons
- Use `Button`. A raw `<button>` is only for a control `Button` cannot represent, such as a
  full-width disclosure row. It still needs `cursor-pointer`, a hover background in both themes,
  and a visible focus state. The browser's default arrow cursor is not acceptable, and
  `focus:outline-none` with nothing in its place is not a focus state.
- Variants: `primary | secondary | ghost | danger | tab | icon`. One question decides which:
  - Ordinary action → `secondary`, the default. Pass no `variant` at all.
  - The single most important action on the screen → `primary` — never two on one page (§4.8).
  - A destructive action → `danger`.
  - UI chrome, not a page action — opening/closing the sidebar, expanding a diff section or row,
    the `ShowMore` control, the panel-trigger link on a table row — → `ghost` (or `icon` for
    icon-only chrome, square, `aspect-square rounded-md !p-0`).
  - A tab inside `Tabs` / `TabNav` → `tab`, set internally by those components. Never by hand.
  - `ghost` for an ordinary action (a submit, a create button, a row action) is a defect, not a
    lighter style — it reads as disabled or as chrome.
- **Size:** every component with a `size` prop defaults to its default size. **Agents must never
  pass `size` on `Button`** (`size="sm"`, `size="xs"`, etc.) unless a human explicitly asked for
  that smaller size in the request. Toolbars, table chrome, bulk actions, and modals still use the
  default. "It looked too big" / "dense UI" is not a reason. For other components, passing `size`
  still needs a reason the change states. See [PATTERNS.md](./client/components/PATTERNS.md)
  "Choosing a control".

### Button tooltips (disabled reasons + nudges)
The `Button` owns its tooltip via `tooltipProps` — **never hand-wrap `<Tooltip>` around a `Button`,
and never put `title=` on a button** (both are review smells). `Button` solves the disabled-hover
problem internally: with `tooltipProps` + `disabled` it renders `aria-disabled` (not native
`disabled`, which swallows pointer events), so the reason shows on hover **and** keyboard focus.
```tsx
<Button disabled tooltipProps={{ tipContent: 'Sync the app config first' }}>Trigger run</Button>
```
- **Every disabled button whose reason isn't obvious from context gets a `tooltipProps` reason.**
  Reason copy follows [COPY_STYLE.md](./COPY_STYLE.md): sentence case, explains the unmet condition,
  fragment (no trailing period). A plain-string `tipContent` auto-wraps in `Text` `subtext`.
- "Obvious from context" (→ **no** tooltip needed): the label already changes for an async op
  ("Saving…"), form fields show their own validation errors, a type-to-confirm input sits right
  above, or it's a pagination/positional convention (first item can't move up).
- **Nudge** (a controlled tooltip opened by app state, not hover) uses `useNudge(trigger)` +
  `tooltipProps={{ isOpen, disableHover: true, tipContent }}` — don't re-implement the timer.

### Page shells & headers (`ListPage` / `SectionHeader` / `DetailPage` / `DetailHeader`)

Never hand-assemble a page shell or a heading row. Four scaffolds own it. Full decision records:
[UXDR 020](./.planning/ux/020-uxdr-page-shell-scaffolds.md) (list/section),
[plan 024](./.planning/ux/024-plan-detail-scaffolds-and-convergence.md) (detail/run).

| Scaffold | Use for | Renders |
|----------|---------|---------|
| **`SectionHeader`** | The one sanctioned heading row: `{ title, description?, status?, actions? }` | `variant="page"` → the row inside a `PageHeader` (h1, `h3` type scale). `variant="section"` (default) → the same row as a plain flex row (h2, `base` scale) at the top of a `PageSection`. |
| **`ListPage`** | A page or section listing one resource | `SectionHeader` + `createAction` slot + body. `variant="page"` owns `PageLayout → PageContent → PageSection`; `variant="section"` renders a bare `PageSection`. |
| **`DetailHeader`** | The identity header of one resource: `SectionHeader`'s row plus `{ backLink?, icon?, id?, identity?, metadata? }` | `BackLink` → heading row → ID/identity line → metadata `Card` → `children`. `variant="page"` supplies its own page padding (for a layout's header slot, directly under `PageLayout`); `variant="section"` (default) is padding-free, for use inside a `PageSection`. |
| **`DetailPage`** | The shell for a detail/run/document page | `PageSection` (a container-query root) + `header` + `banners` + optional routed `TabNav` + body. Same `variant` shell rule as `ListPage`. |
| **`HistoryPanelButton`** | An entity page's related history | A header `actions` button that opens the history in a `Panel`. The page body stays full width at every breakpoint — history never takes a column. |

**`SectionHeader` or `DetailHeader`?** One question: *does the header identify a resource?* A
resource ID, `BackLink`, label badges, a status chip, timestamps, or a metadata block → it is an
**identity header** → `DetailHeader`. A page or section that just names what you are looking at
("Components", "Install state", "Processes") → `SectionHeader`. `DetailHeader` renders
`SectionHeader`'s row internally, so the two never disagree about the heading row itself.

- **Shell ownership:** mounted via a parent layout's `Outlet` → `variant="section"`, never a
  `PageLayout`. Top of a route tree → `variant="page"`. The scaffold does this for you; no hybrids.
- **Two slots only.** Heading group left, actions right. Metadata (IDs, timestamps, badges, grids)
  is content **below** the row — never a second header column.
- **Create button:** a page listing a UI-creatable resource gets exactly one create button, in
  `createAction` (primary, verb + object). The empty state may repeat it; the header button never
  disappears once the list has items. System-created resources (builds, workflows, runner jobs) get
  none. Non-create header actions go in `actions`.
- **No search/filter/pagination slot** — `Table` and `Timeline` own those internally (`enableSearch`
  defaults on; pass `pagination` and `filterActions` to the table, not the page).
- Non-list section pages (documents, config pages, tab layouts) use `SectionHeader` inside their
  existing `PageSection` — `ListPage` is for the list archetype.
- **Every detail page's metadata is a `Card` below the heading row**, built from `LabeledValue` /
  `LabeledStatus` — pass it to `DetailHeader`'s `metadata` slot. There is no value-count threshold
  and no inline top-right metadata block.
- **Run pages always use routed `TabNav`**, landing on a **Summary** tab, ordered
  Summary · Logs · Trace · component-type tabs. Summary is `RunSummary` — the failure reason,
  timing milestones, and the runner-job breakdown. Unrouted `Tabs` is a segmented control for
  facets of one dataset inside a section, never page structure.
- **Entity pages start as full-width sections + a `HistoryPanelButton`** and graduate to routed
  `TabNav` at a third independent concern (history then folds into a history tab).
- **Review smells:** a hand-rolled `PageHeader` + `HeadingGroup` + actions `div`; a raw
  `HeadingGroup` or `BackLink` + heading `Text` as a detail-page header; a heading `Text` with no
  `HeadingGroup`; an Outlet child rendering `PageLayout`; a create button living in the table's
  `filterActions` or only in the empty state; any hand-rolled history rail column (a
  `grid-cols-12` split reserving space for a timeline); a resource's metadata rendered as a second
  header column.

```tsx
// Top-of-tree list page
<ListPage variant="page" title="Installs" description="View and manage all deployed installs here."
  createAction={<CreateInstallButton variant="primary" />}>
  <InstallsTable shouldPoll />
</ListPage>

// Outlet child list page (app/install SubNav children, settings children)
<ListPage title="App actions" description="Configure and run day-2 operations on your installs.">
  <ActionsTable />
</ListPage>

// Non-list section page
<PageSection>
  <SectionHeader title="Install state" description="Raw state data for this install."
    actions={<DownloadStateButton />} />
  <JSONViewer data={state} />
</PageSection>

// Run page — identity header + banners + routed tabs (the layout renders the tab content)
<DetailPage
  header={<DeployHeader component={component} workflow={workflow} stepId={step?.id} />}
  banners={deploy?.composite_error ? <CompositeError error={deploy.composite_error} /> : null}
  tabNav={{ basePath, tabs }}
>
  <Outlet context={{ component, workflow, step }} />
</DetailPage>

// The identity header itself
<DetailHeader
  icon={<ComponentType type={component?.type} displayVariant="icon-only" />}
  title={`${deploy?.component_name} deploy`}
  id={deploy?.id}
  identity={<Time time={deploy?.created_at} format="relative" variant="subtext" theme="info" />}
  actions={<ManagementDropdown … />}
  metadata={<><LabeledStatus label="Status" … /><LabeledValue label="Duration">…</LabeledValue></>}
/>

// Entity page — full-width sections, related history behind a header button
<DetailPage
  header={<DetailHeader backLink={false} title="Sandbox details" id={install?.sandbox?.id}
    actions={<><HistoryPanelButton title="Sandbox history" history={history} /><ManagementDropdown /></>} />}
>
  <SandboxConfigCard config={sandboxConfig} />
</DetailPage>
```

### List bodies & drill-down (`Table` / `Timeline` / `Cards`)

A list page's body is one of three renderings, and the page has exactly **one** disclosure
mechanism. Decision records: [keystone 010](./.planning/ux/010-page-archetypes-and-variants.md),
[plan 025](./.planning/ux/025-plan-list-body-disclosure-convergence.md).

**Body variant — answer in order:**

| Test | Body |
|------|------|
| The items *exist* and you compare them by attribute (name, status, owner, counts) | **`Table`** (default) |
| The items *happened* — the axis is time, every row carries a status | **`Timeline`** |
| The item's *content* is the point and there is nothing to compare column-wise | **`Cards`** (restricted) |

Falsifiable checks: if you can name three column headers for the collection, it is a `Table`. If
the primary sort is `created_at` and each row has a status, it is a `Timeline`. `Cards` require a
written exception — cards are never a styling upgrade for a resource collection, and "it looks
nicer as cards" is not one.

**Drill-down — what opening a row does:**

| Test | Drill-down |
|------|-----------|
| The item has its own lifecycle: actions performed on it, logs/runs, a link someone would share | its own **page** |
| Read-only inspection where keeping list context is valuable | **panel** |
| A few scannable lines with no sub-structure | **expand** |

Falsifiable check: if the disclosed content contains a diff, a nested collection, its own tabs, or
its own actions, it is **not** an expand.

**Panels copy `InstallResourceDetailPanel`'s shape** until the shared panel-detail layout is
extracted (tracked in 025): `size="half"`, a plain string heading, a status + `ID` row, a 2-column
`LabeledValue` grid, then `Divider dividerWord="…"` sections. Open it from the row's **identity
cell** — the name/version cell rendered as `Button variant="ghost"` with `panelTriggerClass`
(`components/surfaces/panel-trigger.ts`). Not a whole-row click (rows carry dropdowns and links),
not a trailing "Details" or "View →" button.

**One disclosure mechanism per page.** Cards + expands + panels on one screen is a defect. Folding
a *group* of table rows (a collapsible group header) is not item disclosure and does not count.

**No view switchers.** One right rendering per list, chosen by the tests above.

**Sanctioned exceptions — do not "fix" these:**
- Announcements cards on the org dashboard (010).
- `BranchCards` on the app branches page (010, re-ruled 2026-08-27 — composite latest-run and
  plan-sentence fields, small list).
- The `ActiveWorkflows` cards above the install Workflows timeline (2026-08-28) — the same
  resource rendered twice on one page, kept by explicit team request as an at-a-glance
  "running now" block.

### Labeled-data components (`LabeledValue` / `KeyValueList` / `PropertyGrid`)

Which component renders labeled data is fixed by who names the fields and the shape of each datum.
Classify with the tests, then apply the treatment. Full decision record:
[UXDR 022](./.planning/ux/022-uxdr-labeled-data-components.md).

| Component | Test | Data shape |
|-----------|------|------------|
| **`LabeledValue`** (composed into a metadata block) | Did we write the label in the code? | Author-designed field set — labels are UI copy (`Status`, `Created`, `Cluster IP`). Sentence case. |
| **`KeyValueList`** | Is this a key → value mapping from the API/user? | Semantically a map — each key's value IS the datum (outputs, env vars, tags, rendered TF/Helm/K8s values, log attributes). Keys/values are identifiers: mono, verbatim, **never re-cased**. |
| **`PropertyGrid`** | Records with author-named columns, not a mapping? | Array of records whose columns we name (`{name, default, required}`, `{field, type, description}`). Field count is irrelevant — a two-field record is still a record; what disqualifies `KeyValueList` is that the second field isn't "the value of" the first. |

- **`PropertyGrid` vs `Table` boundary:** `PropertyGrid` is static, descriptive records embedded
  in a detail context. The moment the surface needs pagination, search, sorting, row actions, or
  row drill-down, it is a `Table` (see below). A `PropertyGrid` carrying any of those is a violation.
- **Header/label casing:** `LabeledValue` labels and explicit `PropertyGrid` headers are UI copy →
  sentence case. `PropertyGrid`'s auto-derived headers route through `humanize()` (never
  hand-rolled title casing). `KeyValueList` keys are never re-cased.
- **Review smells:** a hand-rolled label/value `Text` stack (`flex flex-col` with a neutral
  subtext label above a value → use `LabeledValue`); a 2-column `PropertyGrid` (it's a map →
  `KeyValueList`, or author-labeled metadata → `LabeledValue` block); a `PropertyGrid` with row
  actions/pagination (→ `Table`); re-cased `KeyValueList` keys.

### Tables
Prefer the Stratus `Table`. If you must hand-roll (e.g. inside a modal), mirror its styling:
- Header row on the secondary surface: `bg-cool-grey-100 dark:bg-dark-grey-700`.
- Header cells `py-3 px-4 font-normal font-sans` (not bold), rounded top corners on the ends.
- Body rows separated by `border-t` (token color, never a custom border), `align-top`,
  `whitespace-nowrap` for fixed cols.
- Use an inline table over an accordion when each row's content is short and scannable.

### Loading states — primitives own skeletons
The rule in one line: **use the component's built-in loading state; never add a separate skeleton
that recreates it.** `Skeleton`, `TableSkeleton`, and `TimelineSkeleton` are internals of `common/`
and do not appear in a view or feature. A hand-measured skeleton is a second implementation of the
layout — it drifts from the real component, and that drift is the swap jank.

- **Chrome and labels always render real.** Breadcrumbs, headings, section titles, modal
  chrome, and a `LabeledValue`'s label are content the client already knows — render them as real
  text during load. Only the unknown *value* shimmers.
- **Primitives own their skeleton via a `loading` prop.** `Text`, `LabeledValue`,
  `LabeledStatus`, `ID`, `Time`, `Duration`, `Badge`, `Status`, and `Code` take
  `loading?: boolean` (+ `loadingWidth?: number` in `ch` to size the shimmer). Height comes free
  from the variant's line-height. A loading surface is *itself* with `loading` primitives inside —
  the container passes `isLoading` down and the presentational component fans it into `loading`
  props.
- **Collections own their skeleton via `isLoading`.** Pass `<Table isLoading>` / the `Timeline`
  loading state — never a bespoke row skeleton.
- **Spinner only for unknown shape.** `<Loading variant="large" />` is for content whose *shape*
  isn't known until the fetch returns (plan diffs, dynamic-field forms like `LoadAppConfigs`,
  unknown outputs). Known shape → loading primitives; unknown shape → spinner. No full-page
  spinners, no bespoke page-skeleton blocks.
- **Cold loads only.** List/detail `useQuery` sites use `placeholderData: keepPreviousData` so
  revisits render cached data instantly and refresh in the background; loading states are for true
  cold loads. (SSE-backed views already write straight to the query cache — leave them alone.)
- **Do not build a standalone `*Skeleton` component.** Direct use of `common/Skeleton` in a
  feature component is a review smell — it's the low-level block the primitives use internally.

### Destructive confirmation
Follow the three severity tiers in [COPY_STYLE.md](./COPY_STYLE.md) (simple confirm → warning
banner → type-to-confirm). For tier 3, require typing the **exact identifier** (e.g. the org name),
not a generic phrase:
```tsx
const orgConfirmText = org?.name || orgId
<AdminActionCard inputText={orgConfirmText} … />
```

### Links — the taxonomy (copy, icon, size)
Every content link is exactly one of three classes; the class fixes copy, icon, and size.
**Destination decides first: anything leaving the app is an external link, whatever its text.**
(Nav-chrome — sidebar/MainNav, SubNav, breadcrumbs, tabs — is out of scope; it lives under the
`Link` `nav`/`breadcrumb` variants.)

- **Entity link** (internal): the resource's own name IS the link text (table cells, inline
  refs). No verb, no icon; the name navigates. The name renders verbatim per §1's
  rendered-string taxonomy.
- **View link** (internal): a standalone "go see more" link. Copy is `View {resource}`
  ("View plan", "View logs"), `View all {resources}` for lists, or `View details` only when no
  better noun exists. Sentence case; no other verbs ("See"/"Open"/"Go to" all become "View").
- **External link**: anything leaving the app (docs, cloud consoles, GitHub). Always `isExternal`.

**Icons:**
- Internal links carry **no link-affordance icon** — a trailing `CaretRightIcon`/`ArrowRightIcon`
  on a link is slop; the copy already says what happens. Leading *content* icons (a
  `GitBranchIcon` before a branch name) stay legal — they describe the resource, not the click.
- The external new-tab icon is **component-owned**: `Link` renders it automatically when
  `isExternal` (and `target` isn't `_self`). Never hand-place `ArrowSquareOutIcon` next to a
  link. `AdminDashboardLink`/`TemporalLink` inherit this.
- **No icon-only link/nav buttons.** `<Button href><Icon .../></Button>` is deprecated — row
  navigation is the entity link. Icon-only buttons are legal only for non-nav chrome
  (modal/panel close, dismiss).

**Size is component-owned.** The default `Link` self-sizes at subtext (`textVariant` to size
explicitly, e.g. `textVariant="body"`); `variant="inline"` inherits the surrounding text — use
it for links inside sentences, table cells, and other sized contexts. Sizing a `Link` with a
text-size class or a `Text` wrapper is slop.

Prefer in-app navigation; drive `isExternal` off the internal href when a link may be either:
```tsx
<Link href={href ?? `https://github.com/${name}`} isExternal={!href}>…</Link>
```

Markdown is the exception: the `Markdown` renderers emit plain styled `<a>` tags
(`markdownAnchorClassName` in `markdown-styles.ts`), never the React `Link` — markdown links
inherit prose sizing natively and get no auto icon. Don't swap React components into markdown
renderers.

### Resizable split panel
`flex` layout, width via a CSS var; draggable `role="separator"` with `tabIndex={0}`,
`aria-orientation`, `aria-label`, and arrow-key nudging. Stack/hide divider on small screens
(`hidden lg:flex`).

---

## 6. Accessibility (baseline, not optional)

- Every interactive element is keyboard operable: `role`, `tabIndex={0}`, `aria-*`
  (`aria-expanded`, `aria-label`, `aria-orientation`), and key handlers (Enter/Space; arrows for
  sliders/separators).
- Visible focus state on all controls (use the system focus ring, don't remove outlines without a
  replacement).
- Respect color-contrast in both themes; never encode meaning in color alone — pair with text/icon.
- Icon-only controls need an `aria-label`.
- Don't trap or steal focus; modals/panels manage focus via the surfaces system.

---

## 7. Container queries — avoid label flicker

Responsive show/hide (e.g. collapsing a button label to an icon) must key off a **stable** parent
width. Putting `@container` on a wrapper whose own width depends on its dynamic content creates a
feedback loop (label toggles → width changes → query flips → label toggles): the symptom is labels
flickering between text and icon-only on click.

Fix: declare `@container` on the outer, content-independent row, and gate child labels with width
breakpoints:
```tsx
<div className="@container flex items-center justify-between">   {/* stable */}
  <Button variant="ghost"><Icon … /><span className="@max-[30rem]:hidden">User</span></Button>
</div>
```

---

## 8. UX principles (general best practice)

Apply widely-accepted interaction-design heuristics (stated generically; do not cite vendors/brands):

- **Consistency & standards.** Same action looks and behaves the same everywhere. Match existing
  patterns over inventing new ones.
- **Visual hierarchy.** Guide the eye with type weight, size, and spacing — not borders/boxes. One
  clear primary action per view.
- **Progressive disclosure.** Show the essential first; tuck advanced/secondary detail behind
  expanders, modals, or panels (e.g. metadata in a modal, "Show more" on detail headers).
- **Recognition over recall.** Surface options and current state; don't make users remember values.
  Labeled fields, sensible defaults, inline helper text.
- **Feedback & system status.** Reflect loading, success, and error states (`Loading`, `Toast`,
  `Banner`, `Status`). Never leave an action without acknowledgement.
- **Error prevention.** Guard destructive actions (typed confirmation), validate inline, prefer safe
  defaults.
- **Forgiveness.** Make actions reversible where possible; confirm only the irreversible.
- **Minimize cognitive load.** Reduce choices per step; group related fields; keep copy terse and
  styled per [COPY_STYLE.md](./COPY_STYLE.md).
- **Aesthetic-functional integrity.** Clean, uniform spacing and tokens read as "trustworthy".
  Inconsistency reads as "broken".
- **Empty, loading, and error states are part of the design** — design all three, don't bolt them on.

---

## 9. Definition of done (self-check before handing off)

- [ ] Copied a page named in [client/components/PATTERNS.md](./client/components/PATTERNS.md), or the closest shipped page when none is listed.
- [ ] Reused existing components/patterns; nothing hand-rolled that the library provides.
- [ ] Every color/space/radius/type value is a Stratus token; no raw hex or off-scale values.
- [ ] Borders are the default 1px token — no custom border colors or widths; no extra bounding boxes.
- [ ] Light **and** dark mode both verified.
- [ ] Spacing rhythm is consistent (padding and gaps agree).
- [ ] Keyboard + focus + `aria-*` covered for every interactive element.
- [ ] Loading / empty / error states handled.
- [ ] All user-facing copy follows [COPY_STYLE.md](./COPY_STYLE.md).
- [ ] Matches the provided Figma/diagram, or the closest existing precedent if none was provided.
- [ ] If a genuinely new pattern was introduced, it was flagged and confirmed with the user.
