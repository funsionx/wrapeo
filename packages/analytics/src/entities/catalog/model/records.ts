import type { RunStatus } from './search'

export type Procedure = {
  id: string
  slug: string
  active_version_id: string | null
  protected: boolean
}
export type ProcedureCard = Procedure & { description: string | null }
export type VersionSummary = {
  id: string
  procedure_id: string
  slug: string
  parent_version_id: string | null
  content_digest: string
  created_at: Date
  is_active: boolean
}
export type Version = VersionSummary & { manifest: string; source: string }

export type RunSummary = {
  id: string
  version_id: string
  procedure_id: string
  slug: string
  executor_kind: string
  status: RunStatus
  started_at: Date
  deadline_at: Date
  finished_at: Date | null
}
export type Run = RunSummary & {
  input: string
  output: string | null
  error: string | null
}

export type CatalogCounts = {
  procedures: string
  versions: string
  running: string
  runs_24h: string
  attention_24h: string
}

export type VersionInspection = {
  version: Version
  recentRuns: RunSummary[]
  example: Pick<Run, 'id' | 'input' | 'output'> | null
}
