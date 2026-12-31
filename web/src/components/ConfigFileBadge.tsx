import { useEffect, useState } from 'react'
import { api } from '../api/client'

const maxAge = 60_000
let cached: { at: number; ids: Promise<Set<string>> } | null = null

/** One request serves every badge on a page; the list changes only with a server restart. */
function configFileIds(): Promise<Set<string>> {
  if (!cached || Date.now() - cached.at > maxAge) {
    const entry = {
      at: Date.now(),
      ids: Promise.resolve(api.get<{ ids?: string[] }>('/config/file-items')).then(
        result => new Set(Array.isArray(result?.ids) ? result.ids : []),
        () => {
          if (cached === entry) cached = null
          return new Set<string>()
        },
      ),
    }
    cached = entry
  }
  return cached.ids
}

const notes = {
  fixed: 'Defined in the config file. Change it there and restart the server.',
  untilRestart: 'Defined in the config file. Changes made here last until the server restarts.',
}

/** Marks what the server's config file defines, and says where it can be changed. */
export function ConfigFileBadge({ id, changes, className = 'ml-2' }: { id: string; changes: keyof typeof notes; className?: string }) {
  const [shown, setShown] = useState(false)
  useEffect(() => {
    let current = true
    void configFileIds().then(ids => {
      if (current) setShown(ids.has(id))
    })
    return () => {
      current = false
    }
  }, [id])
  if (!shown) return null
  return (
    <span
      title={notes[changes]}
      className={`${className} inline-block align-middle whitespace-nowrap text-[10px] font-medium px-2 py-0.5 rounded-md bg-gray-800 text-gray-300 border border-gray-700`}
    >
      Config file<span className="sr-only">: {notes[changes]}</span>
    </span>
  )
}
