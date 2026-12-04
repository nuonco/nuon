---
name: tour-builder
description: |
  Use when creating, editing, retiring, or re-showing a guided product tour in the Nuon
  dashboard-ui (the dimmed overlay that highlights elements step by step), or when adding
  a new tour anchor (`data-tour`) to a page.

  <example>
  user: "Add a tour for the new runbooks page"
  </example>

  <example>
  user: "Make a feature tour so existing users see the new approve-all button"
  </example>

  <example>
  user: "Reword step 3 of the dashboard intro"
  </example>

  <example>
  user: "The branch tour can't find its target anymore"
  </example>
---

Product tours are JSON files that marketing, design, and engineers edit. Code handles
validation, targeting, and eligibility. When you author a tour, you change the JSON, and you
change anchors only when a step needs a new target. Do not change the player, the schema, or the
eligibility rules as part of authoring a tour. If a tour seems to need a new field, stop and ask.

Read `services/dashboard-ui/COPY_STYLE.md` before writing any step copy.

## Where things live

All paths are relative to `services/dashboard-ui/client/`.

| Path | What it is |
| --- | --- |
| `content/tours/<id>.json` | One file per tour. This is the only place tour copy lives. |
| `content/tours/index.ts` | `TOURS` registry. Every JSON file must be imported and listed here. |
| `content/tours/tours.test.ts` | Guardrail: every file is valid, registered, named `<id>.json`, and unique. |
| `lib/tours/tour-schema.ts` | Zod schema. The source of truth for allowed fields. |
| `lib/tours/tour-anchors.ts` | `TOUR_ANCHORS`: every name a step may target. |
| `lib/tours/tour-eligibility.ts` | Who sees which tour automatically, and why. |
| `components/tours/` | `TourPlayer` and `ToursPanel`. |
| `providers/tour-provider.tsx` | Runs tours in the app behind the `product-tours` org flag. Saves progress to the `product_tours` user journey. |
| `components/playground/tour/` | Ladle harness for previewing. Not production. |

## Tour file

```json
{
  "id": "runbooks-intro",
  "version": 1,
  "kind": "intro",
  "name": "Runbooks",
  "description": "Write a runbook once and run it against any install.",
  "publishedAt": "2027-01-15",
  "audience": { "newAccountsOnly": true },
  "trigger": { "route": "/:orgId/runbooks" },
  "steps": [
    {
      "target": "runbooks.create",
      "title": "Create a runbook",
      "body": "Runbooks are ordered steps you can rerun on any install.",
      "placement": "bottom"
    }
  ]
}
```

| Field | Rule |
| --- | --- |
| `id` | Lowercase, numbers, dashes. Must match the file name. **Never change it after it ships.** Progress is keyed on it. |
| `version` | Start at 1. Raising it shows the tour again to everyone who already saw it. See "Editing a shipped tour". |
| `kind` | `intro` explains a page to someone new. `feature` announces something new to existing users. |
| `name` | Sentence case. Feature tours start with `New: `. Shown in the tours panel and search. |
| `description` | One sentence for the tours panel. |
| `publishedAt` | `YYYY-MM-DD`, the day it ships. Before this date it never auto-starts. |
| `expiresAt` | Optional, after `publishedAt`. After this date it stops auto-starting but stays in the tours list. |
| `audience.roles` | Limits the whole tour to these org roles: `org_admin`, `org_builder`, `org_support`, `org_read_only`. |
| `audience.flags` | Org feature flags that must all be on. Use the exact flag key from `services/ctl-api/internal/app/org.go`. |
| `audience.newAccountsOnly` | Only auto-start for accounts created on or after `publishedAt`. |
| `trigger.route` | The React Router path pattern the tour belongs to, such as `/:orgId/apps/:appId`. Copy it from the route definition, not a URL. |
| `trigger.after` | Optional. `journey:<name>:complete`. Holds the tour while the user has that journey and hasn't finished it. Users without the journey, such as invited teammates, aren't held. The dashboard intro uses `journey:first_run:complete`. |
| `steps[].target` | An anchor name from `TOUR_ANCHORS`. Omit it for a centered step with no highlight. |
| `steps[].placement` | `top`, `bottom`, `left`, or `right`. The player flips it if it doesn't fit. |
| `steps[].shortcut` | Optional keyboard hint, such as `mod+k` or `g a`. `mod` renders as ⌘ or Ctrl. |
| `steps[].roles` | Show this step only to these roles. Use it for steps about actions other roles can't take. |

