import { X, CheckCircle2 } from 'lucide-react'
import { SoulProtocolFields } from './SoulProtocolFields'
import { SoulReliabilityFields } from './SoulReliabilityFields'
import { TagsField } from './TagsField'
import { 
  type SoulFormData, 
  type SoulType, 
  nextSoulFormDataForType, 
  soulTargetHints, 
  soulTypeHasTarget,
  soulTypeOptions 
} from '../utils/soulForm'

interface SoulCreateModalProps {
  open: boolean
  formData: SoulFormData
  formErrors: Record<string, string>
  loading: boolean
  onClose: () => void
  onSubmit: (e: React.FormEvent) => void
  onFormDataChange: (data: SoulFormData) => void
  onErrorsChange: (errors: Record<string, string>) => void
}

export function SoulCreateModal({
  open,
  formData,
  formErrors,
  loading,
  onClose,
  onSubmit,
  onFormDataChange: setFormData,
  onErrorsChange: setFormErrors,
}: SoulCreateModalProps) {
  if (!open) return null

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center p-4 bg-black/50 backdrop-blur-sm"
      role="dialog"
      aria-modal="true"
      aria-labelledby="soul-modal-title"
      onKeyDown={(e) => { if (e.key === 'Escape') onClose() }}
    >
      <div className="bg-gradient-to-br from-gray-900 to-gray-800 border border-gray-700/50 rounded-2xl w-full max-w-2xl max-h-[90vh] flex flex-col overflow-hidden">
        <div className="p-6 border-b border-gray-700/50 flex items-center justify-between">
          <h2 id="soul-modal-title" className="text-xl font-bold text-white">Add New Monitor</h2>
          <button
            onClick={onClose}
            className="p-2 text-gray-400 hover:text-white hover:bg-gray-700 rounded-lg transition-colors"
            aria-label="Close dialog"
          >
            <X className="w-5 h-5" />
          </button>
        </div>

        <form onSubmit={onSubmit} className="flex flex-col min-h-0">
          <div className="p-6 space-y-5 overflow-y-auto">
          {/* Name */}
          <div>
            <label htmlFor="soul-name" className="block text-sm font-medium text-gray-300 mb-2">Name</label>
            <input
              id="soul-name"
              autoFocus
              type="text"
              required
              value={formData.name}
              onChange={(e) => {
                setFormData({ ...formData, name: e.target.value })
                if (formErrors.name) setFormErrors({ ...formErrors, name: '' })
              }}
              placeholder="e.g., Production API"
              className={`w-full bg-gray-950 border rounded-xl px-4 py-3 text-white placeholder:text-gray-600 focus:outline-none focus:border-amber-500/50 ${
                formErrors.name ? 'border-rose-500' : 'border-gray-700'
              }`}
            />
            {formErrors.name && <p className="mt-1 text-xs text-rose-400">{formErrors.name}</p>}
          </div>

          {/* Type */}
          <div>
            <label htmlFor="soul-type" className="block text-sm font-medium text-gray-300 mb-2">Type</label>
            <select
              id="soul-type"
              aria-label="Monitor type"
              value={formData.type}
              onChange={(e) => setFormData(nextSoulFormDataForType(formData, e.target.value as SoulType))}
              className="w-full bg-gray-950 border border-gray-700 rounded-xl px-4 py-3 text-white focus:outline-none focus:border-amber-500/50"
            >
              {soulTypeOptions.map((option) => (
                <option key={option.value} value={option.value}>{option.label}</option>
              ))}
            </select>
          </div>

          {/* Target */}
          {soulTypeHasTarget(formData.type) && (
          <div>
            <label htmlFor="soul-target" className="block text-sm font-medium text-gray-300 mb-2">
              {soulTargetHints[formData.type].label}
            </label>
            <input
              id="soul-target"
              data-testid="soul-target"
              type="text"
              required
              value={formData.target}
              onChange={(e) => {
                setFormData({ ...formData, target: e.target.value })
                if (formErrors.target) setFormErrors({ ...formErrors, target: '' })
              }}
              placeholder={soulTargetHints[formData.type].placeholder}
              className={`w-full bg-gray-950 border rounded-xl px-4 py-3 text-white placeholder:text-gray-600 focus:outline-none focus:border-amber-500/50 ${
                formErrors.target ? 'border-rose-500' : 'border-gray-700'
              }`}
            />
            {formErrors.target ? (
              <p className="mt-2 text-xs text-rose-400">{formErrors.target}</p>
            ) : (
              <p className="mt-2 text-xs text-gray-500">{soulTargetHints[formData.type].help}</p>
            )}
          </div>
          )}

          <SoulProtocolFields formData={formData} setFormData={setFormData} />

          {/* Interval & Timeout */}
          <div className="grid grid-cols-2 gap-4">
            <div>
              <label htmlFor="soul-interval" className="block text-sm font-medium text-gray-300 mb-2">{formData.type === 'heartbeat' ? (formData.agentEnabled ? 'Sample Interval (seconds)' : 'Expected Every (seconds)') : 'Interval (seconds)'}</label>
              <input
                id="soul-interval"
                type="number"
                min="10"
                value={Number.isNaN(formData.weight) ? '' : formData.weight}
                onChange={(e) => setFormData({ ...formData, weight: parseInt(e.target.value) })}
                className="w-full bg-gray-950 border border-gray-700 rounded-xl px-4 py-3 text-white focus:outline-none focus:border-amber-500/50"
              />
            </div>
            <div>
              <label htmlFor="soul-timeout" className="block text-sm font-medium text-gray-300 mb-2">Timeout (seconds)</label>
              <input
                id="soul-timeout"
                type="number"
                min="1"
                value={Number.isNaN(formData.timeout) ? '' : formData.timeout}
                onChange={(e) => setFormData({ ...formData, timeout: parseInt(e.target.value) })}
                className="w-full bg-gray-950 border border-gray-700 rounded-xl px-4 py-3 text-white focus:outline-none focus:border-amber-500/50"
              />
            </div>
          </div>

          <TagsField tags={formData.tags} onChange={(tags) => setFormData({ ...formData, tags })} />

          <SoulReliabilityFields formData={formData} setFormData={setFormData} />

          {/* Enabled Toggle */}
          <div className="flex items-center gap-3 p-4 bg-gray-800/50 rounded-xl">
            <input
              type="checkbox"
              id="enabled"
              checked={formData.enabled}
              onChange={(e) => setFormData({ ...formData, enabled: e.target.checked })}
              className="w-5 h-5 rounded border-gray-600 text-amber-500 focus:ring-amber-500/20"
            />
            <label htmlFor="enabled" className="text-sm text-gray-300">
              Enable monitoring immediately
            </label>
          </div>

          {formErrors.submit && (
            <div role="alert" className="p-4 bg-rose-500/10 border border-rose-500/30 rounded-xl text-sm text-rose-300">
              {formErrors.submit}
            </div>
          )}

          </div>

          {/* Buttons, always in view below the scrolling fields */}
          <div className="flex gap-3 p-6 border-t border-gray-700/50">
            <button
              type="button"
              onClick={onClose}
              className="flex-1 px-4 py-3 bg-gray-800 hover:bg-gray-700 text-white rounded-xl transition-colors"
            >
              Cancel
            </button>
            <button
              type="submit"
              disabled={loading}
              className="flex-1 px-4 py-3 bg-amber-600 hover:bg-amber-500 text-white rounded-xl transition-colors disabled:opacity-50 flex items-center justify-center gap-2"
            >
              {loading ? (
                <>
                  <div className="w-4 h-4 border-2 border-white/30 border-t-white rounded-full animate-spin" />
                  Creating...
                </>
              ) : (
                <>
                  <CheckCircle2 className="w-4 h-4" />
                  Create Monitor
                </>
              )}
            </button>
          </div>
        </form>
      </div>
    </div>
  )
}
