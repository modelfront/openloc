import { Archive, ArrowLeftRight, Check, CircleCheck, CirclePause, Code, FlaskConical, FolderKanban, Handshake, KeyRound, Languages, Mail, PackageCheck, PackageOpen, Plug, PowerOff, ShieldCheck, Sparkles, User, UserCog, WandSparkles } from 'lucide-react'
import type { ComponentType, ReactNode } from 'react'

import type { VendorStatusValue } from '@/api/auth'

import { ARCHIVED_COLOR, ARCHIVED_LABEL } from '@/lib/project-status'
import { cn } from '@/lib/utils'
import { McpIcon } from '@/components/ai/McpIcon'
import { Chip, type ChipAnyColor, type ChipProps } from './chip'
import { Tooltip, TooltipContent, TooltipTrigger } from './tooltip'

// Preset chips — named labels, not freeform ones.
//
// A freeform `<Chip color="yellow">` says "tint this text yellow" and the call
// site owns the choice. A preset says "this is the AI step marker", and every
// instance of it is identical: same color, same size, same icon, same tooltip.
// That is the point — a thing the product has a NAME for should not be
// re-decided per call site.
//
// Preset chips are the only chips allowed the reserved hues in chip.tsx's
// preset palette (violet, indigo). The trade is deliberate: you may have a
// sixth or seventh color, but only by naming the thing that wears it. A
// literal `color="violet"` in JSX is an ESLint error (web/eslint.config.js);
// the entries below set the hue as table data and pass it as a variable, so
// they never trip it.
//
// Adding a preset:
//   1. Add an entry to a `*_PRESETS` table below (color, label, icon, title).
//   2. Export a component for it, one line, via `presetChip`.
// The /debug gallery shows the step types as the worked example, not every
// preset — add a row there only for a preset whose shape they don't cover.
// A preset on a reserved hue needs its icon and title: hue must never be the
// only signal. One on the neutral grey with self-describing text does not —
// see OverflowChip.
// Do NOT reach for a preset when the label is genuinely per-call-site text —
// a count, a language code, a user-typed name. Those stay freeform Chips.

interface ChipPreset {
  /** Visible text. Omitted when the preset renders icon-only. */
  label: string
  color: ChipAnyColor
  Icon?: ComponentType<{ className?: string }>
  /** Tooltip. Carries the meaning the short label cannot. */
  title: string
  /** Chip size, when the preset is not the default one. */
  size?: ChipProps['size']
}

/** Props a preset call site may still vary — never the color or the label. */
export type PresetChipProps = Pick<ChipProps, 'className'> & {
  /** Drop the text and render the icon alone, for tight rows. */
  iconOnly?: boolean
  'data-testid'?: string
}

/**
 * Build a component from a preset entry. Shared so every preset renders
 * through one code path and cannot drift in weight, icon sizing or tooltip
 * handling.
 */
function presetChip(preset: ChipPreset, defaultTestId: string) {
  return function PresetChip({ className, iconOnly, ...props }: PresetChipProps) {
    const { Icon } = preset
    return (
      <Chip
        color={preset.color}
        size={preset.size}
        icon={Icon ? <Icon /> : undefined}
        tooltip={preset.title}
        // font-normal because a preset is a marker beside content, not a
        // heading; Chip's base is font-medium.
        className={`font-normal${className ? ` ${className}` : ''}`}
        data-testid={props['data-testid'] ?? defaultTestId}
      >
        {!iconOnly && preset.label}
      </Chip>
    )
  }
}

// --- Workflow step types ------------------------------------------------
//
// Color answers "who has to act": a human step is ordinary work, a hybrid
// step has AI output waiting on a person, an AI step runs and completes
// itself. Hybrid and AI carry the reserved hues because they are the pair a
// PM scans for when deciding where their attention is needed — and the icons
// keep them apart for anyone who cannot rely on hue. Pre-translation is the
// built-in step of the Pre-translation workflow: machine translation
// fills the file in and the step completes itself.

