import { useState } from 'react'
import type { FeatureFlag } from '../../lib/api'
import { C } from './shared'
import { FlagFormModal } from './FlagFormModal'
import { FlagPlayground, TargetingRulesDisplay } from './FlagPlayground'
import { FlagEnvironments } from './FlagEnvironments'
import { ConfigCurrentValue } from './ConfigCurrentValue'
import { useFlagAnalysis } from './useFlagAnalysis'
import { AnalyticsPanel, FlagHeader, FlagMeta, SplitTiles, useFlagActions } from './FlagDetailParts'
import { safeParse } from './shape'

function TabButton({ active, onClick, children }: { active: boolean; onClick: () => void; children: React.ReactNode }) {
  return (
    <button
      onClick={onClick}
      style={{
        background: 'transparent',
        border: 'none',
        borderBottom: `2px solid ${active ? C.amber : 'transparent'}`,
        color: active ? C.text : C.muted,
        fontWeight: active ? 600 : 500,
        cursor: 'pointer',
        padding: '8px 16px',
        fontSize: 14,
        marginBottom: -1,
      }}
    >
      {children}
    </button>
  )
}

export function FlagDetail({ flag, projectId, onUpdated, onDeleted }: {
  flag: FeatureFlag; projectId: string
  onUpdated: (f: FeatureFlag) => void
  onDeleted: () => void
}) {
  const { analysis, loading } = useFlagAnalysis(projectId, flag.id)
  const [tab, setTab] = useState<'analytics' | 'tryit'>('analytics')
  const [editing, setEditing] = useState(false)
  const actions = useFlagActions(flag, projectId, onUpdated, onDeleted)

  const variants = safeParse<Record<string, unknown>>(flag.variants, {})
  const split = safeParse<Record<string, number>>(flag.split, {})
  const isConfig = flag.flag_kind === 'config'
  const configValue = isConfig ? variants[flag.default_variant] : undefined

  return (
    <div>
      <FlagHeader flag={flag} isConfig={isConfig} configValue={configValue} actions={actions} onEdit={() => setEditing(true)} />

      <FlagMeta flag={flag} isConfig={isConfig} />

      {!isConfig && <SplitTiles flag={flag} variants={variants} split={split} />}

      {isConfig && <ConfigCurrentValue value={configValue} defaultVariant={flag.default_variant} />}

      <FlagEnvironments projectId={projectId} flag={flag} />

      <TargetingRulesDisplay rulesJSON={flag.targeting_rules} />

      <div style={{ display: 'flex', gap: 0, borderBottom: `1px solid ${C.border}`, margin: '12px 0 16px' }}>
        <TabButton active={tab === 'analytics'} onClick={() => setTab('analytics')}>Analytics</TabButton>
        <TabButton active={tab === 'tryit'} onClick={() => setTab('tryit')}>Try it</TabButton>
      </div>

      {tab === 'tryit'
        ? <FlagPlayground projectId={projectId} flag={flag} />
        : <AnalyticsPanel analysis={analysis} loading={loading} />}

      {editing && (
        <FlagFormModal
          projectId={projectId}
          flag={flag}
          onClose={() => setEditing(false)}
          onSaved={(f) => { onUpdated(f); setEditing(false) }}
        />
      )}
    </div>
  )
}
