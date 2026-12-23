import { Bell, CheckCircle2, Radar, Send } from 'lucide-react'
import { Link } from 'react-router-dom'

interface GettingStartedProps {
  hasMonitor: boolean
  hasChannel: boolean
  hasRule: boolean
}

/** The three steps to a useful install; gone once they are all done. */
export function GettingStarted({ hasMonitor, hasChannel, hasRule }: GettingStartedProps) {
  if (hasMonitor && hasChannel && hasRule) return null

  const steps = [
    { done: hasMonitor, icon: Radar, title: 'Add a monitor', text: 'A website, server or service to check.', to: '/souls?new=1' },
    { done: hasChannel, icon: Send, title: 'Add a channel', text: 'Where alerts go: email, Slack, a webhook and more.', to: '/alerts?new=channel' },
    { done: hasRule, icon: Bell, title: 'Add an alert rule', text: 'When to alert, such as "monitor is down".', to: '/alerts?new=rule' },
  ]
  const next = steps.findIndex((step) => !step.done)

  return (
    <section aria-labelledby="getting-started" className="rounded-2xl border border-[#D4AF37]/30 bg-[#D4AF37]/5 p-5">
      <h2 id="getting-started" className="text-lg font-semibold text-white">Get started</h2>
      <p className="mt-1 text-sm text-gray-400">Three steps until AnubisWatch watches your services and tells you when one fails.</p>
      <ol className="mt-4 grid gap-3 md:grid-cols-3">
        {steps.map((step, i) => {
          const Icon = step.done ? CheckCircle2 : step.icon
          const body = (
            <>
              <Icon className={`mt-0.5 h-5 w-5 shrink-0 ${step.done ? 'text-emerald-400' : 'text-amber-400'}`} />
              <span>
                <span className={`block text-sm font-semibold ${step.done ? 'text-gray-400' : 'text-white'}`}>
                  {i + 1}. {step.title}
                </span>
                <span className="block text-xs text-gray-500">{step.done ? 'Done' : step.text}</span>
              </span>
            </>
          )
          const box = 'flex h-full items-start gap-3 rounded-xl border p-4'
          return (
            <li key={step.title}>
              {step.done ? (
                <div className={`${box} border-gray-700/30`}>{body}</div>
              ) : (
                <Link
                  to={step.to}
                  className={`${box} transition-colors hover:border-amber-500 ${i === next ? 'border-amber-500/60 bg-amber-500/10' : 'border-gray-700/50 bg-gray-900/50'}`}
                >
                  {body}
                </Link>
              )}
            </li>
          )
        })}
      </ol>
    </section>
  )
}