export const STEP_TYPE_PRESETS = {
  human: {
    label: 'Human',
    color: 'grey',
    Icon: User,
    title: 'A linguist works this step',
  },
  hybrid: {
    label: 'Hybrid',
    color: 'violet',
    Icon: UserCog,
    title: 'AI runs when the step starts; a human reviews and completes it',
  },
  ai: {
    label: 'AI',
    color: 'indigo',
    Icon: Sparkles,
    title: 'AI runs when the step starts and the step completes itself',
  },
  pretranslate: {
    label: 'Pre-translation',
    color: 'blue',
    Icon: Languages,
    title: 'Machine translation fills in the file when the step starts, and the step completes itself',
  },
} as const satisfies Record<string, ChipPreset>

export type StepTypePresetKey = keyof typeof STEP_TYPE_PRESETS

export const HumanStepChip = presetChip(STEP_TYPE_PRESETS.human, 'step-type-human')
export const HybridStepChip = presetChip(STEP_TYPE_PRESETS.hybrid, 'step-type-hybrid')
export const AIStepChip = presetChip(STEP_TYPE_PRESETS.ai, 'step-type-ai')
export const PretranslateStepChip = presetChip(STEP_TYPE_PRESETS.pretranslate, 'step-type-pretranslate')

// --- Portal setup kinds -------------------------------------------------
//
// Who works on a portal setup's requests: AI when a step runs on its own, Human
// when a person works on a step, so it takes longer. A setup with both kinds of
// step wears both chips. Same hue and icon as the AI and Human step types, so
// the two read as one system.

export const PORTAL_KIND_PRESETS = {
  ai: {
    label: 'AI',
    color: 'indigo',
    Icon: Sparkles,
    title: 'A step runs on its own, with AI or machine translation.',
  },
  human: {
    label: 'Human',
    color: 'grey',
    Icon: User,
    title: 'A person works on a step, so it takes longer.',
  },
} as const satisfies Record<string, ChipPreset>

export const PortalAIChip = presetChip(PORTAL_KIND_PRESETS.ai, 'portal-kind-ai')
export const PortalHumanChip = presetChip(PORTAL_KIND_PRESETS.human, 'portal-kind-human')

/**
 * Who works on a portal setup: the AI chip when a step runs on its own, the
 * Human chip when a person works a step, both when it has both. `ai` takes
 * the AI chip's place when given, such as the logos of the setup's engines.
 */
export function PortalKindChips({ kind, automated, ai, 'data-testid': testId }: {
  kind: 'ai' | 'human'
  /** A step runs on its own; an AI setup always has one. */
  automated?: boolean
  ai?: ReactNode
  'data-testid'?: string
}) {
  return (
    <span className="inline-flex items-center gap-1" data-testid={testId}>
      {(kind === 'ai' || automated) && (ai ?? <PortalAIChip />)}
      {kind === 'human' && <PortalHumanChip />}
    </span>
  )
}

// --- Project platform ---------------------------------------------------
//
// Where a project was made. Neutral grey: it says where the project came
// from and asks nothing of anyone; the icon tells the places apart. The
// project list's Platform filter shows the same label and icon per option.

export const PLATFORM_PRESETS = {
  app: { label: 'Projects', color: 'grey', Icon: FolderKanban, title: 'Made on the Projects page' },
  integration: { label: 'Integration', color: 'grey', Icon: Plug, title: 'Made by a content integration' },
  mcp: { label: 'MCP', color: 'grey', Icon: McpIcon, title: 'Made by an AI assistant through the MCP server' },
  api: { label: 'API', color: 'grey', Icon: Code, title: 'Made through the API' },
  portal: { label: 'Portal', color: 'grey', Icon: Languages, title: 'Requested on the translation portal' },
} as const satisfies Record<string, ChipPreset>

const PLATFORM_CHIPS = Object.fromEntries(
  Object.entries(PLATFORM_PRESETS).map(([key, preset]) => [key, presetChip(preset, `project-platform-${key}`)]),
) as Record<keyof typeof PLATFORM_PRESETS, ReturnType<typeof presetChip>>

/** Where a project was made, as a chip. */
export function PlatformChip({ platform, ...props }: PresetChipProps & { platform: keyof typeof PLATFORM_PRESETS }) {
  const PresetChip = PLATFORM_CHIPS[platform]
  return <PresetChip {...props} />
}

