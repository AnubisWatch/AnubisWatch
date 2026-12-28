import type { AlertRule } from '../api/client'

type Scope = NonNullable<AlertRule['scope']>
export type RuleScopeType = 'all' | 'specific' | 'tag' | 'type'

/** What the rule form holds; tags as typed, separated by commas. */
export interface RuleScopeForm {
  type: RuleScopeType
  soulIds: string[]
  tags: string
  soulTypes: string[]
}

export const everyMonitor: RuleScopeForm = { type: 'all', soulIds: [], tags: '', soulTypes: [] }

export const splitList = (text: string) => [...new Set(text.split(',').map((part) => part.trim()).filter(Boolean))]

/** A scope without a type is read as the server reads it. */
export function ruleScopeForm(scope: Partial<Scope> | null | undefined): RuleScopeForm {
  const soulIds = scope?.soul_ids ?? []
  const tags = scope?.tags ?? []
  const soulTypes = scope?.soul_types ?? []
  const inferred = soulIds.length ? 'specific' : tags.length ? 'tag' : soulTypes.length ? 'type' : 'all'
  return { type: (scope?.type || inferred) as RuleScopeType, soulIds, tags: tags.join(', '), soulTypes }
}

/** Why the scope would cover nothing, or ''. */
export function ruleScopeProblem(form: RuleScopeForm): string {
  if (form.type === 'specific' && form.soulIds.length === 0) return 'Select at least one monitor.'
  if (form.type === 'tag' && splitList(form.tags).length === 0) return 'Enter at least one tag.'
  if (form.type === 'type' && form.soulTypes.length === 0) return 'Select at least one monitor type.'
  return ''
}

/** The scope to save; what the form does not show is kept. */
export function buildRuleScope(form: RuleScopeForm, stored: Scope | null | undefined): Scope {
  return {
    ...(stored ?? {}),
    type: form.type,
    soul_ids: form.type === 'specific' ? form.soulIds : [],
    tags: form.type === 'tag' ? splitList(form.tags) : [],
    soul_types: form.type === 'type' ? form.soulTypes : [],
  } as Scope
}