## Choosing intro or feature

- **Intro tour:** `kind: "intro"`, `audience.newAccountsOnly: true`, no `expiresAt`. Long-time users
  must not get an intro tour for a page they already know.
- **Feature tour:** `kind: "feature"`, `newAccountsOnly` false or omitted, `expiresAt` about 90 days
  after `publishedAt`, and `audience.flags` if the feature is behind a flag. Keep it to 1–3 steps
  about the new thing only.

At most one tour auto-starts per session, and intro tours win over feature tours. Don't try to
chain tours or force one to start.

## Writing steps

- 2–7 steps. Every step must teach something the user can't see by looking.
- `title`: 2–5 words, sentence case, no trailing period. Name the thing, such as "Recent updates".
- `body`: one or two short sentences. Say what it is or what it's for. No "Click here", no
  exclamation marks, no "we're excited".
- Use the product's terms (install, app branch, deployment group) exactly as the UI shows them.
- A tour may start with one centered step (no `target`) as a welcome. Don't end on one.
- Never mention a button the user's role can't use. Gate that step with `steps[].roles`.

## Anchors

A step's `target` must be a key in `TOUR_ANCHORS`. The validator rejects anything else.

To point at something new:

1. Add `data-tour="<area>.<element>"` to the element in the production component, such as
   `data-tour="runbooks.create"`. Names are lowercase with dashes, namespaced by page or area:
   `main-nav.*`, `topbar.*`, `dashboard.*`, `branch.*`.
2. Add the same key to `TOUR_ANCHORS` with a one-line `description`. `resolve` can return
   `null`, because the player checks `[data-tour="…"]` first.
3. Put the attribute on a stable element that is visible when the page loads. Don't put it on a
   row that only exists for some data, a menu item inside a closed dropdown, or a wrapper that
   changes size with the content.

Never target with CSS classes, text, or DOM position in new anchors. Those resolvers in
`TOUR_ANCHORS` are legacy fallbacks, to be replaced with `data-tour` attributes.

Never rename or remove an anchor or a `data-tour` attribute without searching
`content/tours/` for it and updating every tour that uses it. If a target is missing, the player
skips that step silently, so a broken anchor won't throw. It just quietly shortens the tour.

## Editing a shipped tour

- **Typo or wording fix:** edit the copy and leave `version` alone. Nobody needs to see it again.
- **Meaningful change** (new steps, a page redesign): raise `version` by 1. Everyone who finished
  or exited it sees it again on next eligibility, so only do this when it's worth interrupting
  them.
- **Retire a tour:** set `expiresAt` to stop auto-starting and keep it in the tours list. To remove
  it entirely, delete the JSON file and its entry in `content/tours/index.ts`.
- Don't change `id`, `kind`, or `newAccountsOnly` on a shipped tour. Write a new tour instead.

## Steps

1. Find the route pattern in `client/views/**/routes.tsx` for `trigger.route`.
2. List the targets you need. Reuse keys from `TOUR_ANCHORS` first. Add `data-tour` attributes and
   anchor entries for the rest.
3. Write `content/tours/<id>.json`.
4. Import it and add it to `TOURS` in `content/tours/index.ts`.
5. Run the checks from `services/dashboard-ui`:

   ```bash
   bun test client/content/tours client/lib/tours
   bunx tsc --noEmit --project client/tsconfig.json
   ```

6. Preview in Ladle. In **Playground / Tours / JSON editor**, paste the JSON to see validation
   errors and play it. That story renders the mock dashboard, so steps that target other pages
   are skipped there. For tours on the dashboard or app branch mock pages, use
   **Playground / Tours / Tour launcher** and the controls to check auto-start for new and
   long-time accounts. The launcher only knows the routes in
   `components/playground/tour/tour-pages.ts`.
7. Report the tour id, its kind and audience, each anchor you added, and the Ladle story you
   checked.

## Do not

- Put tour copy anywhere except `content/tours/*.json`.
- Add fields the schema doesn't define, or edit `lib/tours/` to make a tour pass.
- Import from `components/playground/` in production code.
- Use real customer, org, app, or install names in tour copy. Use generic terms.
- Add tours that auto-start on every visit, or work around the one-per-session limit.