// --- Engine usability ---------------------------------
//
// An engine that cannot translate, wherever it appears: its own list, and every
// router that routes to it. Two causes, deliberately DIFFERENT colours —
// switched off is a choice somebody made and is undone by a switch, while a
// deleted key is breakage that needs the engine repointed. Telling a user
// "warning" without saying which of those it is leaves them nowhere to go.

export const ENGINE_UNUSABLE_PRESETS = {
  disabled: {
    label: 'Off',
    color: 'yellow',
    Icon: PowerOff,
    title: 'Switched off — it will not translate until you turn it back on',
  },
  no_key: {
    label: 'No key',
    color: 'red',
    Icon: KeyRound,
    title: 'The API key this engine used was deleted — choose another key for it',
  },
} as const satisfies Record<string, ChipPreset>

export const EngineDisabledChip = presetChip(ENGINE_UNUSABLE_PRESETS.disabled, 'engine-unusable-disabled')
export const EngineNoKeyChip = presetChip(ENGINE_UNUSABLE_PRESETS.no_key, 'engine-unusable-no_key')

// A vendor organization: its own org, working for one client org. Neutral
// grey with self-describing text, so the hue carries no meaning of its own.
export const ORG_KIND_PRESETS = {
  vendor: {
    label: 'Vendor',
    color: 'grey',
    Icon: Handshake,
    title: 'A vendor organization: it works for one client organization',
  },
} as const satisfies Record<string, ChipPreset>

export const VendorOrgChip = presetChip(ORG_KIND_PRESETS.vendor, 'org-kind-vendor')

// A member whose vendor org disabled their access, after months without use or
// by hand. Yellow like an engine switched off: an admin undoes it with Enable.
export const MEMBER_STATE_PRESETS = {
  disabled: {
    label: 'Disabled',
    color: 'yellow',
    Icon: PowerOff,
    title: 'Disabled after 90 days without use — an admin can enable it again',
    // A note beside a name or a role chip, never the row's main label.
    size: 'small',
  },
  offboarded: {
    label: 'Disabled',
    color: 'yellow',
    Icon: PowerOff,
    title: 'Access turned off by hand',
    size: 'small',
  },
  emailChanged: {
    label: 'Disabled',
    color: 'yellow',
    Icon: PowerOff,
    title: 'Disabled after they changed their sign-in email',
    size: 'small',
  },
} as const satisfies Record<string, ChipPreset>

export const MemberDisabledChip = presetChip(MEMBER_STATE_PRESETS.disabled, 'member-disabled')
export const MemberOffboardedChip = presetChip(MEMBER_STATE_PRESETS.offboarded, 'member-offboarded')
export const MemberEmailChangedChip = presetChip(MEMBER_STATE_PRESETS.emailChanged, 'member-email-changed')

/** The chip for a disabled membership, by why it is disabled. */
export function MemberStateChip({ reason }: { reason: string | null | undefined }) {
  if (reason === 'archived') return <VendorStatusChip status="archived" />
  if (reason === 'offboarded') return <MemberOffboardedChip />
  if (reason === 'email_changed') return <MemberEmailChangedChip />
  return <MemberDisabledChip />
}

// A vendor's status: a vendor org as its client sets it, or a vendor org's
// member as the vendor's admins set it. Testing and Active take new work; On
// hold keeps access and takes none; Disabled (yellow and PowerOff, like a
// disabled member) and Archived end access. Invited is a pending invite.
export const VENDOR_STATUS_PRESETS = {
  invited: {
    label: 'Invited',
    color: 'grey',
    Icon: Mail,
    title: 'The invitation is sent and not accepted yet',
    size: 'small',
  },
  testing: {
    label: 'Testing',
    color: 'blue',
    Icon: FlaskConical,
    title: 'Being qualified: takes tasks like an active vendor',
    size: 'small',
  },
  active: {
    label: 'Active',
    color: 'green',
    Icon: CircleCheck,
    title: 'Qualified and available for tasks',
    size: 'small',
  },
  on_hold: {
    label: 'On hold',
    color: 'yellow',
    Icon: CirclePause,
    title: 'Keeps access but gets no new tasks',
    size: 'small',
  },
  disabled: {
    label: 'Disabled',
    color: 'yellow',
    Icon: PowerOff,
    title: 'Access turned off: nothing of yours can be opened until the status changes',
    size: 'small',
  },
  archived: {
    label: 'Archived',
    color: 'grey',
    Icon: Archive,
    title: 'The relationship ended: access is off and history is kept',
    size: 'small',
  },
} as const satisfies Record<VendorStatusValue | 'invited', ChipPreset>

