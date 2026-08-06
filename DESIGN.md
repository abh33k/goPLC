---
name: goPLC-HMI-design
version: alpha
description: |
  Design system for the goPLC HMI web frontend. A terminal-native console
  rendered entirely in monospace — every label, value, heading and button is
  monospaced. The interface reads like a system manpage: warm cream canvas
  (`#fdfcfc`), nearly-black ink (`#201d1d`), 4px-radius rectangles for the few
  interactive elements, and bracketed `[M1]`/`[M2]`/`[+]` ASCII markers as
  section glyphs. Each panel is a hairline-bordered block on the cream canvas
  with no shadows, no gradients, and no decorative imagery. Semantic color is
  reserved for in-product status (state bars, message feedback, variable values).
---

## Principles

1. **Monospace everywhere** — no sans-serif characters anywhere in the UI.
2. **Flat on cream** — no shadows, no gradients. Containers are `0px` radius;
   interactive elements (buttons, inputs) are `4px`.
3. **Hairline structure** — 1px borders (`rgba(15,0,0,0.12)`) separate every zone.
4. **ASCII markers** — `[+]` success, `[M1]`/`[M2]` machine prefixes, `[PLC]` app.
5. **Semantic color = machine state** — accent for workflow-in-progress,
   success for completed steps, danger for errors.

## Colors

### Core

| Token              | Value             | Usage                        |
|--------------------|-------------------|------------------------------|
| `--ink`            | `#201d1d`         | Primary text, button fill    |
| `--ink-deep`       | `#0f0000`         | Primary button hover         |
| `--body`           | `#424245`         | Body copy                    |
| `--mute`           | `#646262`         | Labels, secondary text       |
| `--stone`          | `#6e6e73`         | Reserved                    |
| `--ash`            | `#9a9898`         | Disabled text, `[TBC]`       |
| `--canvas`         | `#fdfcfc`         | Page + zone background       |
| `--surface-soft`   | `#f8f7f7`         | Panel background, inputs     |
| `--surface-card`   | `#f1eeee`         | Disabled button, progress bg |
| `--surface-dark`   | `#201d1d`         | State bar background         |
| `--hairline`       | `rgba(15,0,0,0.12)` | Zone borders              |
| `--hairline-strong`| `#646262`         | Secondary button border      |
| `--on-dark`        | `#fdfcfc`         | Text on dark fills           |
| `--on-dark-mute`   | `#9a9898`         | Muted text on dark fills     |

### Semantic

| Token            | Value     | Usage                                    |
|------------------|-----------|------------------------------------------|
| `--accent`       | `#007aff` | Workflow-in-progress states, progress    |
| `--warning`      | `#ff9f0a` | Pending / awaiting feedback              |
| `--danger`       | `#ff3b30` | Errors, logout action                    |
| `--success`      | `#30d158` | Completed states, known variable values  |

## Typography

| Role             | Size | Weight | Line-Height | Color         |
|------------------|------|--------|-------------|---------------|
| Header title     | 16px | 700    | 1.5         | accent        |
| Panel heading h2 | 16px | 700    | 1.5         | ink           |
| Screen h3        | 16px | 700    | 1.5         | state color   |
| Body / button    | 16px | 500    | 2 (button)  | ink/on-dark   |
| Caption / label  | 14px | 400    | 2           | mute          |
| State bar        | 14px | 500    | 2, letter-spacing 2px | state color |

Font stack:

```
'Berkeley Mono', 'IBM Plex Mono', ui-monospace, SFMono-Regular,
Menlo, Monaco, Consolas, 'Liberation Mono', 'Courier New', monospace
```

## Spacing

`xs=4`, `sm=8`, `md=12`, `lg=16`, `xl=24`, `xxl=32`

Zone gap within a panel: `8px`. Panel gap on the grid: `16px`. Panel padding:
`16px`. Main-zone padding: `12px`.

## Layout — 5-Zone Panel

Each machine (M1 Print & Apply, M2 Verification) renders as one panel with five
stacked zones, all `0px` radius, separated by hairlines:

```
┌─ plc-panel ─────────────────────────────┐
│  h2  [M1] Print & Apply                 │
│                                          │
│  ┌─ panel-user ───────────────────────┐  │  Operator name (left) + Logout (right).
│  │  Operator: op1          [Logout]   │  │  Hidden at IDLE. Logout disabled
│  └─────────────────────────────────────┘  │  during RUNNING / CYCLE_COMPLETED.
│                                          │
│  ┌─ panel-main ───────────────────────┐  │  Forms, buttons, progress — the
│  │  h3 + inputs + buttons             │  │  interaction area.
│  └─────────────────────────────────────┘  │
│                                          │
│  ┌─ panel-message ────────────────────┐  │  Feedback / errors / waiting text.
│  │  [+] Print Successful              │  │  Hidden when empty.
│  └─────────────────────────────────────┘  │
│                                          │
│  ┌─ panel-vars ───────────────────────┐  │  Key variables: OBD, Workstation,
│  │  OBD        BATCH-001              │  │  MAT, LOT, QTY, BatchCard, ClearID.
│  └─────────────────────────────────────┘  │  Unknown values show [TBC] (ash).
│                                          │
│  ┌─ panel-state ──────────────────────┐  │  Dark bar, [M1] STATE in state color.
│  │      [M1] RUNNING                  │  │
│  └─────────────────────────────────────┘  │
└───────────────────────────────────────────┘
```

## Components

### Buttons

All `.btn` are full-width (`display:block; width:100%`) and stack vertically,
capturing the remaining panel width. Groups placed side by side use `.btn-row`
(flex, `8px` gap, equal width).

| Variant       | Background | Text      | Border  | Radius |
|---------------|-----------|-----------|---------|--------|
| primary       | ink       | on-dark   | none    | 4px    |
| success       | success   | on-dark   | none    | 4px    |
| warning       | warning   | ink       | none    | 4px    |
| danger        | danger    | on-dark   | none    | 4px    |
| secondary     | canvas    | ink       | hairline-strong | 4px |
| logout        | canvas    | danger    | danger  | 4px    |
| disabled      | surface-card | ash   | hairline | 4px  |

Buttons never clip text: `white-space: nowrap`, `min-height` instead of fixed
height so overflow expands the button.

### Inputs

Label and input are side by side — label `30%`, input `70%` (`.form-group` flex
row, `12px` gap). Inputs are `40px` tall, `4px` radius, `surface-soft`
background, hairline border; on focus they flip to canvas background with an
ink border.

### Station selector

Two buttons (`51 Big Label`, `52 Small Label`) side by side in the 70% slot.
Each button shows the number on its own line (20px bold) above the label
(12px mute). Active: ink fill, on-dark number.

### Progress

Bar `surface-card`, `4px` radius. Fill accent `#007aff` with percentage text in
on-dark.

## Status / Message Semantics

| Message type | Border & text color |
|--------------|---------------------|
| info         | accent              |
| success      | success             |
| error        | danger              |
| waiting      | warning             |

## Key Variables

Fixed set of seven rows in both M1 and M2: `OBD`, `Workstation`, `MAT`, `LOT`,
`QTY`, `BatchCard`, `ClearID`. Known values render in success green; unknown or
not-yet-IPC values render `[TBC]` in ash. `BatchCard` and `ClearID` are provided
by the real IPC layer and are stored in the shared batch state.