const VENDOR_STATUS_CHIPS = Object.fromEntries(
  Object.entries(VENDOR_STATUS_PRESETS).map(([k, p]) => [k, presetChip(p, `vendor-status-${k}`)]),
) as Record<keyof typeof VENDOR_STATUS_PRESETS, ReturnType<typeof presetChip>>

/** The chip for a vendor's status, or for a pending invite (`invited`). */
export function VendorStatusChip({ status, ...props }: { status: VendorStatusValue | 'invited' } & PresetChipProps) {
  const C = VENDOR_STATUS_CHIPS[status]
  return <C {...props} />
}

// A project someone archived: read-only and out of the project and task lists
// until it is unarchived. Grey with Archive, like an archived vendor.
export const ProjectArchivedChip = presetChip({
  label: ARCHIVED_LABEL,
  color: ARCHIVED_COLOR,
  Icon: Archive,
  title: 'Read-only and out of the project and task lists until someone unarchives it',
}, 'project-archived')

// The same two states seen from a ROUTER, which needs its own wording: "No key"
// on a router row reads as the router lacking one, when the problem is an engine
// it routes to. Same hues, so the two lists still read as one system.
export const ROUTER_ENGINE_PRESETS = {
  disabled: {
    label: 'Engine off',
    color: 'yellow',
    Icon: PowerOff,
    title: 'This router sends a language to an engine that is switched off',
  },
  no_key: {
    label: 'Engine has no key',
    color: 'red',
    Icon: KeyRound,
    title: 'This router sends a language to an engine whose API key was deleted',
  },
} as const satisfies Record<string, ChipPreset>

export const RouterEngineOffChip = presetChip(ROUTER_ENGINE_PRESETS.disabled, 'router-engine-disabled')
export const RouterEngineNoKeyChip = presetChip(ROUTER_ENGINE_PRESETS.no_key, 'router-engine-no_key')

// --- Extension trust levels ---------------------------------------------
//
// Who vouches for an integration, with the labels and colours of the Store's
// own catalogue. Green is a review by us: a check for the package, the shield
// for the Store's second level, its source code read too. Sideloaded is a
// custom integration, a zip someone uploaded by hand, neutral because nothing
// is known either way.
export const EXTENSION_TIER_PRESETS = {
  verified: {
    label: 'Verified',
    color: 'green',
    Icon: Check,
    title: 'From the Store, reviewed by OpenLoc',
  },
  sideloaded: {
    label: 'Custom',
    color: 'grey',
    Icon: PackageOpen,
    title: 'Uploaded as a zip file, not from the Store',
  },
} as const satisfies Record<string, ChipPreset>

export type ExtensionTierKey = keyof typeof EXTENSION_TIER_PRESETS

export const EXTENSION_TIER_CHIPS: Record<ExtensionTierKey, ReturnType<typeof presetChip>> = {
  verified: presetChip(EXTENSION_TIER_PRESETS.verified, 'extension-tier-verified'),
  sideloaded: presetChip(EXTENSION_TIER_PRESETS.sideloaded, 'extension-tier-sideloaded'),
}

// The Store's second review level, of the version the Store lists. It stands
// beside Verified, and on an added integration only while its installed
// version is that one.
export const SourceReviewedChip = presetChip({
  label: 'Source reviewed',
  color: 'green',
  Icon: ShieldCheck,
  title: "The Store's team also read this version's source code and checked that the package is built from it.",
}, 'integration-source-reviewed')

export const PreinstalledChip = presetChip({
  label: 'Pre-installed',
  color: 'blue',
  Icon: PackageCheck,
  title: 'Comes with this server, for every organization. It keeps working when the Store access stops.',
}, 'integration-preinstalled')

export const IntegrationBuiltInChip = presetChip({
  label: 'Built in',
  color: 'grey',
  title: 'Part of OpenLoc: there is nothing to add or update.',
}, 'integration-built-in')

export function ExtensionTierChip({ tier, ...props }: PresetChipProps & { tier: ExtensionTierKey }) {
  const C = EXTENSION_TIER_CHIPS[tier] ?? EXTENSION_TIER_CHIPS.sideloaded
  return <C {...props} />
}

// --- Pending TM entry ---------------------------------------------------
//
// A TM entry a person confirmed in a project that is not finished. Only that
// project is offered it, until its job completes and the entry is confirmed
// for everyone. Grey: it says where the text comes from, not that anyone
// has to act.
//
// A TM entry read the other way round: its TM is in the reverse language
// pair (an English→Italian TM on an Italian→English project). Grey for the
// same reason; the icon tells it from Pending.
//
// A TM match whose source differs from the segment's only in placeables
// (numbers, codes, addresses, variables) comes with the segment's placeables
// already in its target. Grey: the match is still a fuzzy one to review.

export const TM_ENTRY_PRESETS = {
  pending: {
    label: 'Pending',
    color: 'grey',
    size: 'small',
    title: 'Confirmed in this project but not final yet. Other projects get it once its job is completed.',
  },
  reversed: {
    label: 'Reversed',
    color: 'grey',
    size: 'small',
    Icon: ArrowLeftRight,
    title: 'From a translation memory in the reverse language pair, read the other way round. Never confirmed automatically.',
  },
  placeables: {
    label: 'Placeables updated',
    color: 'grey',
    size: 'small',
    Icon: WandSparkles,
    title: 'Numbers, codes, addresses, variables or terms taken from this segment.',
  },
} as const satisfies Record<string, ChipPreset>

export const TMPendingChip = presetChip(TM_ENTRY_PRESETS.pending, 'tm-entry-pending')
export const TMReversedChip = presetChip(TM_ENTRY_PRESETS.reversed, 'tm-entry-reversed')
export const TMPlaceablesChip = presetChip(TM_ENTRY_PRESETS.placeables, 'tm-match-placeables')

// --- Term domain ----------------------------------------------------------
//
// With the QA profile's "Match term domain" on, a source term with concepts in
// several domains keeps only the one in the project's domain. Preferred is
// green: it is the translation to use. Other domain is grey: listed for
// reference, not checked.

export const TERM_DOMAIN_PRESETS = {
  preferred: {
    label: 'Preferred',
    color: 'green',
    size: 'small',
    title: "Matches the project's domain. QA checks this translation.",
  },
  other: {
    label: 'Other domain',
    color: 'grey',
    size: 'small',
    title: "Another domain than the project's. QA does not check it here.",
  },
} as const satisfies Record<string, ChipPreset>

export const TermPreferredChip = presetChip(TERM_DOMAIN_PRESETS.preferred, 'term-domain-preferred')
export const TermOtherDomainChip = presetChip(TERM_DOMAIN_PRESETS.other, 'term-domain-other')

export const STEP_TYPE_CHIPS: Record<StepTypePresetKey, ReturnType<typeof presetChip>> = {
  human: HumanStepChip,
  hybrid: HybridStepChip,
  ai: AIStepChip,
  pretranslate: PretranslateStepChip,
}

// --- Overflow marker -------------------------------------------------------

/**
 * The "+N more" marker closing a truncated list. Borderless and tight so it
 * reads as a summary rather than another code.
 *
 * Not built through `presetChip` because its label is a count; everything
 * about how it looks still is.
 */
export function OverflowChip({
  count,
  tooltip,
  size,
  className,
}: {
  count: number
  /** Shown on hover and keyboard focus, when the caller has it: what is
   *  hidden, or the whole list in its own styling. */
  tooltip?: ReactNode
  /** Match the chips around it; a dense cell uses `small`. */
  size?: ChipProps['size']
  className?: string
}) {
  const chip = (
    <Chip size={size} className={cn('px-1.5 ring-0', tooltip != null && 'cursor-help', className)} tabIndex={tooltip != null ? 0 : undefined}>
      +{count}
    </Chip>
  )
  if (tooltip == null) return chip
  return (
    <Tooltip>
      <TooltipTrigger render={chip} />
      <TooltipContent>{tooltip}</TooltipContent>
    </Tooltip>
  )
}
